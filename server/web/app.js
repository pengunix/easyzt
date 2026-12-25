(() => {
  const state = {
    token: localStorage.getItem("easyzt_token") || "",
    user: null,
    view: "overview",
    selectedNetworkId: null,
    stats: null,
    networks: [],
    relays: [],
    nodes: [],
    profile: null,
  };

  const $ = (sel) => document.querySelector(sel);
  const $$ = (sel) => Array.from(document.querySelectorAll(sel));

  function esc(str) {
    return String(str ?? "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function toast(msg) {
    const el = $("#toast");
    el.textContent = msg;
    el.classList.remove("hidden");
    clearTimeout(toast._t);
    toast._t = setTimeout(() => el.classList.add("hidden"), 2600);
  }

  async function copyText(text, label = "已复制") {
    try {
      await navigator.clipboard.writeText(text);
      toast(`${label}: ${text.slice(0, 40)}`);
    } catch {
      toast("复制失败，请手动选中复制");
    }
  }

  function fmtTime(iso) {
    if (!iso) return "—";
    const d = new Date(iso);
    if (isNaN(d.getTime()) || d.getUTCFullYear() < 2000) return "—";
    const diff = Math.max(0, Math.floor((Date.now() - d.getTime()) / 1000));
    if (diff < 60) return `${diff}s 前`;
    if (diff < 3600) return `${Math.floor(diff / 60)}m 前`;
    if (diff < 86400) return `${Math.floor(diff / 3600)}h 前`;
    return d.toLocaleString();
  }

  async function api(path, opts = {}) {
    const headers = Object.assign({ "Content-Type": "application/json" }, opts.headers || {});
    if (state.token) headers["Authorization"] = `Bearer ${state.token}`;
    const res = await fetch(path, { ...opts, headers, credentials: "include" });
    if (res.status === 401 && !path.includes("/auth/login")) {
      state.token = "";
      localStorage.removeItem("easyzt_token");
      showLogin();
      throw new Error("登录已过期，请重新登录");
    }
    const ct = res.headers.get("Content-Type") || "";
    const body = ct.includes("application/json") ? await res.json() : await res.text();
    if (!res.ok) {
      throw new Error((body && body.error) || body || `HTTP ${res.status}`);
    }
    return body;
  }

  function showModal(title, html) {
    $("#modal-title").textContent = title;
    $("#modal-body").innerHTML = html;
    $("#modal-root").classList.remove("hidden");
  }

  function closeModal() {
    $("#modal-root").classList.add("hidden");
    $("#modal-body").innerHTML = "";
  }

  function showLogin() {
    $("#login-screen").classList.remove("hidden");
    $("#app-shell").classList.add("hidden");
  }

  function showApp() {
    $("#login-screen").classList.add("hidden");
    $("#app-shell").classList.remove("hidden");
    $("#current-username").textContent = state.user?.username || "admin";
  }

  async function loadAll() {
    const [stats, nets, relays, nodes, profile] = await Promise.all([
      api("/api/v1/stats"),
      api("/api/v1/networks"),
      api("/api/v1/relays"),
      api("/api/v1/nodes"),
      api("/api/v1/controller/profile"),
    ]);
    state.stats = stats;
    state.networks = nets.networks || [];
    state.relays = relays.relays || [];
    state.nodes = nodes.nodes || [];
    state.profile = profile;
    $("#sidebar-ctrl-id").textContent = `ID: ${stats.controller_id}`;
  }

  async function setView(view, networkId = null) {
    state.view = view;
    if (networkId) state.selectedNetworkId = networkId;
    $$(".nav-item").forEach((b) => {
      const target = view === "network-detail" ? "networks" : view;
      b.classList.toggle("active", b.dataset.view === target);
    });
    $$(".view").forEach((s) => s.classList.add("hidden"));
    const titles = {
      overview: "控制器概览",
      networks: "虚拟网络 Networks",
      "network-detail": "网络详情",
      relays: "中继节点 Relays (Moons)",
      nodes: "已注册设备 Nodes",
      profile: "控制器配置 Profile",
    };
    $("#page-title").textContent = titles[view] || "EasyZT";
    $(`#view-${view}`).classList.remove("hidden");

    if (view === "overview") renderOverview();
    else if (view === "networks") renderNetworks();
    else if (view === "network-detail") await renderNetworkDetail(state.selectedNetworkId);
    else if (view === "relays") renderRelays();
    else if (view === "nodes") renderNodes();
    else if (view === "profile") renderProfile();
  }

  function renderOverview() {
    const st = state.stats || {};
    const rows = state.networks.slice(0, 6).map((n) => `
      <tr>
        <td><a href="#" data-open-net="${esc(n.id)}" class="mono" style="color:#93c5fd;text-decoration:none">${esc(n.id)}</a></td>
        <td>${esc(n.name)}</td>
        <td><span class="badge ${n.private ? "amber" : "green"}">${n.private ? "Private" : "Public"}</span></td>
        <td class="mono">${esc(n.cidr)}</td>
        <td>${n.authorized_count} / ${n.member_count}</td>
        <td><button class="btn ghost sm" data-open-net="${esc(n.id)}">管理</button></td>
      </tr>
    `).join("");

    $("#view-overview").innerHTML = `
      <div class="stats-grid">
        <div class="card stat-card"><div class="stat-label">控制器 ID (10-hex)</div><div class="stat-value mono" style="font-size:18px;margin-top:10px">${esc(st.controller_id || "—")}</div></div>
        <div class="card stat-card"><div class="stat-label">虚拟网络</div><div class="stat-value">${st.network_count ?? 0}</div></div>
        <div class="card stat-card"><div class="stat-label">在线设备 / 总设备</div><div class="stat-value">${st.online_nodes ?? 0} <span class="muted small">/ ${st.node_count ?? 0}</span></div></div>
        <div class="card stat-card"><div class="stat-label">待授权申请</div><div class="stat-value" style="color:${(st.pending_count || 0) > 0 ? "#fcd34d" : "inherit"}">${st.pending_count ?? 0}</div></div>
        <div class="card stat-card"><div class="stat-label">活跃中继 (Relays)</div><div class="stat-value">${st.relay_count ?? 0}</div></div>
      </div>

      <div class="card">
        <div class="card-header">
          <h3>快速接入指南</h3>
        </div>
        <p class="muted small" style="margin-top:0">任何桌面端或安卓客户端只需填写控制器地址与 16 位 Network ID 即可申请加入网络：</p>
        <div class="code-pill" data-copy="easyzt-cli set-controller ${esc(location.origin)}">easyzt-cli set-controller ${esc(location.origin)}</div>
        <div style="height:8px"></div>
        <div class="code-pill" data-copy="easyzt-cli join &lt;16-hex-network-id&gt;">easyzt-cli join &lt;16-hex-network-id&gt;</div>
      </div>

      <div class="card">
        <div class="card-header">
          <h3>最近网络</h3>
          <button class="btn primary sm" id="ov-create-net">+ 新建网络</button>
        </div>
        ${state.networks.length ? `
          <div class="table-wrap">
            <table>
              <thead><tr><th>Network ID</th><th>名称</th><th>访问模式</th><th>CIDR</th><th>已授权/成员</th><th></th></tr></thead>
              <tbody>${rows}</tbody>
            </table>
          </div>
        ` : `<div class="empty-state">尚未创建网络，点击“+ 新建网络”开始组网。</div>`}
      </div>
    `;
    bindCommonLinks($("#view-overview"));
    $("#ov-create-net")?.addEventListener("click", openCreateNetworkModal);
  }

  function renderNetworks() {
    const rows = state.networks.map((n) => `
      <tr>
        <td>
          <span class="mono" style="color:#93c5fd;cursor:pointer" data-open-net="${esc(n.id)}">${esc(n.id)}</span>
          <button class="btn ghost sm" style="margin-left:6px;padding:2px 6px" data-copy="${esc(n.id)}">复制</button>
        </td>
        <td><strong>${esc(n.name)}</strong><div class="tiny muted">${esc(n.description)}</div></td>
        <td><span class="badge ${n.private ? "amber" : "green"}">${n.private ? "Private" : "Public"}</span></td>
        <td class="mono">${esc(n.cidr)}</td>
        <td>${n.online_count} 在线 / ${n.authorized_count} 授权 / ${n.member_count} 总计</td>
        <td class="mono muted">r${n.revision}</td>
        <td>
          <div class="actions-row">
            <button class="btn primary sm" data-open-net="${esc(n.id)}">管理成员</button>
            <button class="btn danger sm" data-del-net="${esc(n.id)}">删除</button>
          </div>
        </td>
      </tr>
    `).join("");

    $("#view-networks").innerHTML = `
      <div class="card">
        <div class="card-header">
          <h3>所有虚拟网络 (${state.networks.length})</h3>
          <button class="btn primary sm" id="nets-create-btn">+ 创建网络</button>
        </div>
        ${state.networks.length ? `
          <div class="table-wrap">
            <table>
              <thead><tr><th>Network ID (16-hex)</th><th>名称</th><th>模式</th><th>网段</th><th>成员</th><th>版本</th><th>操作</th></tr></thead>
              <tbody>${rows}</tbody>
            </table>
          </div>
        ` : `<div class="empty-state">暂无网络。创建网络后将自动生成 16 位十六进制 Network ID。</div>`}
      </div>
    `;
    bindCommonLinks($("#view-networks"));
    $("#nets-create-btn")?.addEventListener("click", openCreateNetworkModal);
    $$("[data-del-net]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const id = btn.dataset.delNet;
        if (!confirm(`确认删除网络 ${id}？所有成员配置将被清除。`)) return;
        await api(`/api/v1/networks/${id}`, { method: "DELETE" });
        toast("网络已删除");
        await loadAll();
        renderNetworks();
      });
    });
  }

  async function renderNetworkDetail(netId) {
    if (!netId) {
      await setView("networks");
      return;
    }
    const [net, mResp] = await Promise.all([
      api(`/api/v1/networks/${netId}`),
      api(`/api/v1/networks/${netId}/members`),
    ]);
    const members = mResp.members || [];
    const flags = net.flags || {};

    const memberRows = members.map((m) => {
      const statusBadge = m.revoked
        ? `<span class="badge red">已吊销</span>`
        : m.authorized
        ? `<span class="badge green">已授权</span>`
        : `<span class="badge amber">待授权</span>`;
      return `
        <tr>
          <td>
            <label class="check-label">
              <input type="checkbox" data-auth-toggle="${esc(m.node_id)}" ${m.authorized && !m.revoked ? "checked" : ""} />
              <span>${statusBadge}</span>
            </label>
          </td>
          <td>
            <div class="mono" style="color:#93c5fd">${esc(m.node_id)}</div>
            <div class="tiny muted">${esc(m.os)}/${esc(m.arch)} ${esc(m.app_version)}</div>
          </td>
          <td>
            <input type="text" data-m-name="${esc(m.node_id)}" value="${esc(m.name || m.hostname)}" style="min-width:120px" />
          </td>
          <td>
            <div><span class="dot ${m.online ? "online" : ""}"></span> ${m.online ? "在线" : "离线"}</div>
            <div class="tiny muted">${fmtTime(m.last_seen_at)} · ${esc(m.last_ip)}</div>
          </td>
          <td>
            <input type="text" class="mono" data-m-ip="${esc(m.node_id)}" value="${esc(m.assigned_ip)}" placeholder="自动分配" style="min-width:120px" />
          </td>
          <td>
            <input type="text" class="mono" data-m-proxy="${esc(m.node_id)}" value="${esc((m.proxy_cidrs || []).join(","))}" placeholder="192.168.1.0/24" style="min-width:140px" />
          </td>
          <td style="text-align:center">
            <input type="checkbox" data-m-exit="${esc(m.node_id)}" ${m.enable_exit_node ? "checked" : ""} />
          </td>
          <td>
            <div class="actions-row">
              <button class="btn primary sm" data-m-save="${esc(m.node_id)}">保存</button>
              <button class="btn ghost sm" data-m-toml="${esc(m.node_id)}" ${m.authorized && !m.revoked ? "" : "disabled"}>TOML</button>
              <button class="btn warn sm" data-m-revoke="${esc(m.node_id)}">吊销</button>
              <button class="btn danger sm" data-m-del="${esc(m.node_id)}">删</button>
            </div>
          </td>
        </tr>
      `;
    }).join("");

    const relayChecks = state.relays.map((r) => {
      const checked = (net.relay_ids || []).includes(r.id);
      return `<label class="check-label"><input type="checkbox" name="net-relay" value="${esc(r.id)}" ${checked ? "checked" : ""} /> ${esc(r.name)} <span class="mono tiny muted">(${esc(r.uri)})</span></label>`;
    }).join("");

    $("#view-network-detail").innerHTML = `
      <div class="card">
        <div class="net-hero">
          <div>
            <button class="btn ghost sm" id="nd-back">← 返回列表</button>
            <h3 style="margin:10px 0 4px">${esc(net.name)} <span class="badge ${net.private ? "amber" : "green"}">${net.private ? "Private (需授权)" : "Public (自动授权)"}</span></h3>
            <div class="net-id-big mono" data-copy="${esc(net.id)}">${esc(net.id)}</div>
            <div class="tiny muted">点击 Network ID 复制 · Revision r${net.revision} · EasyTier 内部网络名: <span class="mono">${esc(net.et_network_name)}</span></div>
          </div>
          <div style="display:flex;flex-direction:column;gap:8px;align-items:flex-end">
            <div class="code-pill" data-copy="easyzt-cli join ${esc(net.id)}">easyzt-cli join ${esc(net.id)}</div>
            <div class="actions-row">
              <button class="btn warn sm" id="nd-rotate">轮换密钥 (Rotate Secret)</button>
              <button class="btn danger sm" id="nd-delete">删除网络</button>
            </div>
          </div>
        </div>
      </div>

      <div class="card">
        <div class="card-header">
          <h3>成员列表 Members (${members.length})</h3>
          <span class="tiny muted">勾选“已授权”后系统将自动分配 IPv4 并下发编译后的 EasyTier TOML</span>
        </div>
        ${members.length ? `
          <div class="table-wrap">
            <table>
              <thead>
                <tr><th>Auth 状态</th><th>Node ID</th><th>名称</th><th>在线状态</th><th>Managed IPv4</th><th>子网代理 (Proxy CIDRs)</th><th>Exit</th><th>操作</th></tr>
              </thead>
              <tbody>${memberRows}</tbody>
            </table>
          </div>
        ` : `<div class="empty-state">暂无设备加入。请在桌面端或安卓端输入 Network ID <span class="mono">${esc(net.id)}</span> 发起接入申请。</div>`}
      </div>

      <div class="card">
        <div class="card-header"><h3>网络设置与 EasyTier 参数</h3></div>
        <form id="nd-settings-form">
          <div class="grid-2">
            <div>
              <label>网络名称</label>
              <input type="text" id="ns-name" value="${esc(net.name)}" required />
            </div>
            <div>
              <label>IPv4 CIDR 地址池</label>
              <input type="text" id="ns-cidr" class="mono" value="${esc(net.cidr)}" required />
            </div>
            <div>
              <label>默认协议</label>
              <select id="ns-proto">
                ${["tcp", "udp", "quic", "ws", "wss"].map((p) => `<option value="${p}" ${flags.default_protocol === p ? "selected" : ""}>${p}</option>`).join("")}
              </select>
            </div>
            <div>
              <label>MTU</label>
              <input type="number" id="ns-mtu" value="${flags.mtu || 1380}" min="576" max="9000" />
            </div>
          </div>

          <label>描述</label>
          <input type="text" id="ns-desc" value="${esc(net.description)}" />

          <label>访问控制</label>
          <div class="checkbox-grid">
            <label class="check-label"><input type="checkbox" id="ns-private" ${net.private ? "checked" : ""} /> Private 私有网络（新设备需手动勾选授权）</label>
          </div>

          <label>EasyTier Flags</label>
          <div class="checkbox-grid">
            <label class="check-label"><input type="checkbox" id="nf-enc" ${flags.enable_encryption !== false ? "checked" : ""} /> 开启加密</label>
            <label class="check-label"><input type="checkbox" id="nf-ipv6" ${flags.enable_ipv6 !== false ? "checked" : ""} /> 启用 IPv6</label>
            <label class="check-label"><input type="checkbox" id="nf-lat" ${flags.latency_first ? "checked" : ""} /> 延迟优先</label>
            <label class="check-label"><input type="checkbox" id="nf-kcp" ${flags.enable_kcp_proxy ? "checked" : ""} /> KCP 代理</label>
            <label class="check-label"><input type="checkbox" id="nf-quic" ${flags.enable_quic_proxy ? "checked" : ""} /> QUIC 代理</label>
            <label class="check-label"><input type="checkbox" id="nf-dns" ${flags.accept_dns ? "checked" : ""} /> Magic DNS</label>
            <label class="check-label"><input type="checkbox" id="nf-priv" ${flags.private_mode ? "checked" : ""} /> Private Mode</label>
            <label class="check-label"><input type="checkbox" id="nf-nop2p" ${flags.disable_p2p ? "checked" : ""} /> 禁用 P2P（强制中继）</label>
          </div>

          <label>绑定中继节点（不勾选则自动使用所有 Default Relays）</label>
          <div class="checkbox-grid">${relayChecks || `<span class="muted tiny">暂无中继节点，可在 Relays 页面添加。</span>`}</div>

          <label>自定义额外 Peer URI（每行一个，如 tcp://1.2.3.4:11010）</label>
          <textarea id="ns-peers">${esc((net.custom_peers || []).join("\n"))}</textarea>

          <label>托管路由 Managed Routes（JSON 数组: [{"target":"192.168.10.0/24","via_node_id":"<10-hex>"}]）</label>
          <textarea id="ns-routes">${esc(JSON.stringify(net.managed_routes || [], null, 2))}</textarea>

          <div style="margin-top:14px">
            <button type="submit" class="btn primary">保存设置并递增 Revision</button>
          </div>
        </form>
      </div>
    `;

    bindCommonLinks($("#view-network-detail"));
    $("#nd-back").addEventListener("click", () => setView("networks"));
    $("#nd-rotate").addEventListener("click", async () => {
      if (!confirm("轮换 EasyTier 网络密钥后，所有已授权设备将在下次同步时自动重启到新密钥。是否继续？")) return;
      await api(`/api/v1/networks/${net.id}/rotate-secret`, { method: "POST" });
      toast("密钥已轮换，Revision 已递增");
      await loadAll();
      await renderNetworkDetail(net.id);
    });
    $("#nd-delete").addEventListener("click", async () => {
      if (!confirm(`确定删除网络 ${net.id}？`)) return;
      await api(`/api/v1/networks/${net.id}`, { method: "DELETE" });
      toast("网络已删除");
      await loadAll();
      await setView("networks");
    });

    $$("[data-auth-toggle]").forEach((cb) => {
      cb.addEventListener("change", async () => {
        const nodeId = cb.dataset.authToggle;
        try {
          await api(`/api/v1/networks/${net.id}/members/${nodeId}`, {
            method: "PATCH",
            body: JSON.stringify({ authorized: cb.checked, revoked: false }),
          });
          toast(cb.checked ? `已授权设备 ${nodeId}` : `已取消授权 ${nodeId}`);
          await loadAll();
          await renderNetworkDetail(net.id);
        } catch (err) {
          toast(err.message);
          cb.checked = !cb.checked;
        }
      });
    });

    $$("[data-m-save]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const nodeId = btn.dataset.mSave;
        const name = $(`[data-m-name="${nodeId}"]`).value.trim();
        const ip = $(`[data-m-ip="${nodeId}"]`).value.trim();
        const proxyRaw = $(`[data-m-proxy="${nodeId}"]`).value.trim();
        const exit = $(`[data-m-exit="${nodeId}"]`).checked;
        const proxyCIDRs = proxyRaw ? proxyRaw.split(",").map((s) => s.trim()).filter(Boolean) : [];
        try {
          await api(`/api/v1/networks/${net.id}/members/${nodeId}`, {
            method: "PATCH",
            body: JSON.stringify({ name, assigned_ip: ip, proxy_cidrs: proxyCIDRs, enable_exit_node: exit }),
          });
          toast(`成员 ${nodeId} 已更新`);
          await loadAll();
          await renderNetworkDetail(net.id);
        } catch (err) {
          toast(err.message);
        }
      });
    });

    $$("[data-m-revoke]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const nodeId = btn.dataset.mRevoke;
        await api(`/api/v1/networks/${net.id}/members/${nodeId}`, {
          method: "PATCH",
          body: JSON.stringify({ revoked: true, authorized: false }),
        });
        toast(`设备 ${nodeId} 已吊销`);
        await loadAll();
        await renderNetworkDetail(net.id);
      });
    });

    $$("[data-m-del]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const nodeId = btn.dataset.mDel;
        if (!confirm(`确定移除成员 ${nodeId}？`)) return;
        await api(`/api/v1/networks/${net.id}/members/${nodeId}`, { method: "DELETE" });
        toast(`成员 ${nodeId} 已移除`);
        await loadAll();
        await renderNetworkDetail(net.id);
      });
    });

    $$("[data-m-toml]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const nodeId = btn.dataset.mToml;
        try {
          const toml = await api(`/api/v1/networks/${net.id}/members/${nodeId}/config.toml`);
          showModal(`EasyTier TOML — ${nodeId}`, `
            <div class="actions-row" style="margin-bottom:8px">
              <button class="btn primary sm" id="copy-toml-btn">复制 TOML</button>
            </div>
            <pre class="code-block">${esc(toml)}</pre>
          `);
          $("#copy-toml-btn").addEventListener("click", () => copyText(toml, "TOML 已复制"));
        } catch (err) {
          toast(err.message);
        }
      });
    });

    $("#nd-settings-form").addEventListener("submit", async (e) => {
      e.preventDefault();
      let routes = [];
      try {
        routes = JSON.parse($("#ns-routes").value || "[]");
        if (!Array.isArray(routes)) throw new Error("必须是数组");
      } catch (err) {
        toast("托管路由 JSON 无效: " + err.message);
        return;
      }
      const relayIDs = $$('input[name="net-relay"]:checked').map((el) => el.value);
      const customPeers = $("#ns-peers").value.split("\n").map((s) => s.trim()).filter(Boolean);
      const payload = {
        name: $("#ns-name").value.trim(),
        description: $("#ns-desc").value.trim(),
        cidr: $("#ns-cidr").value.trim(),
        private: $("#ns-private").checked,
        relay_ids: relayIDs,
        custom_peers: customPeers,
        managed_routes: routes,
        flags: {
          default_protocol: $("#ns-proto").value,
          mtu: parseInt($("#ns-mtu").value, 10) || 1380,
          enable_encryption: $("#nf-enc").checked,
          enable_ipv6: $("#nf-ipv6").checked,
          latency_first: $("#nf-lat").checked,
          enable_kcp_proxy: $("#nf-kcp").checked,
          enable_quic_proxy: $("#nf-quic").checked,
          accept_dns: $("#nf-dns").checked,
          private_mode: $("#nf-priv").checked,
          disable_p2p: $("#nf-nop2p").checked,
          multi_thread: true,
        },
      };
      try {
        await api(`/api/v1/networks/${net.id}`, { method: "PATCH", body: JSON.stringify(payload) });
        toast("网络设置已保存");
        await loadAll();
        await renderNetworkDetail(net.id);
      } catch (err) {
        toast(err.message);
      }
    });
  }

  function renderRelays() {
    const rows = state.relays.map((r) => `
      <tr>
        <td><strong>${esc(r.name)}</strong><div class="tiny muted">${esc(r.description)}</div></td>
        <td class="mono">${esc(r.uri)}</td>
        <td>${esc(r.region)}</td>
        <td><span class="badge ${r.is_default ? "blue" : "gray"}">${r.is_default ? "Default" : "Custom"}</span></td>
        <td><span class="badge ${r.enabled ? "green" : "red"}">${r.enabled ? "启用" : "停用"}</span></td>
        <td>
          <div class="actions-row">
            <button class="btn ghost sm" data-r-toggle="${esc(r.id)}" data-enabled="${r.enabled ? "1" : "0"}">${r.enabled ? "停用" : "启用"}</button>
            <button class="btn danger sm" data-r-del="${esc(r.id)}">删除</button>
          </div>
        </td>
      </tr>
    `).join("");

    const relayCmd = "easytier-core --listeners tcp://0.0.0.0:11010 udp://0.0.0.0:11010 ws://0.0.0.0:11011 --relay-all-peer-rpc --multi-thread";

    $("#view-relays").innerHTML = `
      <div class="card">
        <div class="card-header">
          <h3>自建 EasyTier Relay 部署命令</h3>
        </div>
        <div class="code-pill" data-copy="${esc(relayCmd)}">${esc(relayCmd)}</div>
      </div>

      <div class="card">
        <div class="card-header">
          <h3>中继节点列表 (${state.relays.length})</h3>
          <button class="btn primary sm" id="add-relay-btn">+ 添加中继</button>
        </div>
        ${state.relays.length ? `
          <div class="table-wrap">
            <table>
              <thead><tr><th>名称</th><th>URI</th><th>区域</th><th>默认</th><th>状态</th><th>操作</th></tr></thead>
              <tbody>${rows}</tbody>
            </table>
          </div>
        ` : `<div class="empty-state">尚未添加自建中继节点。</div>`}
      </div>
    `;
    bindCommonLinks($("#view-relays"));
    $("#add-relay-btn").addEventListener("click", openCreateRelayModal);
    $$("[data-r-toggle]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const enabled = btn.dataset.enabled === "1";
        await api(`/api/v1/relays/${btn.dataset.rToggle}`, {
          method: "PATCH",
          body: JSON.stringify({ enabled: !enabled }),
        });
        toast("中继状态已更新");
        await loadAll();
        renderRelays();
      });
    });
    $$("[data-r-del]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        if (!confirm("确定删除该中继节点？")) return;
        await api(`/api/v1/relays/${btn.dataset.rDel}`, { method: "DELETE" });
        toast("中继已删除");
        await loadAll();
        renderRelays();
      });
    });
  }

  function renderNodes() {
    const rows = state.nodes.map((n) => `
      <tr>
        <td class="mono" style="color:#93c5fd">${esc(n.node_id)}</td>
        <td>${esc(n.hostname || "—")}</td>
        <td>${esc(n.os)}/${esc(n.arch)}</td>
        <td class="mono">${esc(n.app_version || "—")}</td>
        <td class="mono">${esc(n.last_ip || "—")}</td>
        <td><span class="dot ${n.online ? "online" : ""}"></span> ${n.online ? "在线" : "离线"} <span class="tiny muted">(${fmtTime(n.last_seen_at)})</span></td>
        <td>${n.network_count}</td>
      </tr>
    `).join("");

    $("#view-nodes").innerHTML = `
      <div class="card">
        <div class="card-header"><h3>所有注册设备 (${state.nodes.length})</h3></div>
        ${state.nodes.length ? `
          <div class="table-wrap">
            <table>
              <thead><tr><th>Node ID (10-hex)</th><th>主机名</th><th>平台</th><th>客户端版本</th><th>最近来源 IP</th><th>状态</th><th>加入网络数</th></tr></thead>
              <tbody>${rows}</tbody>
            </table>
          </div>
        ` : `<div class="empty-state">暂无客户端连接记录。</div>`}
      </div>
    `;
  }

  function renderProfile() {
    const profUrl = `${location.origin}/api/v1/controller/profile`;
    const profJson = JSON.stringify(state.profile || {}, null, 2);
    $("#view-profile").innerHTML = `
      <div class="card">
        <div class="card-header"><h3>控制器 Profile（替代 ZeroTier Planet 文件）</h3></div>
        <p class="muted small" style="margin-top:0">桌面端与安卓端无需重新编译二进制文件，只需导入下方 URL 或 JSON 文件即可切换到您的自托管控制器与默认 Relay。</p>
        <div class="actions-row" style="margin-bottom:10px">
          <button class="btn primary sm" id="dl-profile-btn">下载 easyzt-profile.json</button>
          <button class="btn ghost sm" data-copy="${esc(profUrl)}">复制 Profile URL</button>
        </div>
        <div class="code-pill" data-copy="${esc(profUrl)}">${esc(profUrl)}</div>
        <pre class="code-block">${esc(profJson)}</pre>
      </div>

      <div class="card">
        <div class="card-header"><h3>修改管理员密码</h3></div>
        <form id="pw-form" style="max-width:360px">
          <label>当前密码</label>
          <input type="password" id="pw-cur" required />
          <label>新密码（至少 6 位）</label>
          <input type="password" id="pw-new" minlength="6" required />
          <button type="submit" class="btn primary sm" style="margin-top:12px">更新密码</button>
        </form>
      </div>
    `;
    bindCommonLinks($("#view-profile"));
    $("#dl-profile-btn").addEventListener("click", () => {
      const blob = new Blob([profJson], { type: "application/json" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = "easyzt-profile.json";
      a.click();
      URL.revokeObjectURL(url);
    });
    $("#pw-form").addEventListener("submit", async (e) => {
      e.preventDefault();
      try {
        await api("/api/v1/auth/change-password", {
          method: "POST",
          body: JSON.stringify({ current_password: $("#pw-cur").value, new_password: $("#pw-new").value }),
        });
        toast("密码已更新");
        $("#pw-cur").value = "";
        $("#pw-new").value = "";
      } catch (err) {
        toast(err.message);
      }
    });
  }

  function openCreateNetworkModal() {
    showModal("创建虚拟网络", `
      <form id="create-net-form">
        <label>网络名称</label>
        <input type="text" id="cn-name" placeholder="例如：Home Lab / Office Mesh" required />
        <label>IPv4 CIDR 网段</label>
        <input type="text" id="cn-cidr" class="mono" value="10.144.0.0/24" required />
        <label>描述（可选）</label>
        <input type="text" id="cn-desc" placeholder="网络用途说明" />
        <div class="checkbox-grid" style="margin-top:12px">
          <label class="check-label"><input type="checkbox" id="cn-private" checked /> Private 私有网络（需手动授权设备）</label>
        </div>
        <button type="submit" class="btn primary full">立即创建</button>
      </form>
    `);
    $("#create-net-form").addEventListener("submit", async (e) => {
      e.preventDefault();
      try {
        const net = await api("/api/v1/networks", {
          method: "POST",
          body: JSON.stringify({
            name: $("#cn-name").value.trim(),
            cidr: $("#cn-cidr").value.trim(),
            description: $("#cn-desc").value.trim(),
            private: $("#cn-private").checked,
          }),
        });
        closeModal();
        toast(`已创建网络 ${net.id}`);
        await loadAll();
        await setView("network-detail", net.id);
      } catch (err) {
        toast(err.message);
      }
    });
  }

  function openCreateRelayModal() {
    showModal("添加自建中继节点", `
      <form id="create-relay-form">
        <label>名称</label>
        <input type="text" id="cr-name" placeholder="例如：Aliyun SH Relay" required />
        <label>EasyTier URI</label>
        <input type="text" id="cr-uri" class="mono" placeholder="tcp://1.2.3.4:11010" required />
        <label>区域 Region</label>
        <input type="text" id="cr-region" value="self-hosted" />
        <label>备注</label>
        <input type="text" id="cr-desc" />
        <div class="checkbox-grid" style="margin-top:12px">
          <label class="check-label"><input type="checkbox" id="cr-default" checked /> 设为默认中继</label>
          <label class="check-label"><input type="checkbox" id="cr-enabled" checked /> 立即启用</label>
        </div>
        <button type="submit" class="btn primary full">添加中继</button>
      </form>
    `);
    $("#create-relay-form").addEventListener("submit", async (e) => {
      e.preventDefault();
      try {
        await api("/api/v1/relays", {
          method: "POST",
          body: JSON.stringify({
            name: $("#cr-name").value.trim(),
            uri: $("#cr-uri").value.trim(),
            region: $("#cr-region").value.trim(),
            description: $("#cr-desc").value.trim(),
            is_default: $("#cr-default").checked,
            enabled: $("#cr-enabled").checked,
          }),
        });
        closeModal();
        toast("中继节点已添加");
        await loadAll();
        renderRelays();
      } catch (err) {
        toast(err.message);
      }
    });
  }

  function bindCommonLinks(root) {
    root.querySelectorAll("[data-open-net]").forEach((el) => {
      el.addEventListener("click", (e) => {
        e.preventDefault();
        setView("network-detail", el.dataset.openNet);
      });
    });
    root.querySelectorAll("[data-copy]").forEach((el) => {
      el.addEventListener("click", () => copyText(el.dataset.copy));
    });
  }

  // Event wiring
  $("#modal-close").addEventListener("click", closeModal);
  $("#modal-root").addEventListener("click", (e) => {
    if (e.target === $("#modal-root")) closeModal();
  });
  $("#btn-new-network-top").addEventListener("click", openCreateNetworkModal);
  $("#btn-refresh").addEventListener("click", async () => {
    await loadAll();
    await setView(state.view, state.selectedNetworkId);
    toast("数据已刷新");
  });
  $$(".nav-item").forEach((btn) => {
    btn.addEventListener("click", () => setView(btn.dataset.view));
  });
  $("#btn-logout").addEventListener("click", async () => {
    try { await api("/api/v1/auth/logout", { method: "POST" }); } catch {}
    state.token = "";
    localStorage.removeItem("easyzt_token");
    showLogin();
  });

  $("#login-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const errEl = $("#login-error");
    errEl.classList.add("hidden");
    try {
      const resp = await api("/api/v1/auth/login", {
        method: "POST",
        body: JSON.stringify({
          username: $("#login-user").value.trim(),
          password: $("#login-pass").value,
        }),
      });
      state.token = resp.token;
      state.user = resp.user;
      localStorage.setItem("easyzt_token", resp.token);
      showApp();
      await loadAll();
      await setView("overview");
    } catch (err) {
      errEl.textContent = err.message;
      errEl.classList.remove("hidden");
    }
  });

  async function init() {
    try {
      const me = await api("/api/v1/auth/me");
      state.user = me.user;
      showApp();
      await loadAll();
      await setView("overview");
    } catch {
      showLogin();
    }
  }

  init();
})();
