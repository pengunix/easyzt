use anyhow::{Context, Result};
use std::collections::{HashMap, HashSet, VecDeque};
use std::fs;
use std::io::{BufRead, BufReader};
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::{Arc, Mutex};
use std::thread;

use crate::api::SyncedNetworkConfig;
use crate::identity::write_private_file;

const MAX_LOG_LINES: usize = 300;

struct ManagedInstance {
    applied_revision: i64,
    toml_path: PathBuf,
    child: Option<Child>,
    status: String,
    logs: Arc<Mutex<VecDeque<String>>>,
}

impl ManagedInstance {
    fn stop_child(&mut self) {
        if let Some(mut child) = self.child.take() {
            let _ = child.kill();
            let _ = child.wait();
        }
    }

    fn is_alive(&mut self) -> bool {
        if let Some(child) = self.child.as_mut() {
            match child.try_wait() {
                Ok(None) => true,
                Ok(Some(_)) => {
                    self.child = None;
                    false
                }
                Err(_) => {
                    self.child = None;
                    false
                }
            }
        } else {
            false
        }
    }

    fn push_log(&self, line: String) {
        if let Ok(mut buf) = self.logs.lock() {
            if buf.len() >= MAX_LOG_LINES {
                buf.pop_front();
            }
            buf.push_back(line);
        }
    }
}

#[derive(Debug, Clone)]
pub struct ReconcileEntryStatus {
    pub engine_status: String,
    pub pid: Option<u32>,
}

pub struct EasyTierSupervisor {
    instances_dir: PathBuf,
    instances: HashMap<String, ManagedInstance>,
    configured_bin: String,
}

impl EasyTierSupervisor {
    pub fn new(data_dir: &Path, configured_bin: String) -> Self {
        let instances_dir = data_dir.join("instances");
        let _ = fs::create_dir_all(&instances_dir);
        Self {
            instances_dir,
            instances: HashMap::new(),
            configured_bin,
        }
    }

    pub fn set_configured_bin(&mut self, bin_path: String) {
        self.configured_bin = bin_path.trim().to_string();
    }

    pub fn resolve_binary(&self) -> Option<PathBuf> {
        if !self.configured_bin.is_empty() {
            let p = PathBuf::from(&self.configured_bin);
            if p.is_file() {
                return Some(p);
            }
        }
        let bin_name = if cfg!(windows) {
            "easytier-core.exe"
        } else {
            "easytier-core"
        };

        // 1. Sibling of current executable (and resources/ subdir for Tauri bundles)
        if let Ok(exe) = std::env::current_exe() {
            if let Some(dir) = exe.parent() {
                for candidate in [dir.join(bin_name), dir.join("resources").join(bin_name)] {
                    if candidate.is_file() {
                        return Some(candidate);
                    }
                }
            }
        }

        // 2. PATH lookup
        if let Ok(path_var) = std::env::var("PATH") {
            for dir in std::env::split_paths(&path_var) {
                let candidate = dir.join(bin_name);
                if candidate.is_file() {
                    return Some(candidate);
                }
            }
        }

        // 3. Standard OS install locations
        #[cfg(unix)]
        {
            for p in [
                "/opt/easytier/easytier-core",
                "/usr/local/bin/easytier-core",
                "/usr/bin/easytier-core",
            ] {
                let candidate = PathBuf::from(p);
                if candidate.is_file() {
                    return Some(candidate);
                }
            }
        }

        #[cfg(windows)]
        {
            for p in [
                r"C:\Program Files\EasyZT\easytier-core.exe",
                r"C:\Program Files\EasyTier\easytier-core.exe",
            ] {
                let candidate = PathBuf::from(p);
                if candidate.is_file() {
                    return Some(candidate);
                }
            }
        }

        None
    }

