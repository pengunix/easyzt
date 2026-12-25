use easyzt_core_client::{default_data_dir, ClientSnapshot, ControllerProfile, EasyZtManager};
use tauri::{
    menu::{Menu, MenuItem},
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    Manager, State, WindowEvent,
};

struct AppState {
    mgr: EasyZtManager,
}

#[tauri::command]
fn get_snapshot(state: State<'_, AppState>) -> ClientSnapshot {
    state.mgr.snapshot()
}

#[tauri::command]
fn join_network(state: State<'_, AppState>, network_id: String) -> Result<ClientSnapshot, String> {
    state.mgr.join_network(&network_id).map_err(|e| e.to_string())
}

#[tauri::command]
fn leave_network(state: State<'_, AppState>, network_id: String) -> Result<ClientSnapshot, String> {
    state.mgr.leave_network(&network_id).map_err(|e| e.to_string())
}

#[tauri::command]
fn toggle_network(
    state: State<'_, AppState>,
    network_id: String,
    enabled: bool,
) -> Result<ClientSnapshot, String> {
    state
        .mgr
        .toggle_network(&network_id, enabled)
        .map_err(|e| e.to_string())
}

#[tauri::command]
fn sync_now(state: State<'_, AppState>) -> Result<ClientSnapshot, String> {
    state.mgr.sync_once().map_err(|e| e.to_string())
}

#[tauri::command]
fn set_controller_url(state: State<'_, AppState>, url: String) -> Result<ClientSnapshot, String> {
    state.mgr.set_controller_url(&url).map_err(|e| e.to_string())
}

#[tauri::command]
fn import_profile_json(
    state: State<'_, AppState>,
    json_text: String,
) -> Result<ControllerProfile, String> {
    state
        .mgr
        .import_profile_from_str(&json_text)
        .map_err(|e| e.to_string())
}

#[tauri::command]
fn import_profile_url(
    state: State<'_, AppState>,
    url: String,
) -> Result<ControllerProfile, String> {
    state
        .mgr
        .import_profile_from_url(&url)
        .map_err(|e| e.to_string())
}

#[tauri::command]
fn update_settings(
    state: State<'_, AppState>,
    easytier_path: String,
    sync_interval_sec: u64,
    dry_run: bool,
) -> Result<ClientSnapshot, String> {
    state
        .mgr
        .update_settings(easytier_path, sync_interval_sec, dry_run)
        .map_err(|e| e.to_string())
}

#[tauri::command]
fn get_network_logs(state: State<'_, AppState>, network_id: String) -> Vec<String> {
    state.mgr.get_logs(&network_id)
}

#[tauri::command]
fn get_network_toml(state: State<'_, AppState>, network_id: String) -> Option<String> {
    state.mgr.get_toml(&network_id)
}

#[tauri::command]
fn relaunch_as_admin(app: tauri::AppHandle) -> Result<(), String> {
    #[cfg(windows)]
    {
        use std::os::windows::process::CommandExt;
        let exe = std::env::current_exe().map_err(|e| e.to_string())?;
        let escaped = exe.display().to_string().replace('\'', "''");
        let ps_cmd = format!("Start-Process -FilePath '{escaped}' -Verb RunAs");
        std::process::Command::new("powershell")
            .args(["-NoProfile", "-Command", &ps_cmd])
            .creation_flags(0x0800_0000)
            .spawn()
            .map_err(|e| format!("failed to relaunch as administrator: {e}"))?;
        app.exit(0);
        return Ok(());
    }
    #[cfg(not(windows))]
    {
        let _ = app;
        Err("On Linux, use the systemd daemon ('sudo ./scripts/install-linux.sh') or grant TUN capability: sudo setcap cap_net_admin,cap_net_raw+eip /opt/easytier/easytier-core".to_string())
    }
}

pub fn run() {
    tracing_subscriber::fmt()
        .with_env_filter(tracing_subscriber::EnvFilter::from_default_env())
        .init();

    let mgr = EasyZtManager::open(default_data_dir(), None).expect("failed to initialize EasyZT manager");
    mgr.start_background_sync();

    tauri::Builder::default()
        .manage(AppState { mgr: mgr.clone() })
        .on_window_event(|window, event| {
            if let WindowEvent::CloseRequested { api, .. } = event {
                // Keep VPN tunnels alive in the background; quit via system tray menu.
                let _ = window.hide();
                api.prevent_close();
            }
        })
        .setup(|app| {
            let show_item = MenuItem::with_id(app, "show", "Show EasyZT", true, None::<&str>)?;
            let sync_item = MenuItem::with_id(app, "sync", "Sync Now", true, None::<&str>)?;
            let quit_item = MenuItem::with_id(app, "quit", "Quit", true, None::<&str>)?;
            let menu = Menu::with_items(app, &[&show_item, &sync_item, &quit_item])?;

            if let Some(icon) = app.default_window_icon().cloned() {
                let _tray = TrayIconBuilder::new()
                    .icon(icon)
                    .menu(&menu)
                    .tooltip("EasyZT")
                    .on_menu_event(|app, event| match event.id.as_ref() {
                        "show" => {
                            if let Some(win) = app.get_webview_window("main") {
                                let _ = win.show();
                                let _ = win.set_focus();
                            }
                        }
                        "sync" => {
                            if let Some(state) = app.try_state::<AppState>() {
                                state.mgr.trigger_sync();
                            }
                        }
                        "quit" => {
                            app.exit(0);
                        }
                        _ => {}
                    })
                    .on_tray_icon_event(|tray, event| {
                        if let TrayIconEvent::Click {
                            button: MouseButton::Left,
                            button_state: MouseButtonState::Up,
                            ..
                        } = event
                        {
                            if let Some(win) = tray.app_handle().get_webview_window("main") {
                                let _ = win.show();
                                let _ = win.set_focus();
                            }
                        }
                    })
                    .build(app)?;
            }
            Ok(())
        })
        .invoke_handler(tauri::generate_handler![
            get_snapshot,
            join_network,
            leave_network,
            toggle_network,
            sync_now,
            set_controller_url,
            import_profile_json,
            import_profile_url,
            update_settings,
            get_network_logs,
            get_network_toml,
            relaunch_as_admin,
        ])
        .run(tauri::generate_context!())
        .expect("error while running EasyZT desktop app");
}
