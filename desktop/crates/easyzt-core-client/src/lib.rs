pub mod api;
pub mod engine;
pub mod identity;
pub mod ipc;
pub mod manager;
pub mod state;

pub use manager::{ClientSnapshot, EasyZtManager};
pub use state::{
    default_data_dir, is_valid_network_id, normalize_network_id, ClientConfig, ControllerProfile,
    JoinedNetworkEntry,
};

#[cfg(test)]
mod tests {
    use super::*;
    use crate::api::SyncedNetworkConfig;
    use crate::engine::EasyTierSupervisor;
    use crate::identity::NodeIdentity;
    use std::fs;
    use std::time::{SystemTime, UNIX_EPOCH};

    fn temp_dir(label: &str) -> std::path::PathBuf {
        let nanos = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .unwrap()
            .as_nanos();
        let dir = std::env::temp_dir().join(format!("easyzt-unit-{label}-{nanos}"));
        fs::create_dir_all(&dir).unwrap();
        dir
    }

    #[test]
    fn identity_persists_with_valid_hex_lengths() {
        let dir = temp_dir("id");
        let id1 = NodeIdentity::load_or_create(&dir).unwrap();
        assert_eq!(id1.node_id.len(), 10);
        assert!(id1.node_id.chars().all(|c| c.is_ascii_hexdigit()));
        assert_eq!(id1.device_secret.len(), 64);

        let id2 = NodeIdentity::load_or_create(&dir).unwrap();
        assert_eq!(id1.node_id, id2.node_id);
        assert_eq!(id1.device_secret, id2.device_secret);
        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn validates_network_id() {
        assert!(is_valid_network_id("0123456789abcdef"));
        assert!(is_valid_network_id("ABCDEF0123456789"));
        assert!(!is_valid_network_id("1234"));
        assert!(!is_valid_network_id("0123456789abcdeg"));
        assert_eq!(
            normalize_network_id("ABCDEF0123456789").unwrap(),
            "abcdef0123456789"
        );
    }

    #[test]
    fn supervisor_writes_toml_in_dry_run_and_cleans_up_on_revoke() {
        let dir = temp_dir("sup");
        let mut sup = EasyTierSupervisor::new(&dir, String::new());
        let sample_toml = r#"
instance_name = "ezt-0123456789abcdef"
ipv4 = "10.144.0.2/24"
[network_identity]
network_name = "ezt-0123456789abcdef"
network_secret = "secret123"
"#;
        let synced = vec![SyncedNetworkConfig {
            network_id: "0123456789abcdef".to_string(),
            name: "Home".to_string(),
            status: "authorized".to_string(),
            revision: 2,
            cidr: "10.144.0.0/24".to_string(),
            assigned_ip: "10.144.0.2".to_string(),
            routes: vec![],
            relays: vec![],
            easytier_toml: sample_toml.to_string(),
            message: String::new(),
        }];

        let statuses = sup.reconcile(&synced, true).unwrap();
        assert_eq!(
            statuses.get("0123456789abcdef").unwrap().engine_status,
            "dry_run_ready"
        );
        let toml_path = sup.toml_path("0123456789abcdef");
        assert!(toml_path.exists());

        // Revocation removes the TOML file from disk.
        let statuses_after = sup.reconcile(&[], true).unwrap();
        assert!(statuses_after.is_empty());
        assert!(!toml_path.exists());
        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn dry_run_override_does_not_persist_to_config_file() {
        let dir = temp_dir("dryrun");
        let cfg = ClientConfig::default();
        assert!(!cfg.dry_run);
        cfg.save(&dir).unwrap();

        let mgr = EasyZtManager::open(dir.clone(), Some(true)).unwrap();
        assert!(mgr.snapshot().dry_run);
        // Any operation that saves config.json must NOT persist the transient dry_run_override.
        let _ = mgr.set_controller_url("http://127.0.0.1:1").unwrap();
        let reloaded = ClientConfig::load_or_default(&dir).unwrap();
        assert!(!reloaded.dry_run);
        assert!(mgr.snapshot().dry_run);
        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn ipc_server_enforces_auth_and_serves_status() {
        let dir = temp_dir("ipc");
        let mgr = EasyZtManager::open(dir.clone(), Some(true)).unwrap();
        let port = ipc::start_ipc_server(mgr, &dir, 0).unwrap();
        let token = ipc::load_or_create_authtoken(&dir).unwrap();

        // Unauthorized request must fail with 401.
        let bad_client = ipc::IpcClient::new(port, "wrong-token-12345678".to_string());
        assert!(bad_client.status().is_err());

        // Authorized client reads status.
        let client = ipc::IpcClient::new(port, token);
        let snap = client.status().unwrap();
        assert_eq!(snap.node_id.len(), 10);

        let _ = fs::remove_dir_all(&dir);
    }
}
