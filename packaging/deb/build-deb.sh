#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
VERSION="${VERSION:-0.6.0}"
ARCH="${DEB_ARCH:-amd64}"
BIN="${ROOT_DIR}/bin/novalct"
OUT_DIR="${ROOT_DIR}/dist"
STAGE="${OUT_DIR}/deb-stage"

if [[ ! -x "${BIN}" ]]; then
  echo "Binary ${BIN} not found; run 'make build' first." >&2
  exit 1
fi

rm -rf "${STAGE}"
mkdir -p "${STAGE}/DEBIAN" \
  "${STAGE}/usr/bin" \
  "${STAGE}/usr/lib/udev/rules.d" \
  "${STAGE}/usr/share/applications" \
  "${STAGE}/usr/share/icons/hicolor/scalable/apps"

install -m 0755 "${BIN}" "${STAGE}/usr/bin/novalct"
install -m 0644 "${ROOT_DIR}/packaging/udev/60-novastar.rules" "${STAGE}/usr/lib/udev/rules.d/60-novastar.rules"
install -m 0644 "${ROOT_DIR}/packaging/desktop/novalct-linux.desktop" "${STAGE}/usr/share/applications/novalct-linux.desktop"
mkdir -p "${STAGE}/usr/share/icons/hicolor/48x48/apps"
install -m 0644 "${ROOT_DIR}/packaging/desktop/novalct-linux.png" "${STAGE}/usr/share/icons/hicolor/48x48/apps/novalct-linux.png"

cat > "${STAGE}/DEBIAN/control" <<EOF
Package: novalct-linux
Version: ${VERSION}
Section: utils
Priority: optional
Architecture: ${ARCH}
Maintainer: NovaLCT Linux Contributors <novalct-linux@localhost>
Depends: libc6, libgl1, libx11-6, libxcursor1, libxrandr2, libxinerama1, libxi6, libxxf86vm1, libwayland-client0, libwayland-cursor0, libwayland-egl1, libxkbcommon0
Recommends: libcap2-bin, udev
Description: Native Linux LED Display Controller Utility (NovaStar Mars 3G)
 Single native Go desktop GUI and headless CLI for NovaStar LED controllers
 (MSD300, MCTRL300/600/4K, VX-series, A-series/MRV receiving cards).
 Supports USB-Serial (FTDI/CP210x), Raw USB (0483:5720), LAN TCP/UDP,
 Raw Ethernet L2 (AF_PACKET), and an offline MSD300 simulator.
EOF

cat > "${STAGE}/DEBIAN/postinst" <<'EOF'
#!/bin/sh
set -e
if command -v setcap >/dev/null 2>&1; then
  setcap cap_net_raw+ep /usr/bin/novalct || true
fi
if command -v udevadm >/dev/null 2>&1; then
  udevadm control --reload-rules || true
  udevadm trigger --subsystem-match=tty --subsystem-match=usb || true
fi
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database -q /usr/share/applications || true
fi
EOF
chmod 0755 "${STAGE}/DEBIAN/postinst"

cat > "${STAGE}/DEBIAN/postrm" <<'EOF'
#!/bin/sh
set -e
if command -v udevadm >/dev/null 2>&1; then
  udevadm control --reload-rules || true
fi
EOF
chmod 0755 "${STAGE}/DEBIAN/postrm"

mkdir -p "${OUT_DIR}"
OUT_DEB="${OUT_DIR}/novalct-linux_${VERSION}_${ARCH}.deb"
dpkg-deb --build --root-owner-group "${STAGE}" "${OUT_DEB}"
rm -rf "${STAGE}"
echo "Built Ubuntu/Debian package: ${OUT_DEB}"
