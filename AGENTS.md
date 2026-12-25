# AGENTS.md — EasyZT Developer & Agent Guidelines

This document describes the architecture, invariants, build/test commands, and conventions for contributors and AI coding agents working in **EasyZT**.

---

## 1. Project Overview

**EasyZT** provides a fully self-hosted, ZeroTier-style control plane and multi-platform client suite powered by **EasyTier**. Users only need a **Controller URL** (or importable `easyzt-profile.json`) and a **16-hex Network ID** to join an encrypted P2P/relay mesh network.

### Repository Map

| Path | Language / Stack | Responsibility |
| :--- | :--- | :--- |
| `server/` | Go 1.22+ (stdlib + CGo `libsqlite3`) | Controller REST API, IPAM, EasyTier TOML compiler, embedded Web Admin Console (`server/web/`). **Zero external Go module dependencies.** |
| `desktop/crates/easyzt-core-client/` | Rust 2021 | Shared client library: identity (`node_id` + `device_secret`), HTTP/HTTPS API (`rustls` + `webpki-roots`), `EasyTierSupervisor`, `EasyZtManager`, localhost IPC server/client. |
| `desktop/crates/easyzt-cli/` | Rust 2021 (`clap`) | ZeroTier-style CLI & systemd daemon entrypoint (`info`, `set-controller`, `import-profile`, `join`, `leave`, `listnetworks`, `logs`, `sync`, `daemon`). |
| `desktop/src-tauri/` + `desktop/ui/` | Tauri v2 + HTML/JS | Cross-platform desktop GUI (Linux & Windows) with system tray close-to-hide and Windows UAC relaunch helper. |
| `android/` | Kotlin + Jetpack Compose (M3) | Android client with `VpnService`, Quick Settings Tile, and exact JNI bindings for `libeasytier_android_jni.so`. |
| `packaging/systemd/` | systemd | `easyzt.service` unit with ambient `CAP_NET_ADMIN`/`CAP_NET_RAW`/`CAP_NET_BIND_SERVICE`. |
| `packaging/windows/` | Markdown | Windows portable ZIP and NSIS usage guide. |
| `scripts/` | Bash | `install-linux.sh`, `uninstall-linux.sh`, `build-android-jni.sh`. |
| `docker/` | Docker | Multi-stage `Dockerfile.server` and `docker-compose.yml` (Controller + EasyTier Relay). |
| `.github/workflows/` | GitHub Actions | `ci.yml` (PR/push checks) and `release.yml` (multi-platform `v*` release builds). |
| `docs/` | Markdown | User guides (`deployment.md`, `client-guide.md`, `api.md`, `zerotier-vs-easytier.md`). |

---

## 2. Non-Negotiable Architectural & Security Invariants

### Server (`server/`)
1. **Zero external Go dependencies**: Keep `server/go.mod` free of third-party packages. SQLite access goes through `server/internal/sqlite/sqlite.go` linking system `libsqlite3` (`#cgo pkg-config: sqlite3`).
2. **CGo SQLite safety**: Always pass `SQLITE_TRANSIENT` for text/blob binds (via `ez_bind_text` / `ez_bind_blob`) and preserve mutex locking + `SQLITE_OPEN_FULLMUTEX` + `PRAGMA foreign_keys = ON` + `WAL` journal mode.
3. **ZeroTier-style ID formats**:
   - `controller_id` and `node_id`: **10 lowercase hex chars** (5 random bytes).
   - `network_id`: **16 lowercase hex chars** (`<10-hex controller_id><6-hex suffix>`).
4. **Device anti-spoofing**: On a node's first `/api/v1/client/sync`, store `sha256(device_secret)`. Reject any subsequent request with a mismatched secret using HTTP `401` (`constant-time` compare).
5. **Zero secret leakage**: When a member's status is `pending_auth`, `revoked`, or `not_found`, `/api/v1/client/sync` MUST omit `easytier_toml` and never expose `et_network_secret`.
6. **EasyTier v2.x TOML schema alignment**: `server/internal/compiler/toml.go` must emit fields matching `EasyTier/easytier-core/src/config/toml.rs`:
   - `instance_name`, `instance_id` (deterministic UUIDv5), `hostname`, `ipv4 = "<ip>/<prefix>"`, `dhcp = false`, `listeners`
   - `[network_identity]` (`network_name`, `network_secret`)
   - `[[peer]]` (`uri`)
   - `[[proxy_network]]` (`cidr`, optional `mapped_cidr`)
   - `[flags]` (`default_protocol`, `enable_encryption`, `enable_ipv6`, `mtu`, `latency_first`, `enable_exit_node`, `enable_kcp_proxy`, `enable_quic_proxy`, `accept_dns`, `private_mode`, `disable_p2p`, `multi_thread`)
   - Output must be deterministic (sorted peers & proxy CIDRs) and properly TOML-escaped.

### Desktop, CLI & Daemon (`desktop/`)
1. **Transient `dry_run` override**: `EasyZtManager::open(..., dry_run_override)` MUST keep `dry_run_override` in memory on `Inner` and never persist it into `config.json`. Only explicit `update_settings(..., dry_run)` writes `config.dry_run`.
2. **Secret cleanup**: On revocation, disable, or `leave`, `EasyTierSupervisor` MUST kill the child `easytier-core` process and delete `instances/ezt-<network_id>.toml` from disk. All written identity/config/TOML files use mode `0600` on Unix.
3. **Daemon IPC contract** (`crates/easyzt-core-client/src/ipc.rs`):
   - Bind strictly to `127.0.0.1:<port>` (default `9994`, env `EASYZT_IPC_PORT`). Never bind to `0.0.0.0`.
   - Require `X-EasyZT-Auth: <token>` matching `authtoken.secret` (constant-time compare, mode `0640` on Unix for the `easyzt` group).
   - `easyzt-cli` discovers a live daemon in: explicit `--data-dir`, `/var/lib/easyzt` (Linux), `C:\ProgramData\EasyZT` (Windows), then `default_data_dir()`, falling back cleanly to local file mode if no daemon responds.