    pub fn has_wintun_dll(&self) -> bool {
        #[cfg(windows)]
        {
            if let Some(bin) = self.resolve_binary() {
                if let Some(dir) = bin.parent() {
                    if dir.join("wintun.dll").is_file() {
                        return true;
                    }
                }
            }
            return PathBuf::from(r"C:\Windows\System32\wintun.dll").is_file();
        }
        #[cfg(not(windows))]
        {
            true
        }
    }

    pub fn reconcile(
        &mut self,
        authorized: &[SyncedNetworkConfig],
        dry_run: bool,
    ) -> Result<HashMap<String, ReconcileEntryStatus>> {
        let desired_ids: HashSet<String> = authorized
            .iter()
            .filter(|n| n.status == "authorized" && !n.easytier_toml.trim().is_empty())
            .map(|n| n.network_id.clone())
            .collect();

        // Tear down any running instance no longer authorized/enabled and remove its secret TOML.
        let to_remove: Vec<String> = self
            .instances
            .keys()
            .filter(|id| !desired_ids.contains(*id))
            .cloned()
            .collect();
        for id in to_remove {
            self.stop_and_cleanup(&id);
        }

        // Also sweep orphaned ezt-*.toml files from disk (e.g. after crash or prior run).
        if let Ok(entries) = fs::read_dir(&self.instances_dir) {
            for entry in entries.flatten() {
                let path = entry.path();
                if let Some(fname) = path.file_name().and_then(|s| s.to_str()) {
                    if let Some(rest) = fname.strip_prefix("ezt-").and_then(|s| s.strip_suffix(".toml")) {
                        if !desired_ids.contains(rest) {
                            let _ = fs::remove_file(&path);
                        }
                    }
                }
            }
        }

        let bin = if dry_run { None } else { self.resolve_binary() };
        let mut statuses = HashMap::new();

        for net in authorized {
            if net.status != "authorized" || net.easytier_toml.trim().is_empty() {
                continue;
            }
            let toml_path = self.instances_dir.join(format!("ezt-{}.toml", net.network_id));
            let needs_restart = match self.instances.get_mut(&net.network_id) {
                Some(inst) => {
                    let rev_changed = inst.applied_revision != net.revision;
                    let file_missing = !inst.toml_path.exists();
                    if dry_run {
                        rev_changed || file_missing || inst.status != "dry_run_ready"
                    } else if bin.is_some() {
                        rev_changed || !inst.is_alive()
                    } else {
                        rev_changed || file_missing || inst.status != "engine_not_found"
                    }
                }
                None => true,
            };

            if needs_restart {
                // Validate TOML before writing or spawning.
                toml::from_str::<toml::Value>(&net.easytier_toml).with_context(|| {
                    format!("controller returned invalid TOML for {}", net.network_id)
                })?;

                write_private_file(&toml_path, net.easytier_toml.as_bytes())?;

                if let Some(existing) = self.instances.get_mut(&net.network_id) {
                    existing.stop_child();
                }

                let logs = self
                    .instances
                    .get(&net.network_id)
                    .map(|i| i.logs.clone())
                    .unwrap_or_else(|| Arc::new(Mutex::new(VecDeque::with_capacity(MAX_LOG_LINES))));

                let mut inst = ManagedInstance {
                    applied_revision: net.revision,
                    toml_path: toml_path.clone(),
                    child: None,
                    status: String::new(),
                    logs,
                };

                if dry_run {
                    inst.status = "dry_run_ready".to_string();
                    inst.push_log(format!(
                        "[easyzt] dry-run: validated & wrote {} (rev {})",
                        toml_path.display(),
                        net.revision
                    ));
                } else if let Some(ref bin_path) = bin {
                    match spawn_easytier(bin_path, &toml_path, inst.logs.clone()) {
                        Ok(child) => {
                            let pid = child.id();
                            inst.status = "running".to_string();
                            inst.push_log(format!(
                                "[easyzt] spawned {} -c {} (pid {pid}, rev {})",
                                bin_path.display(),
                                toml_path.display(),
                                net.revision
                            ));
                            inst.child = Some(child);
                        }
                        Err(err) => {
                            inst.status = format!("spawn_error: {err}");
                            inst.push_log(format!("[easyzt] ERROR spawning easytier-core: {err}"));
                        }
                    }
                } else {
                    inst.status = "engine_not_found".to_string();
                    inst.push_log(format!(
                        "[easyzt] easytier-core binary not found; TOML saved at {}",
                        toml_path.display()
                    ));
                }
                self.instances.insert(net.network_id.clone(), inst);
            }

            if let Some(inst) = self.instances.get(&net.network_id) {
                statuses.insert(
                    net.network_id.clone(),
                    ReconcileEntryStatus {
                        engine_status: inst.status.clone(),
                        pid: inst.child.as_ref().map(|c| c.id()),
                    },
                );
            }
        }

        Ok(statuses)
    }

