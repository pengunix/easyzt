use anyhow::{anyhow, bail, Context, Result};
use rand::RngCore;
use serde::{Deserialize, Serialize};
use std::fs;
use std::io::{BufRead, BufReader, Read, Write};
use std::net::{TcpListener, TcpStream};
use std::path::{Path, PathBuf};
use std::thread;
use std::time::Duration;

use crate::identity::write_private_file;
use crate::manager::{ClientSnapshot, EasyZtManager};
use crate::state::{default_data_dir, ControllerProfile};

pub const DEFAULT_IPC_PORT: u16 = 9994;
const AUTH_HEADER: &str = "x-easyzt-auth";

pub fn default_ipc_port() -> u16 {
    std::env::var("EASYZT_IPC_PORT")
        .ok()
        .and_then(|s| s.trim().parse::<u16>().ok())
        .filter(|&p| p > 0)
        .unwrap_or(DEFAULT_IPC_PORT)
}

pub fn authtoken_path(data_dir: &Path) -> PathBuf {
    data_dir.join("authtoken.secret")
}

pub fn load_or_create_authtoken(data_dir: &Path) -> Result<String> {
    fs::create_dir_all(data_dir)?;
    let path = authtoken_path(data_dir);
    if path.exists() {
        let raw = fs::read_to_string(&path)
            .with_context(|| format!("failed to read {}", path.display()))?;
        let trimmed = raw.trim().to_string();
        if trimmed.len() >= 16 {
            return Ok(trimmed);
        }
    }
    let mut bytes = [0u8; 16];
    rand::thread_rng().fill_bytes(&mut bytes);
    let token = hex::encode(bytes);
    write_private_file(&path, token.as_bytes())?;
    #[cfg(unix)]
    {
        // Allow group members (e.g. 'easyzt' group) to read the daemon authtoken without sudo.
        use std::os::unix::fs::PermissionsExt;
        let _ = fs::set_permissions(&path, fs::Permissions::from_mode(0o640));
    }
    Ok(token)
}

/// Starts the localhost authenticated HTTP/1.1 IPC control server for the live daemon.
/// Returns the bound port (useful when `port == 0` in tests).
pub fn start_ipc_server(mgr: EasyZtManager, data_dir: &Path, port: u16) -> Result<u16> {
    let token = load_or_create_authtoken(data_dir)?;
    let listener = TcpListener::bind(("127.0.0.1", port))
        .with_context(|| format!("failed to bind daemon IPC on 127.0.0.1:{port}"))?;
    let bound_port = listener.local_addr()?.port();

    thread::spawn(move || {
        for incoming in listener.incoming() {
            let Ok(stream) = incoming else {
                continue;
            };
            let mgr_c = mgr.clone();
            let tok_c = token.clone();
            thread::spawn(move || {
                let _ = handle_connection(stream, &mgr_c, &tok_c);
            });
        }
    });

    Ok(bound_port)
}

