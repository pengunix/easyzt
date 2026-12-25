# ZeroTier 与 EasyTier 深度对比及 EasyZT 架构设计

本文档基于对公开资料及本地仓库（`ZeroTierOne`、`ZerotierFix`、`EasyTier`）源码的调研，系统性对比 **ZeroTier** 与 **EasyTier**，并说明 **EasyZT** 如何结合两者优势，实现“完全自托管、仅凭控制器地址 + 16 位网络 ID 即可组网”的体验。

---

## 1. 核心维度对比

| 维度 | ZeroTier | EasyTier | EasyZT（本项目） |
| :--- | :--- | :--- | :--- |
| **核心语言与运行时** | C++ 自定义协议栈 | Rust + Tokio 异步运行时 | 控制面 Go + SQLite，客户端 Rust + Tauri v2 / Android Kotlin + EasyTier JNI |
| **网络层次** | **Layer 2** 虚拟以太网交换机（支持广播、ARP、非 IP 协议） | **Layer 3** 路由 Mesh / SD-WAN（支持子网代理与 Exit Node） | 沿用 EasyTier L3 Mesh 数据面，由控制面下发托管路由与子网代理 |
| **控制平面与拓扑** | 半中心化：Planet（根服务器）+ Moon（自定义根）+ Controller（`my.zerotier.com` 或自建 `ztncui`） | 完全去中心化 P2P，无强制中心控制器；也提供可选 `easytier-web` 配置服务端与 `central_network` 模块 | 完全自托管 ZeroTier 风格 Controller，无外部 SaaS 依赖 |
| **NAT 穿透能力** | 主要基于 UDP 打洞 + Planet/Moon 中转；在对称型 NAT（Symmetric-Symmetric）环境下成功率较低，易退化到公共根中转 | 多协议打洞：**UDP / TCP / QUIC / WebSocket (WSS)**，支持 KCP/QUIC 代理与多跳 Mesh 中继，在严苛 NAT 与移动端网络下更稳定 | 完整继承 EasyTier 多协议穿透，并通过 Relay（对标 Moon）管理自建中继 |
| **接入体验（Onboarding）** | 极简：客户端仅需 `16 位十六进制 Network ID` → 网页后台勾选 Authorize → 自动分配 IP | 偏工程化：每台设备需配置 `network_name`、`network_secret`、`peers`、IP/DHCP 或长 TOML/CLI 参数 | **对齐 ZeroTier 体验**：客户端只需 Controller URL + **16 位 Network ID**，无需分发密钥或手工编辑 TOML |
| **设备身份与鉴权** | 10 位十六进制 Node ID（公私钥绑定）+ 后台 Authorize 勾选 | 共享 `network_secret`（或新版本 Secure Mode 凭证机制） | 10 位 Node ID + 64 位随机 `device_secret`（首次注册绑定 SHA-256 哈希，防伪造）+ 后台 Authorize/Revoke |
| **IP 管理（IPAM）** | Controller 自动分配并支持手工修改 Managed IP | 内置 DHCP 或手工静态 IP | Controller 统一 IPAM 分配、冲突校验、手工指定 IP 与版本化配置推送 |
| **安全与加密** | Salsa20/Poly1305 自定义加密，Flow Rules 细粒度 L2 ACL | 开源协议栈，支持 ChaCha20/AES-GCM、WireGuard 入口、Secure Mode | 私有网络未授权前**不向客户端下发 `network_secret` 与 TOML**；支持一键密钥轮换（Rotate Secret） |
| **开源许可与成本** | ZeroTierOne 主体为 BSL 1.1（有商业/设备数量限制），Central 为闭源 SaaS | 完全开源（Apache-2.0），无节点数收费限制 | 全部自托管、无节点限制 |
| **完全自托管痛点** | 修改 Planet 根服务器需要重新生成二进制 `planet` 文件并替换所有客户端；Android 官方客户端不支持自定义 Planet，必须借助 `ZerotierFix` 等第三方补丁版 | 缺乏类似 ZeroTier 的“16 位 Network ID + 网页一键授权”极简工作流 | 支持一键导出/导入 `easyzt-profile.json`（无需重编译二进制即可切换自托管控制器与默认 Relay） |

---

## 2. 各自的核心机制剖析

