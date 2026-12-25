use anyhow::{bail, Context, Result};
use chrono::Utc;
use serde::{Deserialize, Serialize};
use std::path::PathBuf;
use std::sync::{mpsc, Arc, Mutex};
use std::thread;
use std::time::Duration;

use crate::api::{
    ControllerApi, DesiredNetworkRequest, LeaveRequest, MemberRuntime, SyncRequest,
    SyncedNetworkConfig, APP_VERSION,
};
use crate::engine::{is_process_elevated, EasyTierSupervisor};
use crate::identity::NodeIdentity;
use crate::state::{normalize_network_id, ClientConfig, ControllerProfile, JoinedNetworkEntry};

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ClientSnapshot {
    pub node_id: String,
    pub hostname: String,
    pub os: String,
    pub arch: String,
    pub app_version: String,
    pub data_dir: String,
    pub controller_url: String,
    pub controller_id: String,
    pub controller_name: String,
    pub controller_online: bool,
    pub last_sync_at: Option<String>,
    pub last_error: Option<String>,
    pub easytier_core_path: String,
    pub resolved_easytier_path: Option<String>,
    pub is_elevated: bool,
    pub wintun_ready: bool,
    pub sync_interval_sec: u64,
    pub dry_run: bool,
    pub networks: Vec<JoinedNetworkEntry>,
}

struct Inner {
    data_dir: PathBuf,
    identity: NodeIdentity,
    config: ClientConfig,
    dry_run_override: Option<bool>,
    api: ControllerApi,
    supervisor: EasyTierSupervisor,
    controller_online: bool,
    last_sync_at: Option<String>,
    last_error: Option<String>,
}

#[derive(Clone)]
pub struct EasyZtManager {
    inner: Arc<Mutex<Inner>>,
    wake_tx: Arc<Mutex<Option<mpsc::Sender<()>>>>,
}

impl EasyZtManager {
    pub fn open(data_dir: PathBuf, dry_run_override: Option<bool>) -> Result<Self> {
        let identity = NodeIdentity::load_or_create(&data_dir)?;
        let config = ClientConfig::load_or_default(&data_dir)?;
        let supervisor = EasyTierSupervisor::new(&data_dir, config.easytier_core_path.clone());
        Ok(Self {
            inner: Arc::new(Mutex::new(Inner {
                data_dir,
                identity,
                config,
                dry_run_override,
                api: ControllerApi::new(),
                supervisor,
                controller_online: false,
                last_sync_at: None,
                last_error: None,
            })),
            wake_tx: Arc::new(Mutex::new(None)),
        })
    }

    pub fn start_background_sync(&self) {
        let (tx, rx) = mpsc::channel::<()>();
        if let Ok(mut guard) = self.wake_tx.lock() {
            if guard.is_some() {
                return;
            }
            *guard = Some(tx);
        }
        let mgr = self.clone();
        thread::spawn(move || {
            loop {
                let _ = mgr.sync_once();
                let interval = mgr
                    .inner
                    .lock()
                    .map(|i| i.config.sync_interval_sec.max(2))
                    .unwrap_or(10);
                let _ = rx.recv_timeout(Duration::from_secs(interval));
            }
        });
    }

    pub fn trigger_sync(&self) {
        if let Ok(guard) = self.wake_tx.lock() {
            if let Some(ref tx) = *guard {
                let _ = tx.send(());
            }
        }
    }

    pub fn snapshot(&self) -> ClientSnapshot {
        let inner = self.inner.lock().unwrap();
        let resolved = inner
            .supervisor
            .resolve_binary()
            .map(|p| p.display().to_string());
        ClientSnapshot {
            node_id: inner.identity.node_id.clone(),
            hostname: inner.identity.hostname.clone(),
            os: inner.identity.os.clone(),
            arch: inner.identity.arch.clone(),
            app_version: APP_VERSION.to_string(),
            data_dir: inner.data_dir.display().to_string(),
            controller_url: inner.config.controller_url.clone(),
            controller_id: inner.config.controller_id.clone(),
            controller_name: inner.config.controller_name.clone(),
            controller_online: inner.controller_online,
            last_sync_at: inner.last_sync_at.clone(),
            last_error: inner.last_error.clone(),
            easytier_core_path: inner.config.easytier_core_path.clone(),
            resolved_easytier_path: resolved,
            is_elevated: is_process_elevated(),
            wintun_ready: inner.supervisor.has_wintun_dll(),
            sync_interval_sec: inner.config.sync_interval_sec,
            dry_run: inner.dry_run_override.unwrap_or(inner.config.dry_run),
            networks: inner.config.networks.clone(),
        }
    }

