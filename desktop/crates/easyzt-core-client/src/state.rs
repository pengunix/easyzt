use anyhow::{bail, Context, Result};
use serde::{Deserialize, Serialize};
use std::fs;
use std::path::{Path, PathBuf};

use crate::identity::write_private_file;

pub fn default_data_dir() -> PathBuf {
    if let Ok(custom) = std::env::var("EASYZT_DATA_DIR") {
        let trimmed = custom.trim();
        if !trimmed.is_empty() {
            return PathBuf::from(trimmed);
        }
    }
    dirs::config_dir()
        .unwrap_or_else(|| PathBuf::from("."))
        .join("easyzt")
}

pub fn is_valid_network_id(id: &str) -> bool {
    let s = id.trim();
    s.len() == 16 && s.chars().all(|c| c.is_ascii_hexdigit())
}

pub fn normalize_network_id(id: &str) -> Result<String> {
    let s = id.trim().to_ascii_lowercase();
    if !is_valid_network_id(&s) {
        bail!("network_id must be a 16-character hexadecimal string, got '{id}'");
    }
    Ok(s)
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ControllerProfile {
    #[serde(default)]
    pub version: String,
    #[serde(default)]
    pub controller_id: String,
    pub controller_url: String,
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub default_relays: Vec<String>,
    #[serde(default)]
    pub exported_at: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ManagedRoute {
    pub target: String,
    #[serde(default)]
    pub mapped_cidr: String,
    #[serde(default)]
    pub via_node_id: String,
    #[serde(default)]
    pub comment: String,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct JoinedNetworkEntry {
    pub network_id: String,
    #[serde(default = "default_true")]
    pub enabled: bool,
    #[serde(default)]
    pub name: String,
    #[serde(default = "default_unknown_status")]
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
    pub message: String,
    #[serde(default)]
    pub engine_status: String,
    #[serde(default)]
    pub pid: Option<u32>,
}

fn default_true() -> bool {
    true
}

fn default_unknown_status() -> String {
    "pending_sync".to_string()
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ClientConfig {
    #[serde(default = "default_controller_url")]
    pub controller_url: String,
    #[serde(default)]
    pub controller_id: String,
    #[serde(default)]
    pub controller_name: String,
    #[serde(default)]
    pub easytier_core_path: String,
    #[serde(default = "default_sync_interval")]
    pub sync_interval_sec: u64,
    #[serde(default)]
    pub dry_run: bool,
    #[serde(default)]
    pub networks: Vec<JoinedNetworkEntry>,
}

fn default_controller_url() -> String {
    "http://127.0.0.1:8080".to_string()
}

fn default_sync_interval() -> u64 {
    10
}

impl Default for ClientConfig {
    fn default() -> Self {
        Self {
            controller_url: default_controller_url(),
            controller_id: String::new(),
            controller_name: String::new(),
            easytier_core_path: String::new(),
            sync_interval_sec: default_sync_interval(),
            dry_run: false,
            networks: Vec::new(),
        }
    }
}

impl ClientConfig {
    pub fn load_or_default(data_dir: &Path) -> Result<Self> {
        let path = data_dir.join("config.json");
        if !path.exists() {
            return Ok(Self::default());
        }
        let raw = fs::read_to_string(&path)
            .with_context(|| format!("failed to read {}", path.display()))?;
        let mut cfg: ClientConfig = serde_json::from_str(&raw)
            .with_context(|| format!("failed to parse {}", path.display()))?;
        if cfg.sync_interval_sec < 2 {
            cfg.sync_interval_sec = 2;
        }
        cfg.controller_url = cfg.controller_url.trim_end_matches('/').to_string();
        Ok(cfg)
    }

    pub fn save(&self, data_dir: &Path) -> Result<()> {
        let path = data_dir.join("config.json");
        let raw = serde_json::to_string_pretty(self)?;
        write_private_file(&path, raw.as_bytes())
    }
}
