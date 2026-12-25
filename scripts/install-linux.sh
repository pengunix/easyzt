#!/usr/bin/env bash
set -euo pipefail

if [[ "${EUID}" -ne 0 ]]; then
    echo "Please run as root: sudo $0" >&2
    exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"

find_bin() {
    local name="$1"
    for candidate in \
        "${SCRIPT_DIR}/${name}" \
        "${ROOT_DIR}/${name}" \
        "${ROOT_DIR}/desktop/target/release/${name}" \
        "${ROOT_DIR}/desktop/target/debug/${name}"; do
        if [[ -x "${candidate}" ]]; then
            echo "${candidate}"
            return 0
        fi
    done
    return 1
}

CLI_SRC="$(find_bin easyzt-cli || true)"
if [[ -z "${CLI_SRC}" ]]; then
    echo "Error: easyzt-cli binary not found. Build it first or run from a release tarball." >&2
    exit 1
fi

echo "==> Creating 'easyzt' group (if needed)"
getent group easyzt >/dev/null 2>&1 || groupadd --system easyzt
if [[ -n "${SUDO_USER:-}" && "${SUDO_USER}" != "root" ]]; then
    usermod -aG easyzt "${SUDO_USER}" || true
    echo "    Added ${SUDO_USER} to group 'easyzt' (re-login or run 'newgrp easyzt' for passwordless CLI)."
fi

echo "==> Installing easyzt-cli to /usr/local/bin/easyzt-cli"
install -m 0755 "${CLI_SRC}" /usr/local/bin/easyzt-cli

DESKTOP_SRC="$(find_bin easyzt-desktop || true)"
if [[ -n "${DESKTOP_SRC}" ]]; then
    echo "==> Installing easyzt-desktop to /usr/local/bin/easyzt-desktop"
    install -m 0755 "${DESKTOP_SRC}" /usr/local/bin/easyzt-desktop
fi

ET_SRC="$(find_bin easytier-core || true)"
if [[ -n "${ET_SRC}" && ! -x /usr/local/bin/easytier-core ]]; then
    echo "==> Installing easytier-core to /usr/local/bin/easytier-core"
    install -m 0755 "${ET_SRC}" /usr/local/bin/easytier-core
elif [[ -x /opt/easytier/easytier-core ]]; then
    echo "==> Found existing /opt/easytier/easytier-core"
elif command -v easytier-core >/dev/null 2>&1; then
    echo "==> Found existing easytier-core at $(command -v easytier-core)"
else
    echo "Warning: easytier-core not found yet. Install it to /usr/local/bin/easytier-core or /opt/easytier/easytier-core." >&2
fi

echo "==> Preparing /var/lib/easyzt state directory"
mkdir -p /var/lib/easyzt/instances
chown root:easyzt /var/lib/easyzt
chmod 0750 /var/lib/easyzt

UNIT_SRC="${SCRIPT_DIR}/easyzt.service"
if [[ ! -f "${UNIT_SRC}" ]]; then
    UNIT_SRC="${ROOT_DIR}/packaging/systemd/easyzt.service"
fi
echo "==> Installing systemd unit /etc/systemd/system/easyzt.service"
install -m 0644 "${UNIT_SRC}" /etc/systemd/system/easyzt.service

systemctl daemon-reload
systemctl enable --now easyzt.service

echo "==> Waiting for daemon authtoken..."
for _ in $(seq 1 20); do
    if [[ -f /var/lib/easyzt/authtoken.secret ]]; then
        chown root:easyzt /var/lib/easyzt/authtoken.secret
        chmod 0640 /var/lib/easyzt/authtoken.secret
        break
    fi
    sleep 0.25
done

echo ""
echo "EasyZT daemon installed and running!"
/usr/local/bin/easyzt-cli --data-dir /var/lib/easyzt info || true
echo ""
echo "Quick usage (ZeroTier-style):"
echo "  easyzt-cli set-controller http://<your-controller>:8080"
echo "  easyzt-cli join <16-hex-network-id>"
echo "  easyzt-cli listnetworks"
echo "  easyzt-cli logs <16-hex-network-id>"