    pub fn set_controller_url(&self, url: &str) -> Result<ClientSnapshot> {
        let trimmed = url.trim().trim_end_matches('/').to_string();
        if !trimmed.starts_with("http://") && !trimmed.starts_with("https://") {
            bail!("controller URL must start with http:// or https://");
        }
        {
            let mut inner = self.inner.lock().unwrap();
            inner.config.controller_url = trimmed.clone();
            inner.config.controller_id.clear();
            inner.config.controller_name.clear();
            inner.config.save(&inner.data_dir)?;
            if let Ok(info) = inner.api.get_controller_info(&trimmed) {
                inner.config.controller_id = info.controller_id;
                inner.config.controller_name = info.name;
                inner.controller_online = true;
                inner.config.save(&inner.data_dir)?;
            }
        }
        self.trigger_sync();
        Ok(self.snapshot())
    }

    pub fn import_profile_from_str(&self, json_str: &str) -> Result<ControllerProfile> {
        let profile: ControllerProfile =
            serde_json::from_str(json_str).context("invalid easyzt-profile.json content")?;
        if !profile.controller_url.starts_with("http://")
            && !profile.controller_url.starts_with("https://")
        {
            bail!("profile controller_url must start with http:// or https://");
        }
        {
            let mut inner = self.inner.lock().unwrap();
            inner.config.controller_url = profile.controller_url.trim_end_matches('/').to_string();
            inner.config.controller_id = profile.controller_id.clone();
            inner.config.controller_name = profile.name.clone();
            inner.config.save(&inner.data_dir)?;
        }
        self.trigger_sync();
        Ok(profile)
    }

    pub fn import_profile_from_url(&self, url: &str) -> Result<ControllerProfile> {
        let api = { self.inner.lock().unwrap().api.clone() };
        let profile = api.fetch_controller_profile(url)?;
        let json = serde_json::to_string(&profile)?;
        self.import_profile_from_str(&json)
    }

    pub fn update_settings(
        &self,
        easytier_path: String,
        sync_interval_sec: u64,
        dry_run: bool,
    ) -> Result<ClientSnapshot> {
        {
            let mut inner = self.inner.lock().unwrap();
            inner.config.easytier_core_path = easytier_path.trim().to_string();
            inner.config.sync_interval_sec = sync_interval_sec.max(2);
            inner.config.dry_run = dry_run;
            inner.dry_run_override = None;
            let bin_path = inner.config.easytier_core_path.clone();
            inner.supervisor.set_configured_bin(bin_path);
            inner.config.save(&inner.data_dir)?;
        }
        self.trigger_sync();
        Ok(self.snapshot())
    }

    pub fn join_network(&self, network_id: &str) -> Result<ClientSnapshot> {
        let id = normalize_network_id(network_id)?;
        {
            let mut inner = self.inner.lock().unwrap();
            if let Some(existing) = inner
                .config
                .networks
                .iter_mut()
                .find(|n| n.network_id == id)
            {
                existing.enabled = true;
            } else {
                inner.config.networks.push(JoinedNetworkEntry {
                    network_id: id,
                    enabled: true,
                    name: String::new(),
                    status: "pending_sync".to_string(),
                    revision: 0,
                    cidr: String::new(),
                    assigned_ip: String::new(),
                    routes: Vec::new(),
                    relays: Vec::new(),
                    message: "waiting for first sync".to_string(),
                    engine_status: "stopped".to_string(),
                    pid: None,
                });
            }
            inner.config.save(&inner.data_dir)?;
        }
        let _ = self.sync_once();
        Ok(self.snapshot())
    }

    pub fn leave_network(&self, network_id: &str) -> Result<ClientSnapshot> {
        let id = normalize_network_id(network_id)?;
        let (base_url, req) = {
            let inner = self.inner.lock().unwrap();
            (
                inner.config.controller_url.clone(),
                LeaveRequest {
                    node_id: inner.identity.node_id.clone(),
                    device_secret: inner.identity.device_secret.clone(),
                    network_id: id.clone(),
                },
            )
        };
        let api = { self.inner.lock().unwrap().api.clone() };
        let _ = api.leave(&base_url, &req);

        let mut inner = self.inner.lock().unwrap();
        inner.supervisor.stop_and_cleanup(&id);
        inner.config.networks.retain(|n| n.network_id != id);
        inner.config.save(&inner.data_dir)?;
        drop(inner);
        Ok(self.snapshot())
    }

