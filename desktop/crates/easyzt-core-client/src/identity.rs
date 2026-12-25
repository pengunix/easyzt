use anyhow::{Context, Result};
use rand::RngCore;
use serde::{Deserialize, Serialize};
use std::fs;
use std::path::Path;

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct NodeIdentity {
    pub node_id: String,
    pub device_secret: String,
    pub hostname: String,
    pub os: String,
    pub arch: String,
}

impl NodeIdentity {
    pub fn generate() -> Self {
        let mut node_bytes = [0u8; 5];
        let mut secret_bytes = [0u8; 32];
        rand::thread_rng().fill_bytes(&mut node_bytes);
        rand::thread_rng().fill_bytes(&mut secret_bytes);
        Self {
            node_id: hex::encode(node_bytes),
            device_secret: hex::encode(secret_bytes),
            hostname: detect_hostname(),
            os: std::env::consts::OS.to_string(),
            arch: std::env::consts::ARCH.to_string(),
        }
    }

    pub fn load_or_create(data_dir: &Path) -> Result<Self> {
        fs::create_dir_all(data_dir)
            .with_context(|| format!("failed to create data dir {}", data_dir.display()))?;
        let path = data_dir.join("identity.json");
        if path.exists() {
            let raw = fs::read_to_string(&path)
                .with_context(|| format!("failed to read {}", path.display()))?;
            let mut id: NodeIdentity = serde_json::from_str(&raw)
                .with_context(|| format!("failed to parse {}", path.display()))?;
            if id.hostname.trim().is_empty() {
                id.hostname = detect_hostname();
            }
            id.os = std::env::consts::OS.to_string();
            id.arch = std::env::consts::ARCH.to_string();
            return Ok(id);
        }
        let id = Self::generate();
        let json = serde_json::to_string_pretty(&id)?;
        write_private_file(&path, json.as_bytes())?;
        Ok(id)
    }
}

pub fn write_private_file(path: &Path, data: &[u8]) -> Result<()> {
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent)?;
    }
    let tmp = path.with_extension("tmp");
    fs::write(&tmp, data).with_context(|| format!("failed to write {}", tmp.display()))?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        let perms = fs::Permissions::from_mode(0o600);
        let _ = fs::set_permissions(&tmp, perms);
    }
    fs::rename(&tmp, path).with_context(|| format!("failed to rename {}", path.display()))?;
    Ok(())
}

fn detect_hostname() -> String {
    for var in ["COMPUTERNAME", "HOSTNAME"] {
        if let Ok(h) = std::env::var(var) {
            let t = h.trim();
            if !t.is_empty() {
                return t.chars().take(32).collect();
            }
        }
    }
    if let Ok(h) = fs::read_to_string("/etc/hostname") {
        let t = h.trim();
        if !t.is_empty() {
            return t.chars().take(32).collect();
        }
    }
    "easyzt-node".to_string()
}
