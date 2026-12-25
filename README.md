<p align="center">
  <img src="assets/logo.png" width="112" alt="EasyZT Logo" />
</p>

# EasyZT

**EasyZT** 是一个完全自托管、模仿 **ZeroTier** 极简组网体验的 **EasyTier** 控制平面与多端客户端项目。

只需在服务器端部署 `easyzt-server` + 自建 `easytier-core` Relay，用户在桌面端或安卓端填写 **Controller URL + 16 位十六进制 Network ID**，由管理员在 Web 控制台勾选授权，即可完成 IP 自动分配、中继发现、子网代理配置与加密 P2P 组网。

---

## 架构总览

```text
+----------------------------------------------------------------------+
|                      Self-Hosted Control Plane                       |
|                                                                      |
|   +-------------------+      +----------------+      +------------+  |
|   |  Web Admin UI     | ---> |  easyzt-server | ---> |  SQLite3   |  |
|   |  (Embedded SPA)   |      |  (Go REST API) |      |  (WAL DB)  |  |
|   +-------------------+      +-------+--------+      +------------+  |
|                                      |                               |
|                POST /api/v1/client/sync (16-hex Network ID)          |
|                -> Authorized? Compile EasyTier v2.x TOML             |
+------------------+-----------------------------------+---------------+
                   |                                   |
                   v                                   v
+----------------------------------+   +-------------------------------+
|       Desktop / Headless CLI     |   |          Android App          |
|  easyzt-desktop (Tauri v2 GUI)   |   |  Kotlin + Jetpack Compose M3  |
|  easyzt-cli (ZeroTier-like CLI)  |   |  EasyZtVpnService (TUN FD)    |
|  EasyTierSupervisor              |   |  com.easytier.jni.EasyTierJNI |
+----------------+-----------------+   +---------------+---------------+
                 |                                     |
                 +------> EasyTier P2P Data Plane <----+
                          (UDP / TCP / QUIC / WS / KCP)
                                   |
                        +----------+----------+
                        |   easytier-relay    |
                        |  (Self-hosted Moon) |
                        +---------------------+
```

---

## 目录结构

```text
easyzt/
├── AGENTS.md                     # 开发者与 AI Agent 架构/规范指南
├── CHANGELOG.md                  # 版本更新日志
├── docs/
│   ├── deployment.md             # 服务端 Docker / Systemd 部署、端口与 HTTPS 指南
│   ├── client-guide.md           # Linux / Windows / Android 客户端与排障指南
│   ├── api.md                    # Controller REST API 与 Daemon IPC 参考
│   └── zerotier-vs-easytier.md   # ZeroTier 与 EasyTier 对比及架构说明
├── docker/
│   ├── Dockerfile.server         # easyzt-server 多阶段构建镜像
│   └── docker-compose.yml        # 一键启动控制器 + 自建 EasyTier Relay
├── packaging/
│   ├── systemd/easyzt.service    # Linux ZeroTier 风格 systemd 守护进程单元
│   └── windows/README-windows.md # Windows 桌面端使用说明
├── scripts/
│   ├── install-linux.sh          # Linux 一键安装 systemd 守护进程与 CLI
│   ├── uninstall-linux.sh        # Linux 卸载脚本
│   └── build-android-jni.sh      # 编译 EasyTier Android JNI (.so) 并拷贝到 App
├── server/                       # Part 1: Go 后端 + 零依赖 SQLite3 + 内嵌 Web 控制台
│   ├── cmd/easyzt-server/
│   ├── internal/{sqlite,model,store,compiler,api}/
│   └── web/{index.html,styles.css,app.js}
├── desktop/                      # Part 2: Rust 工作区（核心库 + IPC + CLI + Tauri v2）
│   ├── crates/easyzt-core-client/
│   ├── crates/easyzt-cli/
│   ├── src-tauri/
│   └── ui/
└── android/                      # Part 3: Android Kotlin + Compose + VpnService + JNI
    └── app/src/main/
```

## 文档导航

| 文档 | 内容说明 |
| :--- | :--- |
| [部署指南](docs/deployment.md) | Docker / Systemd 部署服务端与 Relay、防火墙端口、Nginx/Caddy HTTPS 反代、备份与升级 |
| [客户端使用指南](docs/client-guide.md) | Linux 守护进程 + CLI、Windows/Linux 桌面端、Android App、子网代理、密钥轮换与 FAQ |
| [API 参考](docs/api.md) | Controller REST API 与本地 Daemon IPC（`127.0.0.1:9994`）接口规范 |
| [ZeroTier vs EasyTier 对比](docs/zerotier-vs-easytier.md) | 架构、NAT 穿透、自托管痛点对比与 EasyZT 设计原理 |
| [Windows 使用说明](packaging/windows/README-windows.md) | Windows 便携版/安装版、管理员权限与 `wintun.dll` 配置 |
| [AGENTS.md](AGENTS.md) | 架构不变量、安全约束、多端构建测试命令与发版检查清单 |
| [CHANGELOG.md](CHANGELOG.md) | 版本变更记录 |

---

## 快速开始

### 1. 启动 Web 控制端与 Relay（Docker Compose）

```bash
cd easyzt/docker
docker compose up -d --build
```

- Web 控制台：`http://localhost:8080`
- 默认管理员账号：`admin` / `admin123`（可通过环境变量 `EASYZT_ADMIN_PASS` 修改，建议首次登录后立即修改）
- 自建 Relay 监听：`tcp://0.0.0.0:11010`、`udp://0.0.0.0:11010`、`ws://0.0.0.0:11011`

### 2. 本地直接构建并运行后端