    pub fn toggle_network(&self, network_id: &str, enabled: bool) -> Result<ClientSnapshot> {
        let id = normalize_network_id(network_id)?;
        {
            let mut inner = self.inner.lock().unwrap();
            if let Some(n) = inner
                .config
                .networks
                .iter_mut()
                .find(|n| n.network_id == id)
            {
                n.enabled = enabled;
                if !enabled {
                    n.engine_status = "disabled".to_string();
                    n.pid = None;
                }
            }
            if !enabled {
                inner.supervisor.stop_and_cleanup(&id);
            }
            inner.config.save(&inner.data_dir)?;
        }
        if enabled {
            let _ = self.sync_once();
        }
        Ok(self.snapshot())
    }

    pub fn sync_once(&self) -> Result<ClientSnapshot> {
        let (base_url, req, dry_run, api) = {
            let inner = self.inner.lock().unwrap();
            let desired: Vec<DesiredNetworkRequest> = inner
                .config
                .networks
                .iter()
                .filter(|n| n.enabled)
                .map(|n| DesiredNetworkRequest {
                    network_id: n.network_id.clone(),
                    revision: n.revision,
                    runtime: Some(MemberRuntime {
                        status: if n.engine_status == "running" {
                            "running".to_string()
                        } else {
                            n.engine_status.clone()
                        },
                        peer_count: 0,
                    }),
                })
                .collect();
            let req = SyncRequest {
                node_id: inner.identity.node_id.clone(),
                device_secret: inner.identity.device_secret.clone(),
                hostname: inner.identity.hostname.clone(),
                os: inner.identity.os.clone(),
                arch: inner.identity.arch.clone(),
                app_version: APP_VERSION.to_string(),
                desired_networks: desired,
            };
            (
                inner.config.controller_url.clone(),
                req,
                inner.dry_run_override.unwrap_or(inner.config.dry_run),
                inner.api.clone(),
            )
        };

        let resp_res = api.sync(&base_url, &req);
        let mut inner = self.inner.lock().unwrap();
        match resp_res {
            Ok(resp) => {
                inner.controller_online = true;
                inner.last_error = None;
                inner.last_sync_at = Some(Utc::now().to_rfc3339());
                if !resp.controller_id.is_empty() {
                    inner.config.controller_id = resp.controller_id;
                }

                let authorized_nets: Vec<SyncedNetworkConfig> = resp
                    .networks
                    .iter()
                    .filter(|n| n.status == "authorized")
                    .cloned()
                    .collect();
                let engine_statuses = inner.supervisor.reconcile(&authorized_nets, dry_run)?;

                for synced in resp.networks {
                    if let Some(local) = inner
                        .config
                        .networks
                        .iter_mut()
                        .find(|n| n.network_id == synced.network_id)
                    {
                        local.name = synced.name;
                        local.status = synced.status.clone();
                        local.revision = synced.revision;
                        local.cidr = synced.cidr;
                        local.assigned_ip = synced.assigned_ip;
                        local.routes = synced.routes;
                        local.relays = synced.relays;
                        local.message = synced.message;
                        if let Some(st) = engine_statuses.get(&local.network_id) {
                            local.engine_status = st.engine_status.clone();
                            local.pid = st.pid;
                        } else {
                            local.engine_status = "stopped".to_string();
                            local.pid = None;
                        }
                    }
                }
                inner.config.save(&inner.data_dir)?;
            }
            Err(err) => {
                inner.controller_online = false;
                inner.last_error = Some(err.to_string());
                drop(inner);
                return Err(err);
            }
        }
        drop(inner);
        Ok(self.snapshot())
    }

    pub fn get_logs(&self, network_id: &str) -> Vec<String> {
        let id = network_id.trim().to_ascii_lowercase();
        self.inner.lock().unwrap().supervisor.get_logs(&id)
    }

    pub fn get_toml(&self, network_id: &str) -> Option<String> {
        let id = network_id.trim().to_ascii_lowercase();
        self.inner.lock().unwrap().supervisor.get_toml(&id)
    }
}
