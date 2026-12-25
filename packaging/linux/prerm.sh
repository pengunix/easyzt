#!/bin/sh
set -e

if [ "$1" = "remove" ] || [ "$1" = "0" ]; then
    if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
        systemctl stop easyzt.service >/dev/null 2>&1 || true
        systemctl disable easyzt.service >/dev/null 2>&1 || true
    fi
fi
