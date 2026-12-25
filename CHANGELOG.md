# Changelog

## v1.0.0 (2026-12-25)

Initial release of **EasyZT** — a fully self-hosted, ZeroTier-style control plane and multi-platform client suite built on **EasyTier**.

### Added
- **Controller Backend (`server/`)**:
  - Zero-external-dependency Go + SQLite3 (CGo, WAL mode) REST API with embedded Web Admin Console.
  - 10-hex Controller ID & 16-hex Network ID generation, automatic IPv4 IPAM, anti-spoofing device secret binding (`sha256`), secret rotation, managed routes, custom relays (Moons), and importable `easyzt-profile.json`.
  - Strict zero-leakage policy: `pending_auth` and `revoked` devices never receive `network_secret` or compiled EasyTier TOML.
- **Linux Systemd Daemon & Local IPC (`desktop/`, `packaging/systemd/`, `scripts/`)**:
  - ZeroTier-style `easyzt.service` running continuously with `CAP_NET_ADMIN` / `CAP_NET_RAW`.
  - Authenticated localhost IPC (`127.0.0.1:9994` + `authtoken.secret`) enabling passwordless `easyzt-cli` management (`info`, `set-controller`, `import-profile`, `join`, `leave`, `listnetworks`, `logs`, `sync`).
  - One-click `scripts/install-linux.sh` and `scripts/uninstall-linux.sh`.
- **Cross-Platform Desktop GUI (`desktop/src-tauri/`, `desktop/ui/`)**:
  - Tauri v2 desktop app for Linux & Windows with system tray close-to-tray behavior.
  - Full Windows support: `CREATE_NO_WINDOW` child process spawning, `COMPUTERNAME` hostname detection, `easytier-core.exe` & `wintun.dll` discovery, Administrator UAC detection & one-click relaunch button, multi-resolution `icon.ico`, NSIS installer & WebView2 bootstrapper config.
- **Android App (`android/`)**:
  - Kotlin + Jetpack Compose (Material 3) + `VpnService` (Android 14+ `FOREGROUND_SERVICE_TYPE_SPECIAL_USE`) + Quick Settings Tile.
  - Exact 12-method JNI bridge matching `EasyTier/easytier-contrib/easytier-android-jni`.
  - Configurable `EASYZT_DEFAULT_CONTROLLER_URL` Gradle property for clean builds.
- **GitHub Actions (`.github/workflows/`)**:
  - `ci.yml` for Go server, Linux & Windows Rust builds/tests, and Android JNI/XML verification.
  - `release.yml` for automated multi-platform GitHub Release packaging on `v*` tags.