```bash
cd easyzt/server
go test -v ./...
go build -o bin/easyzt-server ./cmd/easyzt-server
./bin/easyzt-server -listen :8080 -db ./data/easyzt.db -public-url http://127.0.0.1:8080
```

> **依赖说明**：`easyzt-server` 不依赖任何第三方 Go 模块，仅使用 Go 标准库与系统 `libsqlite3`（Debian/Ubuntu: `libsqlite3-dev`，Arch: `sqlite`）。

### 3. Linux 一键安装（ZeroTier 风格 systemd 守护进程）

**方式 A：原生包安装（推荐，自动注册并启动 `easyzt.service`）**

```bash
# Debian / Ubuntu
sudo apt install ./easyzt_1.0.0_amd64.deb

# Fedora / RHEL / openSUSE
sudo dnf install ./easyzt-1.0.0-1.x86_64.rpm

# 便携免安装（GUI 直接运行，CLI 追加 cli 子命令）
chmod +x EasyZT-1.0.0-x86_64.AppImage
./EasyZT-1.0.0-x86_64.AppImage
```

**方式 B：通用压缩包 / 源码安装**

```bash
cd easyzt
sudo ./scripts/install-linux.sh
```

安装后将当前用户加入 `easyzt` 组即可免 `sudo` 操作：

```bash
sudo usermod -aG easyzt $USER && newgrp easyzt
easyzt-cli info
easyzt-cli set-controller http://<your-controller>:8080
easyzt-cli join <16-hex-network-id>
easyzt-cli listnetworks
easyzt-cli logs <16-hex-network-id>
```

卸载：

```bash
sudo ./scripts/uninstall-linux.sh          # 保留 /var/lib/easyzt
sudo ./scripts/uninstall-linux.sh --purge  # 彻底清除
```

### 4. Windows 桌面端与 CLI

详见 [packaging/windows/README-windows.md](packaging/windows/README-windows.md)：
- 支持关闭窗口最小化到系统托盘、无黑框后台拉起 `easytier-core.exe`、自动检测 `wintun.dll` 与管理员权限（提供一键 UAC 重启按钮）。
- 推送 `v*` 标签到 GitHub 会通过 [release.yml](.github/workflows/release.yml) 自动构建并发布 `easyzt-windows-x86_64-portable.zip` 与 NSIS 安装包。

### 5. 本地源码构建桌面端与 CLI

```bash
cd easyzt/desktop
cargo test --workspace
cargo build --workspace
```

### 6. 构建 Android App

先在安装了 Android NDK 的环境中编译官方 EasyTier JNI `.so`：

```bash
export ANDROID_NDK_ROOT=/path/to/android-ndk
./easyzt/scripts/build-android-jni.sh
```

构建时可通过 Gradle 属性预设默认控制器地址：

```bash
cd easyzt/android
./gradlew assembleDebug -PEASYZT_DEFAULT_CONTROLLER_URL=http://<your-controller>:8080
```

---

## 核心 API 摘要

| 方法 | 路径 | 鉴权 | 说明 |
| :--- | :--- | :--- | :--- |
| `GET` | `/api/v1/health` | 公开 | 健康检查 |
| `GET` | `/api/v1/controller/info` | 公开 | 控制器 ID、版本与公共地址 |
| `GET` | `/api/v1/controller/profile` | 公开 | 导出 `easyzt-profile.json` 供客户端导入 |
| `POST` | `/api/v1/auth/login` | 公开 | 管理员登录 |
| `POST` | `/api/v1/client/sync` | 设备密钥 | 客户端心跳、入网申请、获取已授权 TOML |
| `POST` | `/api/v1/client/leave` | 设备密钥 | 客户端主动退网 |
| `GET/POST` | `/api/v1/networks` | 管理员 | 列出 / 创建网络（自动生成 16 位 Network ID） |
| `GET/PATCH/DELETE` | `/api/v1/networks/{id}` | 管理员 | 查询 / 更新 / 删除网络 |
| `POST` | `/api/v1/networks/{id}/rotate-secret` | 管理员 | 轮换 EasyTier 网络密钥并递增 Revision |
| `GET` | `/api/v1/networks/{id}/members` | 管理员 | 成员列表 |
| `PATCH/DELETE` | `/api/v1/networks/{id}/members/{nodeId}` | 管理员 | 授权/吊销/改 IP/子网代理/删除成员 |
| `GET` | `/api/v1/networks/{id}/members/{nodeId}/config.toml` | 管理员 | 预览编译后的 EasyTier TOML |
| `GET/POST/PATCH/DELETE` | `/api/v1/relays` | 管理员 | 自建 Relay（Moon）管理 |
| `GET` | `/api/v1/nodes` | 管理员 | 所有已注册设备总览 |

---

## 安全模型

- **设备身份绑定**：每个客户端在本地生成 10 位 `node_id` 与 64 位随机 `device_secret`。首次联系控制器时仅保存 `sha256(device_secret)`；后续请求若密钥不匹配立即返回 `401`，防止伪造 `node_id` 窃取配置。
- **零密钥泄露**：私有网络在管理员勾选授权前（`pending_auth`）以及吊销后（`revoked`），控制器绝不会返回 `easytier_toml` 或 `et_network_secret`。
- **本地自动清理**：客户端检测到设备被吊销、移出或手动 `leave` 时，立即终止对应的 `easytier-core` 进程并删除本地 `ezt-<network_id>.toml` 文件（写入时使用 `0600` 权限）。
- **密钥轮换**：支持在控制台一键轮换网络的 `et_network_secret`，旧配置随即失效。
