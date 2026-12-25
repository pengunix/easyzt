#!/usr/bin/env bash
set -euo pipefail

if [[ "${EUID}" -ne 0 ]]; then
    echo "Please run as root: sudo $0 [--purge]" >&2
    exit 1
fi

PURGE=0
if [[ "${1:-}" == "--purge" ]]; then
    PURGE=1
fi

echo "==> Stopping and disabling easyzt.service"
systemctl disable --now easyzt.service 2>/dev/null || true
rm -f /etc/systemd/system/easyzt.service
systemctl daemon-reload

echo "==> Removing installed binaries"
rm -f /usr/local/bin/easyzt-cli /usr/local/bin/easyzt-desktop

if [[ "${PURGE}" -eq 1 ]]; then
    echo "==> Purging /var/lib/easyzt"
    rm -rf /var/lib/easyzt
else
    echo "==> Kept state directory /var/lib/easyzt (pass --purge to remove)"
fi

echo "EasyZT uninstalled."
