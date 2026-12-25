# 服务端部署指南（Controller + Relay）

本指南介绍如何在自己的 Linux 服务器（Ubuntu / Debian / Arch）上部署 **EasyZT 控制端（`easyzt-server`）** 与 **EasyTier 中继节点（`easytier-relay`）**。

---

## 1. 需要开放的端口（防火墙 / 云安全组）

请仅在云服务器安全组（或 `ufw` / `firewalld`）入方向放行以下端口：

| 端口 | 协议 | 优先级 | 用途 |
| :--- | :--- | :--- | :--- |
| **`8080`** | **TCP** | **必需** | Web 管理控制台与客户端同步 API（`/api/v1/*`）。如配置 Nginx/Caddy HTTPS 反代，可仅开放 `80/443 TCP` 并收口 `8080` |
| **`11010`** | **TCP** | **必需** | EasyTier Relay TCP 中继与节点发现 |
| **`11010`** | **UDP** | **强烈推荐** | EasyTier UDP 传输、NAT 打洞辅助及 KCP/QUIC 转发 |
| **`11011`** | **TCP** | 可选 | EasyTier WebSocket 中继（适用于严苛网络或防火墙穿透） |

> **切勿对外放行**：
> - `15889/TCP`：`easytier-core` 本地 RPC 管理端口（仅监听 `127.0.0.1`）
> - `9994/TCP`：客户端 `easyzt` 守护进程本地 IPC 端口（仅监听 `127.0.0.1`）

---

## 2. 方式一：Docker Compose 一键部署（推荐）

```bash
cd easyzt/docker
# 强烈建议提前修改默认管理员密码与服务器公网地址
export EASYZT_ADMIN_PASS="替换为你的强密码"
export EASYZT_PUBLIC_URL="http://your-server-ip:8080"
export EASYZT_DEFAULT_RELAY="tcp://your-server-ip:11010"

docker compose up -d --build
```

查看运行状态与日志：

```bash
docker compose ps
docker compose logs -f easyzt-server
```

---

## 3. 方式二：原生 Systemd 部署（适合低内存 VPS 或已有 EasyTier 的主机）

### 3.1 上传或编译 `easyzt-server`

```bash
# 从源码编译（需要 Go 1.22+、gcc、libsqlite3-dev / sqlite）
cd easyzt/server
CGO_ENABLED=1 go build -trimpath -ldflags="-s -w" -o bin/easyzt-server ./cmd/easyzt-server
sudo install -m 0755 bin/easyzt-server /opt/easyzt/easyzt-server
sudo mkdir -p /opt/easyzt/data
```

### 3.2 创建环境配置文件 `/opt/easyzt/easyzt.env`

```bash
PASS=$(openssl rand -hex 12)
sudo tee /opt/easyzt/easyzt.env >/dev/null <<EOF
EASYZT_LISTEN=:8080
EASYZT_DB=/opt/easyzt/data/easyzt.db
EASYZT_CONTROLLER_NAME=My EasyZT Controller
EASYZT_PUBLIC_URL=http://your-server-ip:8080
EASYZT_DEFAULT_RELAY=tcp://your-server-ip:11010
EASYZT_ADMIN_USER=admin
EASYZT_ADMIN_PASS=${PASS}
EOF
sudo chmod 600 /opt/easyzt/easyzt.env
echo "初始管理员密码: ${PASS}"
```

### 3.3 配置 `easyzt-server.service`

```ini
# /etc/systemd/system/easyzt-server.service
[Unit]
Description=EasyZT Self-Hosted Controller & Web Console
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=/opt/easyzt
EnvironmentFile=/opt/easyzt/easyzt.env
ExecStart=/opt/easyzt/easyzt-server
Restart=always
RestartSec=3
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
```

### 3.4 配置独立 `easyzt-relay.service`

> 若服务器上已运行其他 `easytier-core` 实例，请确保端口（`11010`/`11011`/`15889`）不冲突。

```ini
# /etc/systemd/system/easyzt-relay.service
[Unit]
Description=EasyZT Dedicated EasyTier Relay Node
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/local/bin/easytier-core --listeners tcp://0.0.0.0:11010 udp://0.0.0.0:11010 ws://0.0.0.0:11011 --no-tun --relay-all-peer-rpc --multi-thread --hostname easyzt-relay --rpc-portal 127.0.0.1:15889
Restart=always
RestartSec=3
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
```

启动并设置开机自启：

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now easyzt-server.service easyzt-relay.service
sudo systemctl status easyzt-server easyzt-relay
```

---

## 4. 初始化后台与添加多协议中继

1. 浏览器访问 `http://your-server-ip:8080`，使用 `admin` 和你配置的密码登录。
2. 建议第一时间在 **「控制器配置 Profile」** 页面修改管理员密码。
3. 进入 **「中继 Relays (Moons)」**，确保添加以下中继（`EASYZT_DEFAULT_RELAY` 仅自动创建第一条 TCP）：
   - `tcp://your-server-ip:11010`（设为 **Default** + **启用**）
   - `udp://your-server-ip:11010`（设为 **Default** + **启用**）
   - `ws://your-server-ip:11011`（按需启用，供受限网络环境绑定）
4. 如有多台 VPS，可按同样方式部署多个 `easyzt-relay` 并全部登记到控制台，所有网络即可多点中继容灾。

---

## 5. 配置 HTTPS 反向代理（生产环境强烈推荐）

### Caddy（自动签发 SSL 证书）

```caddyfile
zt.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

### Nginx

```nginx
server {
    listen 443 ssl http2;
    server_name zt.example.com;

    ssl_certificate     /etc/letsencrypt/live/zt.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/zt.example.com/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }
}
```

配置完成后，将 `/opt/easyzt/easyzt.env` 中的：
- `EASYZT_LISTEN=127.0.0.1:8080`
- `EASYZT_PUBLIC_URL=https://zt.example.com`

然后执行 `sudo systemctl restart easyzt-server`，即可关闭公网 `8080/TCP`。

---

## 6. 数据库备份与升级

`easyzt-server` 使用 SQLite3 WAL 模式，在线安全备份命令：

```bash
sqlite3 /opt/easyzt/data/easyzt.db ".backup '/backup/easyzt-$(date +%F).db'"
```

升级步骤：

```bash
sudo systemctl stop easyzt-server
sudo cp /backup/new-easyzt-server /opt/easyzt/easyzt-server
sudo chmod +x /opt/easyzt/easyzt-server
sudo systemctl start easyzt-server
```

---

## 7. 环境变量一览

| 变量 | CLI 参数 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `EASYZT_LISTEN` | `-listen` | `:8080` | HTTP 监听地址 |
| `EASYZT_DB` | `-db` | `./data/easyzt.db` | SQLite3 数据库路径 |
| `EASYZT_CONTROLLER_NAME` | `-name` | `EasyZT Self-Hosted Controller` | 控制器显示名称 |
| `EASYZT_PUBLIC_URL` | `-public-url` | 自动推导 | 导出 Profile 时使用的外部地址 |
| `EASYZT_DEFAULT_RELAY` | `-default-relay` | 空 | 首次启动自动创建的默认 Relay URI |
| `EASYZT_ADMIN_USER` | `-admin-user` | `admin` | 初始管理员用户名（仅数据库无用户时生效） |
| `EASYZT_ADMIN_PASS` | `-admin-pass` | `admin123` | 初始管理员密码（仅数据库无用户时生效） |