    pub fn stop_and_cleanup(&mut self, network_id: &str) {
        if let Some(mut inst) = self.instances.remove(network_id) {
            inst.stop_child();
            let _ = fs::remove_file(&inst.toml_path);
        }
        let path = self.instances_dir.join(format!("ezt-{network_id}.toml"));
        if path.exists() {
            let _ = fs::remove_file(&path);
        }
    }

    pub fn get_logs(&self, network_id: &str) -> Vec<String> {
        self.instances
            .get(network_id)
            .and_then(|i| i.logs.lock().ok())
            .map(|b| b.iter().cloned().collect())
            .unwrap_or_default()
    }

    pub fn get_toml(&self, network_id: &str) -> Option<String> {
        let path = self.instances_dir.join(format!("ezt-{network_id}.toml"));
        fs::read_to_string(path).ok()
    }

    pub fn toml_path(&self, network_id: &str) -> PathBuf {
        self.instances_dir.join(format!("ezt-{network_id}.toml"))
    }
}

impl Drop for EasyTierSupervisor {
    fn drop(&mut self) {
        for (_, inst) in self.instances.iter_mut() {
            inst.stop_child();
        }
    }
}

pub fn is_process_elevated() -> bool {
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        Command::new("net")
            .arg("session")
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .creation_flags(CREATE_NO_WINDOW)
            .status()
            .map(|s| s.success())
            .unwrap_or(false)
    }
    #[cfg(unix)]
    {
        if let Ok(status) = fs::read_to_string("/proc/self/status") {
            for line in status.lines() {
                if let Some(rest) = line.strip_prefix("Uid:") {
                    if let Some(euid) = rest.split_whitespace().nth(1) {
                        return euid == "0";
                    }
                }
            }
        }
        false
    }
}

fn spawn_easytier(
    bin_path: &Path,
    toml_path: &Path,
    logs: Arc<Mutex<VecDeque<String>>>,
) -> Result<Child> {
    let mut cmd = Command::new(bin_path);
    cmd.arg("-c")
        .arg(toml_path)
        .stdout(Stdio::piped())
        .stderr(Stdio::piped());
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        const CREATE_NO_WINDOW: u32 = 0x0800_0000;
        cmd.creation_flags(CREATE_NO_WINDOW);
    }
    let mut child = cmd
        .spawn()
        .with_context(|| format!("failed to execute {}", bin_path.display()))?;

    if let Some(stdout) = child.stdout.take() {
        let l = logs.clone();
        thread::spawn(move || {
            for line in BufReader::new(stdout).lines().map_while(Result::ok) {
                if let Ok(mut buf) = l.lock() {
                    if buf.len() >= MAX_LOG_LINES {
                        buf.pop_front();
                    }
                    buf.push_back(line);
                }
            }
        });
    }
    if let Some(stderr) = child.stderr.take() {
        let l = logs;
        thread::spawn(move || {
            for line in BufReader::new(stderr).lines().map_while(Result::ok) {
                if let Ok(mut buf) = l.lock() {
                    if buf.len() >= MAX_LOG_LINES {
                        buf.pop_front();
                    }
                    buf.push_back(format!("[stderr] {line}"));
                }
            }
        });
    }
    Ok(child)
}