fn handle_connection(mut stream: TcpStream, mgr: &EasyZtManager, expected_token: &str) -> Result<()> {
    let _ = stream.set_read_timeout(Some(Duration::from_secs(5)));
    let _ = stream.set_write_timeout(Some(Duration::from_secs(5)));

    let mut reader = BufReader::new(stream.try_clone()?);
    let mut request_line = String::new();
    if reader.read_line(&mut request_line)? == 0 {
        return Ok(());
    }
    let mut parts = request_line.split_whitespace();
    let method = parts.next().unwrap_or("");
    let path = parts.next().unwrap_or("");

    let mut content_length: usize = 0;
    let mut auth_token = String::new();
    loop {
        let mut line = String::new();
        let n = reader.read_line(&mut line)?;
        if n == 0 || line == "\r\n" || line == "\n" {
            break;
        }
        if let Some((k, v)) = line.split_once(':') {
            let key = k.trim().to_ascii_lowercase();
            let val = v.trim();
            if key == "content-length" {
                content_length = val.parse().unwrap_or(0).min(1024 * 1024);
            } else if key == AUTH_HEADER {
                auth_token = val.to_string();
            }
        }
    }

    let mut body = vec![0u8; content_length];
    if content_length > 0 {
        reader.read_exact(&mut body)?;
    }

    if !constant_time_eq(auth_token.as_bytes(), expected_token.as_bytes()) {
        return write_json_response(
            &mut stream,
            401,
            "Unauthorized",
            &serde_json::json!({"error": "invalid or missing X-EasyZT-Auth token"}),
        );
    }

    match (method, path) {
        ("GET", "/status") => {
            let snap = mgr.snapshot();
            write_json_response(&mut stream, 200, "OK", &snap)
        }
        ("POST", "/sync") => match mgr.sync_once() {
            Ok(snap) => write_json_response(&mut stream, 200, "OK", &snap),
            Err(e) => write_err(&mut stream, 502, &e.to_string()),
        },
        ("POST", "/controller") => {
            #[derive(Deserialize)]
            struct Req {
                url: String,
            }
            match serde_json::from_slice::<Req>(&body) {
                Ok(req) => match mgr.set_controller_url(&req.url) {
                    Ok(snap) => write_json_response(&mut stream, 200, "OK", &snap),
                    Err(e) => write_err(&mut stream, 400, &e.to_string()),
                },
                Err(e) => write_err(&mut stream, 400, &format!("invalid JSON: {e}")),
            }
        }
        ("POST", "/profile") => {
            #[derive(Deserialize)]
            struct Req {
                json: Option<String>,
                url: Option<String>,
            }
            match serde_json::from_slice::<Req>(&body) {
                Ok(req) => {
                    let res = if let Some(j) = req.json {
                        mgr.import_profile_from_str(&j)
                    } else if let Some(u) = req.url {
                        mgr.import_profile_from_url(&u)
                    } else {
                        Err(anyhow!("provide 'json' or 'url'"))
                    };
                    match res {
                        Ok(prof) => write_json_response(&mut stream, 200, "OK", &prof),
                        Err(e) => write_err(&mut stream, 400, &e.to_string()),
                    }
                }
                Err(e) => write_err(&mut stream, 400, &format!("invalid JSON: {e}")),
            }
        }
        ("POST", "/networks/join") => {
            #[derive(Deserialize)]
            struct Req {
                network_id: String,
            }
            match serde_json::from_slice::<Req>(&body) {
                Ok(req) => match mgr.join_network(&req.network_id) {
                    Ok(snap) => write_json_response(&mut stream, 200, "OK", &snap),
                    Err(e) => write_err(&mut stream, 400, &e.to_string()),
                },
                Err(e) => write_err(&mut stream, 400, &format!("invalid JSON: {e}")),
            }
        }
        ("POST", "/networks/leave") => {
            #[derive(Deserialize)]
            struct Req {
                network_id: String,
            }
            match serde_json::from_slice::<Req>(&body) {
                Ok(req) => match mgr.leave_network(&req.network_id) {
                    Ok(snap) => write_json_response(&mut stream, 200, "OK", &snap),
                    Err(e) => write_err(&mut stream, 400, &e.to_string()),
                },
                Err(e) => write_err(&mut stream, 400, &format!("invalid JSON: {e}")),
            }
        }
        ("POST", "/networks/toggle") => {
            #[derive(Deserialize)]
            struct Req {
                network_id: String,
                enabled: bool,
            }
            match serde_json::from_slice::<Req>(&body) {
                Ok(req) => match mgr.toggle_network(&req.network_id, req.enabled) {
                    Ok(snap) => write_json_response(&mut stream, 200, "OK", &snap),
                    Err(e) => write_err(&mut stream, 400, &e.to_string()),
                },
                Err(e) => write_err(&mut stream, 400, &format!("invalid JSON: {e}")),
            }
        }
        ("GET", p) if p.starts_with("/logs/") => {
            let id = &p[6..];
            let logs = mgr.get_logs(id);
            write_json_response(&mut stream, 200, "OK", &logs)
        }
        ("GET", p) if p.starts_with("/toml/") => {
            let id = &p[6..];
            match mgr.get_toml(id) {
                Some(t) => write_raw_response(&mut stream, 200, "OK", "text/plain; charset=utf-8", t.as_bytes()),
                None => write_err(&mut stream, 404, "TOML not found for network"),
            }
        }
        _ => write_err(&mut stream, 404, "not found"),
    }
}

