#!/bin/sh
set -e

if ! getent group easyzt >/dev/null 2>&1; then
    groupadd --system easyzt 2>/dev/null || addgroup --system easyzt 2>/dev/null || true
fi

mkdir -p /var/lib/easyzt/instances
chown root:easyzt /var/lib/easyzt 2>/dev/null || true
chmod 0750 /var/lib/easyzt 2>/dev/null || true

if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
    systemctl daemon-reload || true
    systemctl enable easyzt.service >/dev/null 2>&1 || true
    systemctl restart easyzt.service >/dev/null 2>&1 || true
    i=0
    while [ "$i" -lt 20 ]; do
        if [ -f /var/lib/easyzt/authtoken.secret ]; then
            chown root:easyzt /var/lib/easyzt/authtoken.secret 2>/dev/null || true
            chmod 0640 /var/lib/easyzt/authtoken.secret 2>/dev/null || true
            break
        fi
        i=$((i + 1))
        sleep 0.2
    done
fi

if command -v gtk-update-icon-cache >/dev/null 2>&1; then
    gtk-update-icon-cache -q /usr/share/icons/hicolor 2>/dev/null || true
fi

echo "EasyZT installed and easyzt.service enabled."
echo "Run 'sudo usermod -aG easyzt \$USER && newgrp easyzt' for passwordless CLI access."
echo "Then connect:"
echo "  easyzt-cli set-controller http://<your-controller>:8080"
echo "  easyzt-cli join <16-hex-network-id>"
