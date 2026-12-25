(() => {
  const invoke = window.__TAURI__?.core?.invoke;
  let snapshot = null;
  const expanded = new Set();

  const $ = (s) => document.querySelector(s);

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
    toast._t = setTimeout(() => el.classList.add("hidden"), 2400);
  }

  async function call(cmd, args = {}) {
    if (!invoke) throw new Error("Tauri IPC unavailable");
    return await invoke(cmd, args);
  }

  function statusBadge(st) {
    if (st === "authorized") return `<span class="pill online">AUTHORIZED</span>`;
    if (st === "pending_auth") return `<span class="pill warn">WAITING FOR AUTH</span>`;
    if (st === "revoked") return `<span class="pill offline">REVOKED</span>`;
    if (st === "not_found") return `<span class="pill offline">NOT FOUND</span>`;
    return `<span class="pill gray">${esc(st.toUpperCase())}</span>`;
  }

  function render() {
    if (!snapshot) return;
    $("#node-id").textContent = snapshot.node_id;
    const ctrlPill = $("#ctrl-status");
    ctrlPill.textContent = snapshot.controller_online ? "ONLINE" : "OFFLINE";
    ctrlPill.className = `pill ${snapshot.controller_online ? "online" : "offline"}`;

    const errEl = $("#banner-error");
    if (snapshot.last_error) {
      errEl.textContent = `控制器同步错误 (${snapshot.controller_url}): ${snapshot.last_error}`;
      errEl.classList.remove("hidden");
    } else {
      errEl.classList.add("hidden");
    }

    const winWarn = $("#banner-win-warn");
    if (snapshot.os === "windows") {
      if (!snapshot.is_elevated) {
        winWarn.innerHTML = `<span>Windows 创建 Wintun 虚拟网卡需要管理员权限。</span><button class="btn ghost sm" id="btn-relaunch-admin">以管理员身份重启</button>`;
        winWarn.classList.remove("hidden");
        $("#btn-relaunch-admin")?.addEventListener("click", async () => {
          try {
            await call("relaunch_as_admin");
          } catch (err) {
            toast(err);
          }
        });
      } else if (!snapshot.wintun_ready) {
        winWarn.innerHTML = `<span>未检测到 <strong>wintun.dll</strong>，请将 wintun.dll 放在 easytier-core.exe 同目录。</span>`;
        winWarn.classList.remove("hidden");
      } else {
        winWarn.classList.add("hidden");
      }
    } else {
      winWarn.classList.add("hidden");
    }

    const list = $("#networks-list");
    if (!snapshot.networks.length) {
      list.innerHTML = `
        <div class="empty">
          尚未加入任何网络。<br/>
          在上方输入自托管控制器生成的 <strong>16 位十六进制 Network ID</strong>，然后联系管理员在控制台勾选授权即可。
        </div>`;
      return;
    }

    list.innerHTML = snapshot.networks.map((n) => {
      const open = expanded.has(n.network_id);
      const relays = (n.relays || []).map((r) => `<span class="pill gray mono">${esc(r)}</span>`).join(" ");
      return `
        <div class="net-card">
          <div class="net-head">
            <div>
              <div class="net-title">
                <span>${esc(n.name || n.network_id)}</span>
                ${statusBadge(n.status)}
              </div>
              <div class="tiny muted mono" style="margin-top:3px">ID: ${esc(n.network_id)} · rev ${n.revision} · engine: ${esc(n.engine_status)}${n.pid ? ` (pid ${n.pid})` : ""}</div>
            </div>
            <div class="row">
              <label class="check">
                <input type="checkbox" data-toggle="${esc(n.network_id)}" ${n.enabled ? "checked" : ""} />
                <span>启用</span>
              </label>
              <button class="btn ghost sm" data-expand="${esc(n.network_id)}">${open ? "收起详情" : "详情/日志"}</button>
              <button class="btn danger sm" data-leave="${esc(n.network_id)}">退出</button>
            </div>
          </div>
          <div class="net-meta">
            <div>IPv4: <strong class="mono clickable" data-copy="${esc(n.assigned_ip)}">${esc(n.assigned_ip || "未分配")}</strong></div>
            <div>CIDR: <span class="mono">${esc(n.cidr || "—")}</span></div>
            ${n.message ? `<div style="color:#fcd34d">${esc(n.message)}</div>` : ""}
          </div>
          ${relays ? `<div class="net-meta" style="gap:6px">${relays}</div>` : ""}
          ${open ? `
            <div class="drawer" id="drawer-${esc(n.network_id)}">
              <div class="tiny muted">运行日志 Logs</div>
              <pre id="logs-${esc(n.network_id)}">加载中...</pre>
              <div class="tiny muted" style="margin-top:10px">当前编译的 EasyTier TOML</div>
              <pre id="toml-${esc(n.network_id)}">加载中...</pre>
            </div>
          ` : ""}
        </div>
      `;
    }).join("");

    list.querySelectorAll("[data-copy]").forEach((el) => {
      el.addEventListener("click", async () => {
        if (!el.dataset.copy) return;
        await navigator.clipboard.writeText(el.dataset.copy).catch(() => {});
        toast(`已复制 ${el.dataset.copy}`);
      });
    });

    list.querySelectorAll("[data-toggle]").forEach((cb) => {
      cb.addEventListener("change", async () => {
        try {
          snapshot = await call("toggle_network", { networkId: cb.dataset.toggle, enabled: cb.checked });
          render();
        } catch (err) {
          toast(err);
        }
      });
    });

    list.querySelectorAll("[data-leave]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const id = btn.dataset.leave;
        if (!confirm(`确认退出网络 ${id}？本地配置将被清除。`)) return;
        try {
          snapshot = await call("leave_network", { networkId: id });
          expanded.delete(id);
          render();
          toast(`已退出 ${id}`);
        } catch (err) {
          toast(err);
        }
      });
    });

    list.querySelectorAll("[data-expand]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const id = btn.dataset.expand;
        if (expanded.has(id)) {
          expanded.delete(id);
          render();
        } else {
          expanded.add(id);
          render();
          await loadDrawer(id);
        }
      });
    });

    expanded.forEach((id) => loadDrawer(id));
  }

  async function loadDrawer(id) {
    try {
      const [logs, toml] = await Promise.all([
        call("get_network_logs", { networkId: id }),
        call("get_network_toml", { networkId: id }),
      ]);
      const logsEl = document.getElementById(`logs-${id}`);
      const tomlEl = document.getElementById(`toml-${id}`);
      if (logsEl) logsEl.textContent = (logs && logs.length) ? logs.join("\n") : "(暂无日志)";
      if (tomlEl) tomlEl.textContent = toml || "(未授权或尚无 TOML)";
    } catch {}
  }

  async function refresh() {
    try {
      snapshot = await call("get_snapshot");
      render();
    } catch (err) {
      toast(err);
    }
  }

  $("#node-id").addEventListener("click", async () => {
    if (!snapshot) return;
    await navigator.clipboard.writeText(snapshot.node_id).catch(() => {});
    toast(`已复制 Node ID: ${snapshot.node_id}`);
  });

  $("#btn-sync").addEventListener("click", async () => {
    try {
      snapshot = await call("sync_now");
      render();
      toast("同步完成");
    } catch (err) {
      await refresh();
      toast("同步失败: " + err);
    }
  });

  $("#btn-join").addEventListener("click", async () => {
    const id = $("#join-input").value.trim();
    if (!id) return;
    try {
      snapshot = await call("join_network", { networkId: id });
      $("#join-input").value = "";
      render();
      toast(`已提交加入请求 ${id}`);
    } catch (err) {
      toast(err);
    }
  });

  $("#btn-settings").addEventListener("click", () => {
    if (!snapshot) return;
    $("#set-url").value = snapshot.controller_url;
    $("#set-et-path").value = snapshot.easytier_core_path || "";
    $("#set-interval").value = snapshot.sync_interval_sec || 10;
    $("#set-dryrun").checked = !!snapshot.dry_run;
    $("#resolved-et-hint").textContent = snapshot.resolved_easytier_path
      ? `自动检测到: ${snapshot.resolved_easytier_path}`
      : "未检测到 easytier-core 二进制文件";
    $("#settings-modal").classList.remove("hidden");
  });

  $("#settings-close").addEventListener("click", () => $("#settings-modal").classList.add("hidden"));

  $("#btn-save-url").addEventListener("click", async () => {
    try {
      snapshot = await call("set_controller_url", { url: $("#set-url").value.trim() });
      render();
      toast("控制器地址已更新");
    } catch (err) {
      toast(err);
    }
  });

  $("#btn-import-url").addEventListener("click", async () => {
    try {
      const p = await call("import_profile_url", { url: $("#set-profile-url").value.trim() });
      toast(`已导入 Profile: ${p.name}`);
      await refresh();
    } catch (err) {
      toast(err);
    }
  });

  $("#btn-import-json").addEventListener("click", async () => {
    try {
      const p = await call("import_profile_json", { jsonText: $("#set-profile-json").value });
      toast(`已导入 Profile: ${p.name}`);
      await refresh();
    } catch (err) {
      toast(err);
    }
  });

  $("#btn-save-engine").addEventListener("click", async () => {
    try {
      snapshot = await call("update_settings", {
        easytierPath: $("#set-et-path").value.trim(),
        syncIntervalSec: parseInt($("#set-interval").value, 10) || 10,
        dryRun: $("#set-dryrun").checked,
      });
      $("#settings-modal").classList.add("hidden");
      render();
      toast("引擎设置已保存");
    } catch (err) {
      toast(err);
    }
  });

  refresh();
  setInterval(refresh, 4000);
})();