fn write_err(stream: &mut TcpStream, code: u16, msg: &str) -> Result<()> {
    let reason = match code {
        400 => "Bad Request",
        401 => "Unauthorized",
        404 => "Not Found",
        502 => "Bad Gateway",
        _ => "Error",
    };
    write_json_response(stream, code, reason, &serde_json::json!({ "error": msg }))
}

fn write_json_response<T: Serialize>(
    stream: &mut TcpStream,
    code: u16,
    reason: &str,
    payload: &T,
) -> Result<()> {
    let data = serde_json::to_vec(payload)?;
    write_raw_response(stream, code, reason, "application/json; charset=utf-8", &data)
}

fn write_raw_response(
    stream: &mut TcpStream,
    code: u16,
    reason: &str,
    content_type: &str,
    data: &[u8],
) -> Result<()> {
    write!(
        stream,
        "HTTP/1.1 {code} {reason}\r\nContent-Type: {content_type}\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
        data.len()
    )?;
    stream.write_all(data)?;
    stream.flush()?;
    Ok(())
}

fn constant_time_eq(a: &[u8], b: &[u8]) -> bool {
    if a.len() != b.len() {
        return false;
    }
    let mut diff = 0u8;
    for (x, y) in a.iter().zip(b.iter()) {
        diff |= x ^ y;
    }
    diff == 0
}

#[derive(Clone, Debug)]
pub struct IpcClient {
    pub port: u16,
    token: String,
    timeout: Duration,
}

impl IpcClient {
    pub fn new(port: u16, token: String) -> Self {
        Self {
            port,
            token,
            timeout: Duration::from_secs(12),
        }
    }

    /// Searches standard daemon data directories for a readable authtoken.secret
    /// and probes the running daemon over localhost IPC.
    pub fn discover(explicit_data_dir: Option<&Path>, port: u16) -> Option<Self> {
        let mut candidates: Vec<PathBuf> = Vec::new();
        if let Some(dir) = explicit_data_dir {
            candidates.push(dir.to_path_buf());
        } else {
            #[cfg(unix)]
            candidates.push(PathBuf::from("/var/lib/easyzt"));
            #[cfg(windows)]
            candidates.push(PathBuf::from(r"C:\ProgramData\EasyZT"));
            candidates.push(default_data_dir());
        }

        for dir in candidates {
            let path = authtoken_path(&dir);
            let Ok(raw) = fs::read_to_string(&path) else {
                continue;
            };
            let token = raw.trim().to_string();
            if token.len() < 16 {
                continue;
            }
            let probe = IpcClient {
                port,
                token: token.clone(),
                timeout: Duration::from_millis(800),
            };
            if probe.status().is_ok() {
                return Some(IpcClient::new(port, token));
            }
        }
        None
    }

    pub fn status(&self) -> Result<ClientSnapshot> {
        let (code, body) = self.request("GET", "/status", None)?;
        ensure_ok(code, &body)?;
        serde_json::from_str(&body).context("failed to parse daemon status JSON")
    }

    pub fn set_controller(&self, url: &str) -> Result<ClientSnapshot> {
        let payload = serde_json::to_vec(&serde_json::json!({ "url": url }))?;
        let (code, body) = self.request("POST", "/controller", Some(&payload))?;
        ensure_ok(code, &body)?;
        serde_json::from_str(&body).context("failed to parse daemon response")
    }

    pub fn import_profile_json(&self, json_str: &str) -> Result<ControllerProfile> {
        let payload = serde_json::to_vec(&serde_json::json!({ "json": json_str }))?;
        let (code, body) = self.request("POST", "/profile", Some(&payload))?;
        ensure_ok(code, &body)?;
        serde_json::from_str(&body).context("failed to parse daemon profile response")
    }

    pub fn import_profile_url(&self, url: &str) -> Result<ControllerProfile> {
        let payload = serde_json::to_vec(&serde_json::json!({ "url": url }))?;
        let (code, body) = self.request("POST", "/profile", Some(&payload))?;
        ensure_ok(code, &body)?;
        serde_json::from_str(&body).context("failed to parse daemon profile response")
    }

