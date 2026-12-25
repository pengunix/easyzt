# 多端客户端使用与排障指南

本文档覆盖 **Linux（systemd 守护进程 + CLI）**、**Windows / Linux 桌面端 GUI** 以及 **Android App** 的安装、日常操作、高级组网功能与常见问题排查。

---

## 1. Linux：ZeroTier 风格 Systemd 守护进程 + CLI

### 1.1 一键安装与卸载

**原生安装包（推荐，自动安装 GUI + CLI + `easyzt.service` 并开机自启）：**

```bash
# Debian / Ubuntu (.deb)
sudo apt install ./easyzt_1.0.0_amd64.deb

# Fedora / RHEL / openSUSE (.rpm)
sudo dnf install ./easyzt-1.0.0-1.x86_64.rpm

# 便携 AppImage（免安装，默认启动桌面端，传 cli 调用命令行）
chmod +x EasyZT-1.0.0-x86_64.AppImage
./EasyZT-1.0.0-x86_64.AppImage
./EasyZT-1.0.0-x86_64.AppImage cli --version
```

**通用 tarball / 源码安装：**

```bash
sudo ./scripts/install-linux.sh
```

让当前用户加入 `easyzt` 组，之后无需 `sudo` 即可控制守护进程：

```bash
sudo usermod -aG easyzt $USER && newgrp easyzt
```

安装脚本会自动完成：
1. 创建系统用户组 `easyzt` 并将当前 `SUDO_USER` 加入该组。
2. 安装 `easyzt-cli`（以及同目录存在的 `easyzt-desktop` / `easytier-core`）到 `/usr/local/bin/`。
3. 创建状态目录 `/var/lib/easyzt`（权限 `0750`）。
4. 安装并启动 `easyzt.service`（自动获得 `CAP_NET_ADMIN` / `CAP_NET_RAW` / `CAP_NET_BIND_SERVICE` 权限以创建 `tun` 网卡）。
5. 启动本地认证 IPC（`127.0.0.1:9994`，密钥文件 `/var/lib/easyzt/authtoken.secret`，权限 `0640`）。

卸载：

```bash
sudo ./scripts/uninstall-linux.sh          # 卸载程序与服务，保留节点身份与配置
sudo ./scripts/uninstall-linux.sh --purge  # 同时删除 /var/lib/easyzt
```

### 1.2 `easyzt-cli` 常用命令

当检测到运行中的 `easyzt.service` 时，所有命令都会自动通过本地 IPC 操作守护进程（`info` 会显示 `(via daemon)`）；若未安装守护进程，则自动回退到本地模式。

```bash
# 查看本机 10 位 Node ID、控制器连接状态与 easytier-core 路径
easyzt-cli info

# 指向自托管控制器（或直接导入 Profile）
easyzt-cli set-controller https://zt.example.com
easyzt-cli import-profile https://zt.example.com/api/v1/controller/profile
easyzt-cli import-profile ./easyzt-profile.json

# 加入 / 退出 16 位十六进制 Network ID
easyzt-cli join <16-hex-network-id>
easyzt-cli leave <16-hex-network-id>

# 查看所有已加入网络、授权状态、分配 IP 与引擎状态
easyzt-cli listnetworks

# 查看某个网络对应 easytier-core 的实时日志
easyzt-cli logs <16-hex-network-id>

# 立即触发一次同步（加 --dry-run 仅校验并生成 TOML，不启动网卡）
easyzt-cli sync
easyzt-cli sync --dry-run
```

> 全局参数：`--data-dir <PATH>`（或环境变量 `EASYZT_DATA_DIR`）可指定状态目录；`--ipc-port <PORT>`（或 `EASYZT_IPC_PORT`）可修改本地 IPC 端口（默认 `9994`）。

---

## 2. 桌面端 GUI（Linux / Windows）

### 2.1 Windows 10 / 11

