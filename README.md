<div align="center">

<img src="packaging/desktop/novalct-linux.png" width="72" height="72" alt="NovaLCT Linux logo" />

# NovaLCT Linux

**Native Linux LED wall controller studio for NovaStar Mars 3G hardware**
Single Go binary · Desktop GUI (Wayland / X11, EN / RU) · Headless CLI · Fullscreen TestTool · REST & WebSocket API

[![CI](https://img.shields.io/github/actions/workflow/status/FirTeg/NovaLCT-Linux-Native/ci.yml?branch=main&style=flat&label=CI)](https://github.com/FirTeg/NovaLCT-Linux-Native/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/FirTeg/NovaLCT-Linux-Native?style=flat&color=2b8ae2)](https://github.com/FirTeg/NovaLCT-Linux-Native/releases)
[![Go](https://img.shields.io/badge/Go-1.24%2B-00ADD8?style=flat&logo=go&logoColor=white)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Linux-Wayland%20%7C%20X11-1b1f28?style=flat&logo=linux&logoColor=white)](#installation)
[![Packages](https://img.shields.io/badge/Packages-.deb%20%7C%20.rpm%20%7C%20Arch-2ebd76?style=flat)](https://github.com/FirTeg/NovaLCT-Linux-Native/releases)
[![License](https://img.shields.io/github/license/FirTeg/NovaLCT-Linux-Native?style=flat&color=6e788a)](LICENSE)

**English** · [Русский](README.ru.md)

</div>

<br />

<p align="center">
  <img src="docs/screenshots/overview-en.png" alt="NovaLCT Linux — Hardware Overview" width="100%" />
</p>

---

## Why NovaLCT Linux?

- **100% Native Linux:** Pure Go implementation of the NovaStar **Mars 3G** protocol — no Wine, no Windows VMs, no `libusb` C wrappers.
- **One Binary, Three Workflows:** Desktop GUI (Fyne v2), headless CLI for servers and SSH automation, and a local HTTP/WebSocket API (`:19180`).
- **Real Hardware Verified:** Tested live against a physical **NovaStar MSD300** over USB-Serial (`/dev/ttyUSB0`, Silicon Labs CP210x, `115200 8N1`) with ~9 ms round-trip latency and rootless udev rules.
- **Built-in Demo Simulator:** Try every screen, topology route, test pattern, calibration workflow, and API call offline using `demo://msd300`.

## Interface Preview

| Screen Topology (RU) | Live Control & TestTool (EN) |
| :---: | :---: |
| <img src="docs/screenshots/topology-ru.png" alt="Screen Connection Topology" /> | <img src="docs/screenshots/control-en.png" alt="Screen Control & Test Patterns" /> |

<details>
<summary><strong>More screenshots (Monitoring &amp; Diagnostics)</strong></summary>
<br />
<img src="docs/screenshots/monitoring-ru.png" alt="Monitoring and Diagnostics" width="100%" />
</details>

## Capabilities

| Area | Features |
| :--- | :--- |
| **Transports** | USB-Serial (`termios` `115200 8N1` — FTDI, CP210x), Raw USB BOT (`usbfs` `0483:5720`), LAN (`UDP :3800` + `TCP :5200`), Raw Ethernet L2 (`AF_PACKET` with `cap_net_raw`), Built-in `demo://msd300` simulator |
| **Display Setup** | Interactive vector LED wall topology editor (8 snake routes, port bounding boxes, Master/Slave redundancy, `.scr` files), `.rcfgx`/`.rcfg` readback & flashing, DVI windowing, 256-byte VESA EDID 1.3 + CEA-861 generator |
| **Driver ICs & Timing** | Embedded pure-Go `goja` ES5 runtime for NovaStar `ChipLib/*.js` drivers & current gain calculation, JSON5 `.nrf` cabinet profile parser/flasher, Smart Setting wizard, visual 16-bit Gamma LUT & OE pulse editor |
| **Live Control & Color** | Real-time global/RGB brightness & gamma, Normal / Freeze / Blackout, hardware self-tests, pixel calibration & bright/dark seam correction with live heatmap, 3×3 CIE 1931 color gamut matrices, ICC v2/v4, `.cube` 3D LUT baking, Demura |
| **Diagnostics & System** | 9-rail voltage/temp/humidity/flat-cable/BER telemetry with alert thresholds & webhooks, MFN300 multifunction card relays & RTC sync, autonomous brightness schedules, `DataPackage` XML/ZIP firmware flasher with `ModelID` safety interlock & `Dry-Run`, Mars 3G wire debugger, native Wayland/X11 fullscreen **TestTool** |

## Transport & Hardware Support

| Transport / Controller | Protocol Implementation | Status |
| :--- | :--- | :--- |
| **MSD300 / MCTRL300** (USB-Serial CP210x / FTDI) | Serial `115200 8N1` (`termios`) | Verified on real hardware |
| **MSD600 / MCTRL600 / MCTRL660** | Serial `115200 8N1` (`termios`) | Implemented (Mars 3G) |
| **NovaPro HD / VX4S / VX6S** | Raw USB BOT (`0483:5720` `usbfs`) | Implemented (needs field report) |
| **VX-series / MCTRL660 Pro / H-series** | LAN (`UDP :3800` + `TCP :5200`) | Implemented (needs field report) |
| **Direct Receiving Cards (A5s / A8s / A10s / MRV)** | Raw Ethernet L2 (`AF_PACKET`) | Implemented (needs field report) |
| **Offline Simulator** (`demo://msd300`) | Built-in MSD300 + 4× RV cards + MFN300 | Verified (CI & unit tests) |

Have another NovaStar controller? Open a [Hardware Report](https://github.com/FirTeg/NovaLCT-Linux-Native/issues/new?template=hardware_report.md) with `novalct info -v` output.

## Installation

Download native packages (includes `/usr/bin/novalct`, desktop launcher, and rootless `udev` rules for USB/Serial controllers) from [**Releases**](https://github.com/FirTeg/NovaLCT-Linux-Native/releases):

#### Arch Linux / CachyOS / Manjaro
```bash
sudo pacman -U ./novalct-linux-0.6.0-1-x86_64.pkg.tar.zst
```

#### Ubuntu / Debian
```bash
sudo apt install ./novalct-linux_0.6.0_amd64.deb
```

#### Fedora
```bash
sudo dnf install ./novalct-linux-0.6.0-1.x86_64.rpm
```

> After installing for the first time, replug your USB controller (or reload udev rules with `sudo udevadm control --reload-rules && sudo udevadm trigger`) so `/dev/ttyUSB*` is accessible without `sudo`.

### Build from Source

Requires **Go 1.24+** and standard OpenGL / X11 / Wayland development headers for Fyne:

```bash
git clone https://github.com/FirTeg/NovaLCT-Linux-Native.git
cd NovaLCT-Linux-Native
make build      # builds bin/novalct
make test       # runs all unit, integration, and GUI tests
make packages   # builds .deb, .rpm, and .pkg.tar.zst in dist/
```

## Quick Start

### Desktop GUI & Fullscreen TestTool

```bash
novalct                            # launch GUI (auto-detects system locale: EN or RU)
novalct gui --lang en              # force English (or --lang ru)
novalct gui --demo                 # launch connected to the built-in MSD300 simulator
novalct testtool --fullscreen      # native Wayland/X11 fullscreen alignment & test generator
```

### Headless CLI (works over SSH without X11/Wayland)

```bash
novalct scan                                           # discover Serial, USB, LAN, and Demo targets
novalct info -t serial:///dev/ttyUSB0 -v               # query controller + verbose TX/RX hex trace
novalct info --demo                                    # test against built-in MSD300 simulator
novalct brightness -t serial:///dev/ttyUSB0 --set 180  # set screen brightness (0..255)
novalct mode -t serial:///dev/ttyUSB0 --blackout       # blackout / --freeze / --normal
novalct save -t serial:///dev/ttyUSB0                  # solidify settings to non-volatile Flash
novalct serve --addr 127.0.0.1:19180                   # start local REST + WebSocket API
```

### Local REST & WebSocket API

Start with `novalct serve` (or toggle **API** in the GUI top bar). See the complete [REST & WebSocket API Reference](docs/API.md) (37 endpoints + `/ws/events`):

```bash
curl http://127.0.0.1:19180/api/v1/health
curl -X POST http://127.0.0.1:19180/api/v1/screen/brightness -d '{"global":200,"save":false}'
curl -X POST http://127.0.0.1:19180/api/v1/screen/mode -d '{"mode":"blackout"}'
```

Live telemetry and Mars 3G wire traces stream on `ws://127.0.0.1:19180/ws/events`.

## Uninstall

- **Arch / CachyOS:** `sudo pacman -Rns novalct-linux`
- **Ubuntu / Debian:** `sudo apt remove --purge novalct-linux`
- **Fedora:** `sudo dnf remove novalct-linux`
- **User GUI preferences (optional):** `rm -rf ~/.config/fyne/org.novalct.linux ~/.config/fyne/org.novalct.linux.testtool`

## Disclaimer & License

This is an independent open-source community implementation of the Mars 3G control protocol for Linux and is not affiliated with or endorsed by Xi'an NovaStar Tech Co., Ltd.

Licensed under the [MIT License](LICENSE).
