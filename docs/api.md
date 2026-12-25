# EasyZT API 参考文档

EasyZT 包含两套 HTTP/JSON API：
1. **Controller REST API**（默认 `:8080`，供 Web 控制台与所有客户端同步使用）
2. **Local Daemon IPC API**（默认 `127.0.0.1:9994`，仅限本机 `easyzt-cli` 控制运行中的 `easyzt.service`）

---

## 一、Controller REST API（`/api/v1/*`）

错误响应统一格式：

```json
{ "error": "error message" }
```

### 1. 公开接口（无需鉴权）

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `GET` | `/api/v1/health` | 健康检查，返回 `{"status":"ok","version":"1.0.0","time":"..."}` |
| `GET` | `/api/v1/controller/info` | 返回控制器 `controller_id`、`name`、`public_url`、`relay_count` |
| `GET` | `/api/v1/controller/profile` | 导出 `easyzt-profile.json`（含 `default_relays`），供客户端替代 Planet 文件导入 |
| `POST` | `/api/v1/auth/login` | 管理员登录，请求 `{"username":"admin","password":"..."}`，返回 `token` 并设置 `HttpOnly` Cookie |

### 2. 客户端设备接口（设备密钥鉴权）

所有客户端通过唯一的 10 位 `node_id` 与 64 位随机 `device_secret` 通信。控制器在首次收到某 `node_id` 时保存 `sha256(device_secret)`；后续请求若密钥不匹配则返回 **`401 Unauthorized`**。

#### `POST /api/v1/client/sync`

请求示例：

```json
{
  "node_id": "538351be9e",
  "device_secret": "<64-hex-random-secret>",
  "hostname": "my-laptop",
  "os": "linux",
  "arch": "x86_64",
  "app_version": "1.0.0",
  "desired_networks": [
    {
      "network_id": "982b4919b101fac8",
      "revision": 1,
      "runtime": { "status": "running", "peer_count": 2 }
    }
  ]
}
```

响应示例（已授权状态）：

```json
{
  "controller_id": "982b4919b1",
  "server_time": "2026-12-25T06:50:18Z",
  "sync_interval": 10,
  "networks": [
    {
      "network_id": "982b4919b101fac8",
      "name": "Office Mesh",
      "status": "authorized",
      "revision": 2,
      "cidr": "10.144.144.0/24",
      "assigned_ip": "10.144.144.1",
      "routes": [],
      "relays": ["tcp://example.com:11010", "udp://example.com:11010"],
      "easytier_toml": "instance_name = \"ezt-982b4919b101fac8\"\n..."
    }
  ]
}
```

成员状态机：

| `status` | 含义 | 是否包含 `easytier_toml` / 密钥 |
| :--- | :--- | :--- |
| `authorized` | 已授权，已分配 IPv4，客户端应启动/热重载 `easytier-core` | **是** |
| `pending_auth` | 私有网络待管理员勾选授权 | **否（严格省略）** |
| `revoked` | 已被管理员吊销，客户端必须立即停掉进程并删除本地 TOML | **否（严格省略）** |
| `not_found` | 网络 ID 在该控制器上不存在或格式无效 | **否（严格省略）** |

#### `POST /api/v1/client/leave`

请求体：`{"node_id":"...","device_secret":"...","network_id":"..."}`。验证设备密钥后删除对应成员记录。

### 3. 管理员接口（Bearer Token 或 Session Cookie 鉴权）

请求头：`Authorization: Bearer <token>`

| 方法 | 路径 | 说明 |
| :--- | :--- | :--- |
| `POST` | `/api/v1/auth/logout` | 退出登录并销毁 Session |
| `GET` | `/api/v1/auth/me` | 获取当前登录用户信息 |
| `POST` | `/api/v1/auth/change-password` | 修改密码（`current_password`, `new_password`） |
| `GET` | `/api/v1/stats` | 概览统计（网络数、设备数、在线数、待授权数、Relay 数） |
| `GET` | `/api/v1/networks` | 列出所有网络 |
| `POST` | `/api/v1/networks` | 创建网络（`name`, `cidr`, `private`, `description`, `flags`, `relay_ids`, `custom_peers`, `managed_routes`） |
| `GET` | `/api/v1/networks/{id}` | 获取网络详情 |
| `PATCH` | `/api/v1/networks/{id}` | 更新网络配置并自动递增 `revision` |
| `DELETE` | `/api/v1/networks/{id}` | 删除网络及所有成员 |
| `POST` | `/api/v1/networks/{id}/rotate-secret` | 轮换 EasyTier `et_network_secret` 并递增 `revision` |
| `GET` | `/api/v1/networks/{id}/members` | 获取网络成员列表 |
| `PATCH` | `/api/v1/networks/{id}/members/{nodeId}` | 授权/取消授权/吊销、改名称、改 IP、配置 `proxy_cidrs` 与 `enable_exit_node` |
| `DELETE` | `/api/v1/networks/{id}/members/{nodeId}` | 移除成员 |
| `GET` | `/api/v1/networks/{id}/members/{nodeId}/config.toml` | 预览该成员编译后的 EasyTier TOML（未授权返回 `401`） |
| `GET/POST` | `/api/v1/relays` | 列出 / 创建中继节点（URI 支持 `tcp://`, `udp://`, `ws://`, `wss://`, `quic://`, `wg://`） |
| `PATCH/DELETE` | `/api/v1/relays/{id}` | 修改 / 启停 / 删除中继节点 |
| `GET` | `/api/v1/nodes` | 获取所有注册设备总览 |

---

## 二、Local Daemon IPC API（`127.0.0.1:9994`）

仅供本机客户端控制运行中的 `easyzt.service`。

- **鉴权头**：`X-EasyZT-Auth: <authtoken.secret>`（缺少或不匹配返回 `401 Unauthorized`）。
- **令牌位置**：Linux `/var/lib/easyzt/authtoken.secret`（权限 `0640`，所属组 `easyzt`）、Windows `C:\ProgramData\EasyZT\authtoken.secret`。

| 方法 | 路径 | 请求体 | 说明 |
| :--- | :--- | :--- | :--- |
| `GET` | `/status` | — | 返回完整 `ClientSnapshot` |
| `POST` | `/controller` | `{"url":"..."}` | 设置控制器 URL 并立即触发同步 |
| `POST` | `/profile` | `{"json":"..."}` 或 `{"url":"..."}` | 导入 `easyzt-profile.json` |
| `POST` | `/networks/join` | `{"network_id":"..."}` | 加入 16 位 Network ID 并同步 |
| `POST` | `/networks/leave` | `{"network_id":"..."}` | 退出网络、停止进程并删除本地 TOML |
| `POST` | `/networks/toggle` | `{"network_id":"...","enabled":true}` | 启用/暂停单个网络 |
| `POST` | `/sync` | `{}` | 立即触发一次同步与进程对账 |
| `GET` | `/logs/{networkId}` | — | 获取指定网络最近 300 行引擎日志（JSON 字符串数组） |
| `GET` | `/toml/{networkId}` | — | 获取当前写入磁盘的 TOML 文本 |