详细说明亦可参考 [README-windows.md](../packaging/windows/README-windows.md)：
1. 使用 Release 发布的 `easyzt-windows-x86_64-setup.exe` 安装，或解压 `easyzt-windows-x86_64-portable.zip`。
2. 确保 `easytier-core.exe` 与 `wintun.dll` 位于程序同目录（或 `resources\`、`C:\Program Files\EasyZT\`、`PATH` 中）。
3. **以管理员身份运行** `easyzt-desktop.exe`（若未提权，界面顶部会显示黄色提醒和 **「以管理员身份重启」** 按钮）。
4. 点击 **「控制器设置」** 填入 Controller URL 或导入 `easyzt-profile.json`。
5. 输入 **16 位 Network ID** 点击 **「加入网络 Join」**，在 Web 控制台勾选 **Auth** 即可自动创建 Wintun 虚拟网卡。
6. 关闭窗口会自动最小化到**系统托盘**保持隧道在线；如需完全退出，请右键托盘图标选择 **Quit**。

### 2.2 Linux 桌面端

如果不想安装 `easyzt.service` 而希望直接用 GUI 拉起 `tun` 网卡，请先给 `easytier-core` 赋予创建网卡的能力（免 sudo）：

```bash
sudo setcap cap_net_admin,cap_net_raw+eip /opt/easytier/easytier-core
# 若安装在 /usr/local/bin/easytier-core 则替换对应路径
easyzt-desktop
```

---

## 3. Android App

1. 安装 `easyzt-android-arm64-v8a.apk`（需 Android 8.0+ / arm64-v8a）。
2. 首次打开进入底部 **「控制器」** 标签：
   - 填写自托管 Controller URL 并点击 **「测试连接」**；
   - 或直接输入 Profile URL / 选择本地 `easyzt-profile.json` 导入（替代 ZeroTier 的 `planet` 文件）。
3. 切回 **「网络」** 标签，点击右下角 **「加入网络」**，输入 16 位 Network ID。
4. 打开顶部的 **VPN 总开关**并授予系统 VPN 权限（也可下拉通知栏使用 **EasyZT VPN 快捷磁贴**）。
5. 在 Web 控制台勾选该手机 Node ID 的 **Auth** 复选框，手机会自动拿到虚拟 IP 并建立加密隧道。
6. 在 **「节点」** 标签可实时查看对等节点是 **DIRECT（P2P 直连）** 还是 **RELAY（中继转发）** 及延迟。

> 自行打包带默认控制器地址的 APK：
> ```bash
> cd android
> ./gradlew assembleDebug -PEASYZT_DEFAULT_CONTROLLER_URL=https://zt.example.com
> ```

---

## 4. 进阶组网功能

### 4.1 子网代理（访问对端内网 LAN）
在 Web 控制台进入网络详情 → 成员列表 → 在目标网关设备的 **「子网代理 (Proxy CIDRs)」** 填入如 `192.168.1.0/24`（多个用逗号分隔），点击 **保存**。所有成员下次同步时会自动获取新配置并路由该网段。

### 4.2 Exit Node（出口节点）
在目标成员行勾选 **Exit** 并保存，控制器会在下发给该节点的 EasyTier TOML 中开启 `enable_exit_node = true`。

### 4.3 密钥轮换（Rotate Secret）
怀疑网络密钥泄露或需要定期轮换时，在网络详情页点击 **「轮换密钥 (Rotate Secret)」**。控制器会生成全新 256-bit `et_network_secret` 并递增 `revision`，所有已授权设备会在下次同步时自动热重启到新密钥。

### 4.4 严苛网络穿透
在网络设置的 **EasyTier Flags** 中可按需开启：
- **KCP 代理** / **QUIC 代理**：改善高丢包移动网络下的 TCP 吞吐。
- **延迟优先**：优先选择最低延迟的多跳路径。
- **禁用 P2P（强制中继）**：仅在排查打洞异常或需要固定出口 IP 时启用。

---

## 5. 常见问题排查（FAQ）

| 现象 | 可能原因与解决方法 |
| :--- | :--- |
| 登录 Web 控制台报 `unauthorized` | 检查 `/opt/easyzt/easyzt.env` 中的 `EASYZT_ADMIN_PASS`（生产部署可能使用随机密码而非 `admin123`），注意不要复制多余空格。 |
| CLI 执行 `join` 后 Web 控制台看不到成员 | 执行 `easyzt-cli listnetworks` 查看 `Controller:` 地址是否仍为 `http://127.0.0.1:8080`；请先执行 `easyzt-cli set-controller http://<server>:8080`。 |
| 成员一直停留在 `PENDING_AUTH` | 私有网络（`Private`）需要管理员在 Web 控制台勾选该设备的 **Auth** 复选框。 |
| Linux 看不到 `tun0` 虚拟网卡 | 1. 确认 `easyzt-cli info` 能找到 `easytier-core`；<br>2. 确认运行的是 `easyzt.service` / `sudo easyzt-cli daemon` 或已给 `easytier-core` 设置 `setcap`；<br>3. 检查 `config.json` 中 `"dry_run"` 是否为 `false`；<br>4. 执行 `easyzt-cli logs <network_id>` 查看详细错误。 |
| Windows 无法创建网卡 | 确认以**管理员身份**运行，且 `wintun.dll` 位于 `easytier-core.exe` 同目录。 |
| 手机与电脑都上线了但无法互 ping | 1. 检查云服务器安全组是否已放行 `11010/TCP` 与 `11010/UDP`；<br>2. 检查电脑本机防火墙是否放行了虚拟网段（如 `10.144.144.0/24`）的 ICMP 入站；<br>3. 若本机同时运行 Clash/Mihomo 等 TUN 代理，请在代理规则中将 `10.144.0.0/16` 与中继服务器 IP 设为 `DIRECT` / 绕过。 |
| Android 切后台断线 | 在系统设置中将 **EasyZT** 的电池优化设为 **无限制 / 允许后台运行**，并锁定后台任务。 |
