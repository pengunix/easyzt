use anyhow::{anyhow, bail, Context, Result};
use rustls::pki_types::ServerName;
use rustls::{ClientConfig, ClientConnection, RootCertStore, StreamOwned};
use serde::{Deserialize, Serialize};
use std::io::{BufRead, BufReader, Read, Write};
use std::net::{TcpStream, ToSocketAddrs};
use std::sync::Arc;
use std::time::Duration;
use url::Url;

use crate::state::{ControllerProfile, ManagedRoute};

pub const APP_VERSION: &str = env!("CARGO_PKG_VERSION");

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ControllerInfo {
    pub version: String,
    pub controller_id: String,
    pub name: String,
    pub public_url: String,
    #[serde(default)]
    pub relay_count: u64,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct MemberRuntime {
    pub status: String,
    pub peer_count: u32,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct DesiredNetworkRequest {
    pub network_id: String,
    pub revision: i64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub runtime: Option<MemberRuntime>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SyncRequest {
    pub node_id: String,
    pub device_secret: String,
    pub hostname: String,
    pub os: String,
    pub arch: String,
    pub app_version: String,
    pub desired_networks: Vec<DesiredNetworkRequest>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SyncedNetworkConfig {
    pub network_id: String,
    #[serde(default)]
    pub name: String,
    pub status: String,
    #[serde(default)]
    pub revision: i64,
    #[serde(default)]
    pub cidr: String,
    #[serde(default)]
    pub assigned_ip: String,
    #[serde(default)]
    pub routes: Vec<ManagedRoute>,
    #[serde(default)]
    pub relays: Vec<String>,
    #[serde(default)]
    pub easytier_toml: String,
    #[serde(default)]
    pub message: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct SyncResponse {
    pub controller_id: String,
    pub server_time: String,
    #[serde(default)]
    pub sync_interval: u64,
    #[serde(default)]
    pub networks: Vec<SyncedNetworkConfig>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct LeaveRequest {
    pub node_id: String,
    pub device_secret: String,
    pub network_id: String,
}

#[derive(Clone)]
pub struct ControllerApi {
    timeout: Duration,
    tls_config: Arc<ClientConfig>,
}

impl Default for ControllerApi {
    fn default() -> Self {
        Self::new()
    }
}

impl ControllerApi {
    pub fn new() -> Self {
        let mut root_store = RootCertStore::empty();
        root_store.extend(webpki_roots::TLS_SERVER_ROOTS.iter().cloned());
        let tls_config = ClientConfig::builder_with_provider(Arc::new(
            rustls::crypto::ring::default_provider(),
        ))
        .with_safe_default_protocol_versions()
        .expect("rustls default protocol versions")
        .with_root_certificates(root_store)
        .with_no_client_auth();
        Self {
            timeout: Duration::from_secs(10),
            tls_config: Arc::new(tls_config),
        }
    }

    pub fn get_controller_info(&self, base_url: &str) -> Result<ControllerInfo> {
        let url = format!("{}/api/v1/controller/info", trim_url(base_url));
        let (status, body) = self.request("GET", &url, None)?;
        if status >= 400 {
            return Err(anyhow!("controller error ({status}): {body}"));
        }
        serde_json::from_str(&body).context("failed to parse controller info JSON")
    }

    pub fn fetch_controller_profile(&self, profile_url: &str) -> Result<ControllerProfile> {
        let (status, body) = self.request("GET", profile_url.trim(), None)?;
        if status >= 400 {
            return Err(anyhow!("profile fetch error ({status}): {body}"));
        }
        serde_json::from_str(&body).context("failed to parse controller profile JSON")
    }

    pub fn sync(&self, base_url: &str, req: &SyncRequest) -> Result<SyncResponse> {
        let url = format!("{}/api/v1/client/sync", trim_url(base_url));
        let payload = serde_json::to_vec(req)?;
        let (status, body) = self.request("POST", &url, Some(&payload))?;
        if status >= 400 {
            return Err(anyhow!("sync failed ({status}): {body}"));
        }
        serde_json::from_str(&body).context("failed to parse sync response JSON")
    }

    pub fn leave(&self, base_url: &str, req: &LeaveRequest) -> Result<()> {
        let url = format!("{}/api/v1/client/leave", trim_url(base_url));
        let payload = serde_json::to_vec(req)?;
        let (status, body) = self.request("POST", &url, Some(&payload))?;
        if status >= 400 {
            return Err(anyhow!("leave failed ({status}): {body}"));
        }
        Ok(())
    }

    fn request(&self, method: &str, raw_url: &str, body: Option<&[u8]>) -> Result<(u16, String)> {
        let parsed = Url::parse(raw_url).with_context(|| format!("invalid URL '{raw_url}'"))?;
        let scheme = parsed.scheme();
        if scheme != "http" && scheme != "https" {
            bail!("unsupported URL scheme '{scheme}'");
        }
        let host = parsed
            .host_str()
            .ok_or_else(|| anyhow!("URL missing host: {raw_url}"))?;
        let port = parsed
            .port_or_known_default()
            .ok_or_else(|| anyhow!("URL missing port: {raw_url}"))?;

        let host_header = match parsed.port() {
            Some(p) => format!("{host}:{p}"),
            None => host.to_string(),
        };
        let mut target = parsed.path().to_string();
        if target.is_empty() {
            target.push('/');
        }
        if let Some(q) = parsed.query() {
            target.push('?');
            target.push_str(q);
        }

        let addrs = (host, port)
            .to_socket_addrs()
            .with_context(|| format!("DNS lookup failed for {host}:{port}"))?;
        let mut last_err = None;
        let mut tcp = None;
        for addr in addrs {
            match TcpStream::connect_timeout(&addr, self.timeout) {
                Ok(stream) => {
                    tcp = Some(stream);
                    break;
                }
                Err(e) => last_err = Some(e),
            }
        }
        let stream = tcp.ok_or_else(|| {
            anyhow!(
                "connect to {host}:{port} failed: {}",
                last_err.map(|e| e.to_string()).unwrap_or_default()
            )
        })?;
        let _ = stream.set_read_timeout(Some(self.timeout));
        let _ = stream.set_write_timeout(Some(self.timeout));

        let mut req_buf = Vec::with_capacity(256 + body.map(|b| b.len()).unwrap_or(0));
        write!(
            &mut req_buf,
            "{method} {target} HTTP/1.1\r\nHost: {host_header}\r\nUser-Agent: easyzt-client/{APP_VERSION}\r\nAccept: application/json\r\nConnection: close\r\n"
        )?;
        if let Some(payload) = body {
            write!(
                &mut req_buf,
                "Content-Type: application/json\r\nContent-Length: {}\r\n\r\n",
                payload.len()
            )?;
            req_buf.extend_from_slice(payload);
        } else {
            req_buf.extend_from_slice(b"\r\n");
        }

        if scheme == "https" {
            let server_name = ServerName::try_from(host.to_string())
                .map_err(|_| anyhow!("invalid TLS server name '{host}'"))?;
            let conn = ClientConnection::new(self.tls_config.clone(), server_name)
                .context("failed to initialize TLS connection")?;
            let mut tls_stream = StreamOwned::new(conn, stream);
            tls_stream.write_all(&req_buf)?;
            tls_stream.flush()?;
            read_http_response(tls_stream)
        } else {
            let mut plain = stream;
            plain.write_all(&req_buf)?;
            plain.flush()?;
            read_http_response(plain)
        }
    }
}

fn read_http_response<R: Read>(stream: R) -> Result<(u16, String)> {
    let mut reader = BufReader::new(stream);
    let mut status_line = String::new();
    reader.read_line(&mut status_line)?;
    let status: u16 = status_line
        .split_whitespace()
        .nth(1)
        .ok_or_else(|| anyhow!("malformed HTTP status line: '{status_line}'"))?
        .parse()
        .context("invalid HTTP status code")?;

    let mut content_length: Option<usize> = None;
    let mut is_chunked = false;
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
                content_length = val.parse().ok();
            } else if key == "transfer-encoding" && val.to_ascii_lowercase().contains("chunked") {
                is_chunked = true;
            }
        }
    }

    let body_bytes = if is_chunked {
        read_chunked(&mut reader)?
    } else if let Some(len) = content_length {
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

fn read_chunked<R: BufRead>(reader: &mut R) -> Result<Vec<u8>> {
    let mut out = Vec::new();
    loop {
        let mut size_line = String::new();
        if reader.read_line(&mut size_line)? == 0 {
            break;
        }
        let hex_part = size_line.split(';').next().unwrap_or("").trim();
        let chunk_len = usize::from_str_radix(hex_part, 16)
            .with_context(|| format!("invalid chunk size '{hex_part}'"))?;
        if chunk_len == 0 {
            break;
        }
        let mut chunk = vec![0u8; chunk_len];
        reader.read_exact(&mut chunk)?;
        out.extend_from_slice(&chunk);
        let mut crlf = String::new();
        let _ = reader.read_line(&mut crlf);
    }
    Ok(out)
}

fn trim_url(url: &str) -> &str {
    url.trim().trim_end_matches('/')
}
