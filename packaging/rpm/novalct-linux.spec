Name:           novalct-linux
Version:        0.6.0
Release:        1%{?dist}
Summary:        Native Linux LED Display Controller Utility (NovaStar Mars 3G)
License:        MIT
URL:            https://github.com/novalct-linux/novalct

Requires:       mesa-libGL
Requires:       libX11
Requires:       libXcursor
Requires:       libXrandr
Requires:       libXinerama
Requires:       libXi
Requires:       libXxf86vm
Requires:       libwayland-client
Requires:       libwayland-cursor
Requires:       libwayland-egl
Requires:       libxkbcommon
Recommends:     libcap
Recommends:     systemd-udev

%description
Single native Go desktop GUI and headless CLI for NovaStar LED controllers
(MSD300, MCTRL300/600/4K, VX-series, A-series/MRV receiving cards).
Supports USB-Serial (FTDI/CP210x), Raw USB (0483:5720), LAN TCP/UDP,
Raw Ethernet L2 (AF_PACKET), and an offline MSD300 simulator.

%install
rm -rf %{buildroot}
install -Dm0755 %{_sourcedir}/novalct %{buildroot}%{_bindir}/novalct
install -Dm0644 %{_sourcedir}/60-novastar.rules %{buildroot}/usr/lib/udev/rules.d/60-novastar.rules
install -Dm0644 %{_sourcedir}/novalct-linux.desktop %{buildroot}%{_datadir}/applications/novalct-linux.desktop
install -Dm0644 %{_sourcedir}/novalct-linux.png %{buildroot}%{_datadir}/icons/hicolor/48x48/apps/novalct-linux.png

%post
if command -v setcap >/dev/null 2>&1; then
    setcap cap_net_raw+ep %{_bindir}/novalct || true
fi
if command -v udevadm >/dev/null 2>&1; then
    udevadm control --reload-rules || true
    udevadm trigger --subsystem-match=tty --subsystem-match=usb || true
fi

%postun
if command -v udevadm >/dev/null 2>&1; then
    udevadm control --reload-rules || true
fi

%files
%{_bindir}/novalct
/usr/lib/udev/rules.d/60-novastar.rules
%{_datadir}/applications/novalct-linux.desktop
%{_datadir}/icons/hicolor/48x48/apps/novalct-linux.png
