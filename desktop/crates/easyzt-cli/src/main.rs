use anyhow::{Context, Result};
use clap::{Parser, Subcommand};
use easyzt_core_client::ipc::{default_ipc_port, start_ipc_server, IpcClient};
use easyzt_core_client::{default_data_dir, EasyZtManager};
use std::fs;
use std::path::PathBuf;
use std::thread;
use std::time::Duration;

#[derive(Parser)]
#[command(
    name = "easyzt-cli",
    version,
    about = "ZeroTier-style CLI for EasyZT (talks to live systemd daemon over IPC or runs locally)"
)]
struct Cli {
    /// Override local client state directory (or set EASYZT_DATA_DIR)
    #[arg(long, global = true)]
    data_dir: Option<PathBuf>,

    /// Daemon localhost IPC port (or set EASYZT_IPC_PORT)
    #[arg(long, global = true)]
    ipc_port: Option<u16>,

    #[command(subcommand)]
    command: Commands,
}

#[derive(Subcommand)]
enum Commands {
    /// Show local node identity, engine status, and controller status
    Info,
    /// Set self-hosted EasyZT controller URL
    SetController { url: String },
    /// Import easyzt-profile.json from a local file path or HTTP(S) URL
    ImportProfile { source: String },
    /// Join a virtual network by 16-hex Network ID
    Join { network_id: String },
    /// Leave a virtual network by 16-hex Network ID
    Leave { network_id: String },
    /// List joined networks in ZeroTier-cli style table
    Listnetworks,
    /// Show live engine logs for a network from the daemon
    Logs { network_id: String },
    /// Run a single sync & reconcile cycle
    Sync {
        #[arg(long)]
        dry_run: bool,
    },
    /// Run continuous background sync, EasyTier supervisor, and authenticated localhost IPC server
    Daemon {
        #[arg(long)]
        dry_run: bool,
        #[arg(long, default_value_t = 10)]
        interval: u64,
    },
}