    pub fn join(&self, network_id: &str) -> Result<ClientSnapshot> {
        let payload = serde_json::to_vec(&serde_json::json!({ "network_id": network_id }))?;
        let (code, body) = self.request("POST", "/networks/join", Some(&payload))?;
        ensure_ok(code, &body)?;
        serde_json::from_str(&body).context("failed to parse daemon response")
    }

    pub fn leave(&self, network_id: &str) -> Result<ClientSnapshot> {
        let payload = serde_json::to_vec(&serde_json::json!({ "network_id": network_id }))?;
        let (code, body) = self.request("POST", "/networks/leave", Some(&payload))?;
        ensure_ok(code, &body)?;
        serde_json::from_str(&body).context("failed to parse daemon response")
    }

    pub fn toggle(&self, network_id: &str, enabled: bool) -> Result<ClientSnapshot> {
        let payload = serde_json::to_vec(&serde_json::json!({
            "network_id": network_id,
            "enabled": enabled
        }))?;
        let (code, body) = self.request("POST", "/networks/toggle", Some(&payload))?;
        ensure_ok(code, &body)?;
        serde_json::from_str(&body).context("failed to parse daemon response")
    }

    pub fn sync(&self) -> Result<ClientSnapshot> {
        let (code, body) = self.request("POST", "/sync", Some(b"{}"))?;
        ensure_ok(code, &body)?;
        serde_json::from_str(&body).context("failed to parse daemon response")
    }

    pub fn logs(&self, network_id: &str) -> Result<Vec<String>> {
        let path = format!("/logs/{}", network_id.trim().to_ascii_lowercase());
        let (code, body) = self.request("GET", &path, None)?;
        ensure_ok(code, &body)?;
        serde_json::from_str(&body).context("failed to parse daemon logs response")
    }

    pub fn toml(&self, network_id: &str) -> Result<String> {
        let path = format!("/toml/{}", network_id.trim().to_ascii_lowercase());
        let (code, body) = self.request("GET", &path, None)?;
        ensure_ok(code, &body)?;
        Ok(body)
    }

    fn request(&self, method: &str, path: &str, body: Option<&[u8]>) -> Result<(u16, String)> {
        let addr = std::net::SocketAddr::from(([127, 0, 0, 1], self.port));
        let mut stream = TcpStream::connect_timeout(&addr, self.timeout)
            .with_context(|| format!("failed to connect to daemon IPC at {addr}"))?;
        let _ = stream.set_read_timeout(Some(self.timeout));
        let _ = stream.set_write_timeout(Some(self.timeout));

        write!(
            stream,
            "{method} {path} HTTP/1.1\r\nHost: 127.0.0.1:{}\r\nX-EasyZT-Auth: {}\r\nConnection: close\r\n",
            self.port, self.token
        )?;
        if let Some(payload) = body {
            write!(
                stream,
                "Content-Type: application/json\r\nContent-Length: {}\r\n\r\n",
                payload.len()
            )?;
            stream.write_all(payload)?;
        } else {
            stream.write_all(b"\r\n")?;
        }
        stream.flush()?;

        let mut reader = BufReader::new(stream);
        let mut status_line = String::new();
        reader.read_line(&mut status_line)?;
        let status: u16 = status_line
            .split_whitespace()
            .nth(1)
            .ok_or_else(|| anyhow!("malformed IPC response status line"))?
            .parse()?;

        let mut content_length: Option<usize> = None;
        loop {
            let mut line = String::new();
            let n = reader.read_line(&mut line)?;
            if n == 0 || line == "\r\n" || line == "\n" {
                break;
            }
            if let Some((k, v)) = line.split_once(':') {
                if k.trim().eq_ignore_ascii_case("content-length") {
                    content_length = v.trim().parse().ok();
                }
            }
        }
        let body_bytes = if let Some(len) = content_length {
            let mut buf = vec![0u8; len];
            reader.read_exact(&mut buf)?;
            buf
        } else {
            let mut buf = Vec::new();
            reader.read_to_end(&mut buf)?;
            buf
        };
        Ok((status, String::from_utf8_lossy(&body_bytes).into_owned()))
    }
}

fn ensure_ok(code: u16, body: &str) -> Result<()> {
    if code >= 400 {
        bail!("daemon error ({code}): {body}");
    }
    Ok(())
}
