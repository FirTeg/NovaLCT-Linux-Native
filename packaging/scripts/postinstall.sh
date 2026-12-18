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
