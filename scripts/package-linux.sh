#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DIST="${ROOT}/dist"
TOOLS="${EASYZT_TOOLS_DIR:-/tmp/easyzt-tools}"
VERSION="1.0.0"

mkdir -p "${DIST}" "${TOOLS}"

# 1. Ensure binaries exist
if [[ ! -x "${ROOT}/desktop/target/release/easyzt-cli" || ! -x "${ROOT}/desktop/target/release/easyzt-desktop" ]]; then
    (cd "${ROOT}/desktop" && cargo build --release --workspace)
fi

# 2. Ensure nfpm exists
NFPM="${TOOLS}/nfpm"
if command -v nfpm >/dev/null 2>&1; then
    NFPM="$(command -v nfpm)"
elif [[ ! -x "${NFPM}" ]]; then
    GOBIN="${TOOLS}" go install github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.41.2
fi

# 3. Ensure appimagetool exists
APPIMAGETOOL="${TOOLS}/appimagetool"
if command -v appimagetool >/dev/null 2>&1; then
    APPIMAGETOOL="$(command -v appimagetool)"
elif [[ ! -x "${APPIMAGETOOL}" ]]; then
    curl -fL --retry 3 -o "${APPIMAGETOOL}" \
        "https://github.com/AppImage/appimagetool/releases/download/continuous/appimagetool-x86_64.AppImage"
    chmod +x "${APPIMAGETOOL}"
fi

# 4. Build .deb and .rpm
(
    cd "${ROOT}"
    "${NFPM}" package -f packaging/linux/nfpm.yaml -p deb -t "${DIST}/easyzt_${VERSION}_amd64.deb"
    "${NFPM}" package -f packaging/linux/nfpm.yaml -p rpm -t "${DIST}/easyzt-${VERSION}-1.x86_64.rpm"
)

# 5. Build .AppImage
APPDIR="/tmp/easyzt-appdir/EasyZT.AppDir"
rm -rf "/tmp/easyzt-appdir"
mkdir -p "${APPDIR}/usr/bin"
cp "${ROOT}/desktop/target/release/easyzt-desktop" "${APPDIR}/usr/bin/"
cp "${ROOT}/desktop/target/release/easyzt-cli" "${APPDIR}/usr/bin/"
chmod 0755 "${APPDIR}/usr/bin/easyzt-desktop" "${APPDIR}/usr/bin/easyzt-cli"

cat > "${APPDIR}/easyzt.desktop" <<'EOF'
[Desktop Entry]
Type=Application
Name=EasyZT
Comment=Self-hosted EasyTier mesh VPN client
Exec=AppRun
Icon=easyzt
Categories=Network;Utility;
Terminal=false
EOF

cp "${ROOT}/desktop/src-tauri/icons/128x128@2x.png" "${APPDIR}/easyzt.png"
ln -sf easyzt.png "${APPDIR}/.DirIcon"

cat > "${APPDIR}/AppRun" <<'EOF'
#!/bin/sh
HERE="$(dirname "$(readlink -f "$0")")"
if [ "${1:-}" = "cli" ]; then
    shift
    exec "${HERE}/usr/bin/easyzt-cli" "$@"
fi
exec "${HERE}/usr/bin/easyzt-desktop" "$@"
EOF
chmod 0755 "${APPDIR}/AppRun"

ARCH=x86_64 "${APPIMAGETOOL}" --appimage-extract-and-run "${APPDIR}" "${DIST}/EasyZT-${VERSION}-x86_64.AppImage"
chmod 0755 "${DIST}/EasyZT-${VERSION}-x86_64.AppImage"
rm -rf "/tmp/easyzt-appdir"

# 6. Generic tarball
STAGE="/tmp/easyzt-linux-tar"
rm -rf "${STAGE}"
mkdir -p "${STAGE}"
cp "${ROOT}/desktop/target/release/easyzt-cli" "${ROOT}/desktop/target/release/easyzt-desktop" "${STAGE}/"
cp "${ROOT}/packaging/systemd/easyzt.service" "${ROOT}/scripts/install-linux.sh" "${ROOT}/scripts/uninstall-linux.sh" "${STAGE}/"
cp "${ROOT}/README.md" "${ROOT}/LICENSE" "${STAGE}/"
chmod +x "${STAGE}/"*.sh
tar -czf "${DIST}/easyzt-linux-amd64.tar.gz" -C "${STAGE}" .
rm -rf "${STAGE}"

echo "Linux packages built under ${DIST}:"
ls -lh "${DIST}"