fn main() -> Result<()> {
    tracing_subscriber::fmt()
        .with_env_filter(tracing_subscriber::EnvFilter::from_default_env())
        .init();

    let cli = Cli::parse();
    let ipc_port = cli.ipc_port.unwrap_or_else(default_ipc_port);
    let data_dir = cli.data_dir.clone().unwrap_or_else(default_data_dir);

    match cli.command {
        Commands::Info => {
            if let Some(client) = IpcClient::discover(cli.data_dir.as_deref(), ipc_port) {
                let snap = client.status()?;
                print_info(&snap, true);
                return Ok(());
            }
            let mgr = EasyZtManager::open(data_dir, None)?;
            let snap = mgr.snapshot();
            print_info(&snap, false);
        }
        Commands::SetController { url } => {
            let snap = if let Some(client) = IpcClient::discover(cli.data_dir.as_deref(), ipc_port) {
                client.set_controller(&url)?
            } else {
                let mgr = EasyZtManager::open(data_dir, None)?;
                mgr.set_controller_url(&url)?
            };
            println!("controller set to {}", snap.controller_url);
            if !snap.controller_id.is_empty() {
                println!("controller_id: {}", snap.controller_id);
            }
        }
        Commands::ImportProfile { source } => {
            let is_url = source.starts_with("http://") || source.starts_with("https://");
            let profile = if let Some(client) = IpcClient::discover(cli.data_dir.as_deref(), ipc_port) {
                if is_url {
                    client.import_profile_url(&source)?
                } else {
                    let raw = fs::read_to_string(&source)
                        .with_context(|| format!("failed to read profile file {source}"))?;
                    client.import_profile_json(&raw)?
                }
            } else {
                let mgr = EasyZtManager::open(data_dir, None)?;
                if is_url {
                    mgr.import_profile_from_url(&source)?
                } else {
                    let raw = fs::read_to_string(&source)
                        .with_context(|| format!("failed to read profile file {source}"))?;
                    mgr.import_profile_from_str(&raw)?
                }
            };
            println!(
                "imported profile '{}' (controller_id={}, url={})",
                profile.name, profile.controller_id, profile.controller_url
            );
        }
        Commands::Join { network_id } => {
            let snap = if let Some(client) = IpcClient::discover(cli.data_dir.as_deref(), ipc_port) {
                client.join(&network_id)?
            } else {
                let mgr = EasyZtManager::open(data_dir, None)?;
                mgr.join_network(&network_id)?
            };
            if let Some(ref err) = snap.last_error {
                eprintln!(
                    "warning: sync with {} failed: {err}\nhint: run 'easyzt-cli set-controller http://<server>:8080' first",
                    snap.controller_url
                );
            }
            print_networks(&snap);
        }
        Commands::Leave { network_id } => {
            let snap = if let Some(client) = IpcClient::discover(cli.data_dir.as_deref(), ipc_port) {
                client.leave(&network_id)?
            } else {
                let mgr = EasyZtManager::open(data_dir, None)?;
                mgr.leave_network(&network_id)?
            };
            println!("200 leave OK {network_id}");
            print_networks(&snap);
        }
        Commands::Listnetworks => {
            let snap = if let Some(client) = IpcClient::discover(cli.data_dir.as_deref(), ipc_port) {
                client.status()?
            } else {
                let mgr = EasyZtManager::open(data_dir, None)?;
                mgr.snapshot()
            };
            println!("Controller: {}", snap.controller_url);
            if let Some(ref err) = snap.last_error {
                eprintln!("warning: last sync error: {err}");
            }
            print_networks(&snap);
        }
        Commands::Logs { network_id } => {
            if let Some(client) = IpcClient::discover(cli.data_dir.as_deref(), ipc_port) {
                let lines = client.logs(&network_id)?;
                if lines.is_empty() {
                    println!("(no logs yet for {network_id})");
                } else {
                    for line in lines {
                        println!("{line}");
                    }
                }
            } else {
                eprintln!("no running easyzt daemon found (check 'systemctl status easyzt')");
            }
        }
        Commands::Sync { dry_run } => {
            let snap = if !dry_run {
                if let Some(client) = IpcClient::discover(cli.data_dir.as_deref(), ipc_port) {
                    client.sync()?
                } else {
                    let mgr = EasyZtManager::open(data_dir, None)?;
                    mgr.sync_once()?
                }
            } else {
                let mgr = EasyZtManager::open(data_dir, Some(true))?;
                mgr.sync_once()?
            };
            print_networks(&snap);
        }
        Commands::Daemon { dry_run, interval } => {
            let mgr = EasyZtManager::open(data_dir.clone(), if dry_run { Some(true) } else { None })?;
            let bound_port = start_ipc_server(mgr.clone(), &data_dir, ipc_port)?;
            let sec = interval.max(2);
            let snap = mgr.snapshot();
            println!(
                "EasyZT daemon running (node_id={}, data_dir={}, ipc=127.0.0.1:{bound_port}, interval={}s, dry_run={dry_run})",
                snap.node_id,
                data_dir.display(),
                sec
            );
            if let Some(bin) = snap.resolved_easytier_path {
                println!("easytier-core: {bin}");
            } else {
                eprintln!("warning: easytier-core binary not found yet");
            }
            loop {
                match mgr.sync_once() {
                    Ok(snap) => {
                        println!(
                            "[sync] ok controller={} networks={}",
                            snap.controller_id,
                            snap.networks.len()
                        );
                    }
                    Err(err) => {
                        eprintln!("[sync] error: {err}");
                    }
                }
                thread::sleep(Duration::from_secs(sec));
            }
        }
    }
    Ok(())
}

fn print_info(snap: &easyzt_core_client::ClientSnapshot, via_daemon: bool) {
    let state = if snap.controller_online {
        "ONLINE"
    } else {
        "OFFLINE"
    };
    let mode = if via_daemon { " (via daemon)" } else { " (local mode)" };
    println!(
        "200 info {} {} {}{} ({})",
        snap.node_id, snap.app_version, state, mode, snap.controller_url
    );
    println!("data_dir: {}", snap.data_dir);
    if let Some(ref bin) = snap.resolved_easytier_path {
        println!("easytier-core: {bin}");
    } else {
        println!("easytier-core: not found");
    }
}

fn print_networks(snap: &easyzt_core_client::ClientSnapshot) {
    println!(
        "{:<18} {:<18} {:<14} {:<16} {:<18} {}",
        "NETWORK ID", "NAME", "STATUS", "ASSIGNED IP", "ENGINE", "REV"
    );
    for n in &snap.networks {
        let name = if n.name.is_empty() { "-" } else { &n.name };
        let ip = if n.assigned_ip.is_empty() {
            "-"
        } else {
            &n.assigned_ip
        };
        println!(
            "{:<18} {:<18} {:<14} {:<16} {:<18} r{}",
            n.network_id,
            name,
            n.status.to_ascii_uppercase(),
            ip,
            n.engine_status,
            n.revision
        );
    }
}