### 2.1 ZeroTier 的优势与局限
- **优势**：
  - **极简的组网心智模型**：客户端只需 `zerotier-cli join <16-hex-network-id>`，管理员在 Web 控制台勾选 **Auth** 即可完成设备入网和 IP 分配。
  - **成熟的控制面分离**：Network ID 前 10 位即 Controller 的 Node ID，天然支持多控制器归属。
  - **Layer 2 透明性**：对依赖局域网广播的旧应用、游戏联机非常友好。
- **局限**：
  - **穿透与中转**：UDP-only 策略在双对称 NAT、移动 4G/5G CGNAT 或禁 UDP 的企业网环境下容易掉速。
  - **自托管 Planet 门槛高**：官方客户端硬编码 Planet 公钥与 IP，更换自建根服务器需重新编译 `planet` 文件并分发（参考本地 `ZerotierFix` 项目正是为此打补丁）。

### 2.2 EasyTier 的优势与局限
- **优势**：
  - **穿透与多跳中继强大**：Rust 实现的高性能异步数据面，支持 `tcp://`、`udp://`、`ws://`、`wss://`、`quic://` 多种监听/连接协议与 KCP/QUIC 代理，不依赖单一 UDP 通道。
  - **配置模型清晰**：`easytier-core` 使用结构化的 TOML 配置文件（`instance_name`、`instance_id`、`ipv4`、`[network_identity]`、`[[peer]]`、`[[proxy_network]]`、`[flags]`），支持多实例并行运行，且原生提供 `easytier-android-jni` 动态库（`setTunFd`、`parseConfig`、`runNetworkInstance`、`collectNetworkInfos` 等）。
  - **无锁定**：完全开源，任意具备公网 IP 的 VPS 运行 `easytier-core --listeners ... --relay-all-peer-rpc` 即可作为私有中继节点（相当于 ZeroTier 的 Moon/Planet）。
- **局限**：
  - **原生面向配置而非“Network ID 授权”**：虽然 `EasyTier/easytier-web` 已引入 `central_network` 概念，但其原生体系依赖 `easytier-web` 的 UDP/TCP `22020` 专用配置通道与账号体系，部署与移动端集成仍较重。
  - **桌面与手机端缺乏统一的“零密钥”接入流程**：普通用户往往需要同时记住网络名、密码、公共/私有节点地址和 IP 网段。

---

## 3. EasyZT 的设计目标与解决方案

**EasyZT** 采用 **“ZeroTier 风格控制平面 + EasyTier 数据平面”** 的解耦设计：

1. **保留 10 位 Node ID 与 16 位 Network ID 模型**：
   - 控制器启动时持久化生成唯一的 10 位十六进制 `controller_id`。
   - 每个新建网络自动生成 16 位十六进制 `network_id` = `<10位 controller_id><6位随机后缀>`。
2. **彻底隐藏 `network_name` / `network_secret` / TOML 细节**：
   - 后端自动为每个网络生成独立的 `et_network_name` 与 256-bit `et_network_secret`。
   - **未授权（`pending_auth`）或已吊销（`revoked`）设备在 `/api/v1/client/sync` 响应中绝对拿不到 `easytier_toml` 或任何网络密钥**。
   - 管理员在 Web 控制台勾选授权后，后端自动通过 IPAM 分配 IPv4，编译出确定的 **EasyTier v2.x TOML 配置**，并递增 `revision`。
   - 一键 **Rotate Secret** 会重新生成 `et_network_secret` 并递增 `revision`，所有在线已授权客户端会在下次同步时自动热重启到新密钥。
3. **无痛自托管切换（替代 ZeroTier Planet 文件）**：
   - 通过标准化的 `GET /api/v1/controller/profile` 导出 `easyzt-profile.json`（包含控制器地址、ID、默认自建 Relay 列表）。
   - Desktop 与 Android 客户端直接填写 URL 或导入该 JSON 即可切换到完全私有的基础设施，无需重新编译 APK 或替换二进制。
4. **复用官方 EasyTier 运行时与 JNI**：
   - **Desktop / CLI**：管理多个 `easytier-core -c ezt-<network_id>.toml` 进程，自动写入（权限 `0600`）、版本变更重启、吊销时立即终止进程并删除配置文件。
   - **Android App**：直接复用 `EasyTier/easytier-contrib/easytier-android-jni` 导出的 12 个精确 JNI 接口，配合 `VpnService`（Android 14+ `FOREGROUND_SERVICE_TYPE_SPECIAL_USE`）实现无 Root 组网与实时 Peer 状态展示。