4. **Windows compatibility**:
   - Check `COMPUTERNAME` before `HOSTNAME` / `/etc/hostname` in `identity.rs`.
   - Always pass `CREATE_NO_WINDOW` (`0x0800_0000`) when spawning `easytier-core.exe`, `net session`, or PowerShell elevation commands.
   - Maintain `is_process_elevated()` and `has_wintun_dll()` reporting in `ClientSnapshot`.
   - Keep Tauri window close-to-tray behavior so active VPN tunnels remain online when closing the window.
   - Keep `desktop/src-tauri/icons/icon.ico` (multi-res 32/128/256) and PNG icon variants in sync with `tauri.conf.json`.

### Android (`android/`)
1. **Exact JNI contract**: `com.easytier.jni.EasyTierJNI` and `com.easytier.jni.ConfigServerEventCallback` MUST stay in package `com.easytier.jni` and match all 12 Rust exports in `EasyTier/easytier-contrib/easytier-android-jni/src/lib.rs` 1:1 (`setTunFd`, `parseConfig`, `runNetworkInstance`, `retainNetworkInstance`, `deleteNetworkInstance`, `collectNetworkInfos`, `listInstances`, `callJsonRpc`, `getLastError`, `startConfigServerClient`, `stopConfigServerClient`, `isConfigServerClientConnected`) and callback `onEvent(Ljava/lang/String;)V`.
2. **Android `VpnService` requirements**:
   - Keep `setBlocking(false)` on `VpnService.Builder()` (required by EasyTier's async TUN reader).
   - Keep `addDisallowedApplication(packageName)` to prevent routing loops.
   - Keep `FOREGROUND_SERVICE_TYPE_SPECIAL_USE` + `PROPERTY_SPECIAL_USE_FGS_SUBTYPE` in `AndroidManifest.xml` for Android 14+.
3. **No persisted secrets**: `NodeIdentityStore.saveNetworks()` must NOT persist `easyTierToml` or `network_secret` in `SharedPreferences`.
4. **No hardcoded personal IPs or credentials**: Default URL comes from Gradle property `EASYZT_DEFAULT_CONTROLLER_URL` via `BuildConfig.DEFAULT_CONTROLLER_URL` (default `http://127.0.0.1:8080`).

### Repository Hygiene
- Never commit binaries (`server/bin/`, `desktop/target/`, `*.apk`, `*.so`), SQLite DBs (`*.db*`), `.env` files, `authtoken.secret`, `identity.json`, `config.json`, or real server IPs/passwords.

---

## 3. Build, Test & Verification Commands

### Server (Go)
```bash
cd server
go test -v ./...
CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o bin/easyzt-server ./cmd/easyzt-server
```

### Desktop, CLI & Core Client (Rust)
```bash
cd desktop
cargo test --workspace
cargo build --workspace

# Windows cross-compilation check (requires mingw-w64)
CC_x86_64_pc_windows_gnu=x86_64-w64-mingw32-gcc \
  cargo build --target x86_64-pc-windows-gnu -p easyzt-cli
```

### Android
```bash
# 1. Cross-compile libeasytier_android_jni.so (requires ANDROID_NDK_ROOT)
./scripts/build-android-jni.sh

# 2. Verify JNI Java facade & XML resources without Android SDK
mkdir -p /tmp/jni-check && javac -d /tmp/jni-check \
  android/app/src/main/java/com/easytier/jni/ConfigServerEventCallback.java \
  android/app/src/main/java/com/easytier/jni/EasyTierJNI.java && rm -rf /tmp/jni-check

# 3. Build APK (requires JDK 17 + Android SDK 35)
cd android
./gradlew assembleDebug
# Optional custom default controller URL:
# ./gradlew assembleDebug -PEASYZT_DEFAULT_CONTROLLER_URL=https://zt.example.com
```

### Scripts & Workflows
```bash
bash -n scripts/install-linux.sh scripts/uninstall-linux.sh scripts/build-android-jni.sh
python3 -c 'import yaml; [yaml.safe_load(open(p)) for p in (".github/workflows/ci.yml", ".github/workflows/release.yml")]'
```

---

## 4. Release Checklist

Before tagging a new release (`vX.Y.Z`):
1. Bump version consistently in:
   - `server/internal/model/types.go` (`ServerVersion`)
   - `desktop/Cargo.toml` (`[workspace.package] version`)
   - `desktop/src-tauri/tauri.conf.json` (`version`)
   - `android/app/build.gradle.kts` (`versionCode`, `versionName`)
   - `CHANGELOG.md`
2. Run Go tests, Rust workspace tests, Windows cross-compile check, and shell/YAML checks.
3. Verify `git diff` contains no secrets, personal IPs, or build artifacts.
4. Commit, tag `git tag -a vX.Y.Z -m "EasyZT vX.Y.Z"`, and push both `main` and the tag to trigger `.github/workflows/release.yml`.
