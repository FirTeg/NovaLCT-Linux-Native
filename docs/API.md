# REST & WebSocket API Reference

NovaLCT Linux embeds a lightweight HTTP REST + RFC 6455 WebSocket server for external automation, Bitfocus Companion, Node-RED, Home Assistant, and monitoring dashboards.

## Starting the Server

- **Headless CLI:**
  ```bash
  novalct serve -t serial:///dev/ttyUSB0 --addr 127.0.0.1:19180
  novalct serve --demo --addr 127.0.0.1:19180
  ```
- **Desktop GUI:** Click **API Off** in the top utility bar to start/stop on `127.0.0.1:19180`.

## Conventions

- **Base URL:** `http://127.0.0.1:19180`
- **Content-Type:** `application/json` (4 MiB max request body)
- **Success response:** `{"ok": true, ...}` (`200 OK`)
- **Error response:** `{"ok": false, "error": "..."}` (`400` bad input, `404` not found, `405` wrong method, `502` Mars 3G hardware/timeout error, `503` no controller connected)
- **Target addressing (`port`, `card`):**
  - On `POST` JSON payloads, omitting `port` / `card` targets **all receiving cards** (`0xFF` / `0xFFFF` broadcast).
  - On `GET` query parameters (`?port=0&card=0`), omitted values default to `0`.

## Security Notice

The server binds to **`127.0.0.1:19180`** (loopback only) by default and sets `Access-Control-Allow-Origin: *` for local dashboards. Endpoints such as `/api/v1/firmware/inspect` and `/api/v1/nrf/*` read local file paths, and write endpoints directly modify connected LED hardware. **Do not bind to `0.0.0.0` on untrusted networks** without placing an authenticating reverse proxy (TLS + token/Basic auth) in front of it.

---

## Endpoints

### System & Discovery

| Method | Path | Description |
| :--- | :--- | :--- |
| `GET` | `/api/v1/health` | Service status, version, connection state, active endpoint URI |
| `GET` | `/api/v1/scan` | Discover Serial, USB BOT, LAN, Ethernet L2, and Demo controllers |
| `GET` | `/api/v1/device/info` | Probe sending card identity/DVI/sensors + all connected receiving cards |
| `GET` | `/api/v1/monitor` | Live sender + receiving card telemetry snapshot with UTC timestamp |

```bash
curl http://127.0.0.1:19180/api/v1/health
curl http://127.0.0.1:19180/api/v1/scan
curl http://127.0.0.1:19180/api/v1/device/info
```

---

### Live Screen Control

| Method | Path | Description |
| :--- | :--- | :--- |
| `POST` | `/api/v1/screen/brightness` | Set global brightness (`0..255`) and optional RGB/VRed gains |
| `POST` | `/api/v1/screen/gamma` | Set gamma value (`1.0..4.0`) across all cards |
| `POST` | `/api/v1/screen/mode` | Switch display state: `normal`, `blackout`, or `freeze` |
| `POST` | `/api/v1/screen/test` | Enable hardware self-test pattern (`normal`, `red`, `green`, `blue`, `white`, `hline`, `vline`, `incline`, `gray`, `age`) |
| `POST` | `/api/v1/screen/save` | Solidify parameters to non-volatile Flash (optional `sender`, `scanner`, `port`, `card` booleans/ints) |

```bash
# Set global brightness to 200 (broadcast)
curl -X POST http://127.0.0.1:19180/api/v1/screen/brightness \
  -H "Content-Type: application/json" \
  -d '{"global": 200, "save": false}'

# Set per-channel RGB gain on Port 0, Card 1
curl -X POST http://127.0.0.1:19180/api/v1/screen/brightness \
  -H "Content-Type: application/json" \
  -d '{"port": 0, "card": 1, "global": 220, "red": 255, "green": 248, "blue": 240}'

# Blackout / Freeze / Normal
curl -X POST http://127.0.0.1:19180/api/v1/screen/mode \
  -H "Content-Type: application/json" \
  -d '{"mode": "blackout"}'

# Save sending card only (safe when 0 receiving cards are attached)
curl -X POST http://127.0.0.1:19180/api/v1/screen/save \
  -H "Content-Type: application/json" \
  -d '{"sender": true, "scanner": false}'
```

---

### Screen Topology, DVI, EDID & RCFGX

| Method | Path | Description |
| :--- | :--- | :--- |
| `GET` | `/api/v1/screen/topology` | Read cabinet coordinates, port areas, and redundancy flags |
| `POST` / `PUT` | `/api/v1/screen/topology` | Write `{"topology": {...}, "save": false}` (broadcasts `topology_updated` WS event) |
| `GET` | `/api/v1/sender/dvi` | Read sending card DVI input resolution, offsets, source, rotation, 18-bit+ flag |
| `POST` / `PUT` | `/api/v1/sender/dvi` | Apply `{"dvi": {...}, "save": false}` |
| `GET` | `/api/v1/sender/edid` | Read 256-byte EDID (`edid` parsed fields + `raw_b64`) |
| `POST` / `PUT` | `/api/v1/sender/edid` | Write raw `{"raw_b64": "...", "save": true}` or generate via `{"width": 1920, "height": 1080, "refresh_hz": 60, "monitor_name": "LED WALL", "save": true}` |
| `GET` | `/api/v1/rcfgx/readback?port=0&card=0` | Read 512-byte receiving card config + `param_block_b64` |
| `POST` | `/api/v1/rcfgx/send` | Send `{"port": 0, "card": 0, "config": {...}, "save": false}` |

---

### Peripherals (MFN300) & Schedules

| Method | Path | Description |
| :--- | :--- | :--- |
| `GET` | `/api/v1/funccard/status?port=0&card=0` | Read MFN300 relays, temperature, humidity, voltage, ambient lux, RTC |
| `POST` | `/api/v1/funccard/relays` | Toggle single channel (`channel`, `on`), `all`, `mode` (`manual`/`auto`), `delay_sec`, or `sync_time: true` |
| `GET` / `POST` / `PUT` | `/api/v1/funccard/schedule?port=0&card=0` | Read or write 8-channel daily relay open/close schedules |
| `GET` / `POST` / `PUT` | `/api/v1/brightness/schedule` | Read or write sending card autonomous brightness schedule (`0x0A000000`) |

```bash
# Turn on MFN300 relay channel 0 and sync RTC clock
curl -X POST http://127.0.0.1:19180/api/v1/funccard/relays \
  -H "Content-Type: application/json" \
  -d '{"port": 0, "card": 0, "channel": 0, "on": true, "sync_time": true}'
```

---

### Diagnostics & Alerts

| Method | Path | Description |
| :--- | :--- | :--- |
| `GET` | `/api/v1/diagnostics/cards` | Extended 82-byte diagnostics per card (9 voltage rails, flat cable, smoke, BER) + evaluates alerts |
| `GET` | `/api/v1/diagnostics/ber` | Read BER enable state and error counters across all cards |
| `POST` | `/api/v1/diagnostics/ber` | Control BER detection: `{"action": "enable"|"disable"|"clear", "port": 0, "card": 0}` |
| `GET` | `/api/v1/diagnostics/alerts` | Return current alert thresholds, active alarms, and alarm history |
| `POST` / `PUT` | `/api/v1/diagnostics/alerts/config` | Update `AlertConfig` (`max_temp_c`, `min_volt_v`, `max_volt_v`, `max_ber`, `webhook_url`, etc.) |

---

### Driver ICs (ChipLib), NRF, Smart Set & Gamma/OE

| Method | Path | Description |
| :--- | :--- | :--- |
| `GET` | `/api/v1/chiplib?q=ICND` | Search loaded NovaStar JS driver ICs |
| `GET` | `/api/v1/chiplib/info?name=ICND2153P` | Inspect full driver IC properties, registers, and gain table |
| `POST` | `/api/v1/chiplib/gain` | Execute `updateRegisterByGain()` in Goja ES5 runtime (`name`, `r_gain`, `g_gain`, `b_gain`) |
| `GET` | `/api/v1/nrf` | List discovered `.nrf` cabinet profiles |
| `POST` | `/api/v1/nrf/inspect` | Parse an `.nrf` profile at `{"path": "..."}` |
| `POST` | `/api/v1/nrf/apply` | Convert and send `.nrf` to hardware (`path`, `chip_id`, `port`, `card`, `save`) |
| `POST` | `/api/v1/gamma/lut` | Generate and write 1536-byte 16-bit RGB Gamma LUT (`params`, `port`, `card`, `save`) |
| `POST` | `/api/v1/oe/table` | Generate and write OE pulse timing table (`params`, `port`, `card`, `save`) |
| `POST` | `/api/v1/smartset/apply` | Apply Smart Setting module configuration (`config`, `port`, `card`, `save`) |

---

### Calibration, Color Management, Demura & Firmware

| Method | Path | Description |
| :--- | :--- | :--- |
| `GET` / `POST` | `/api/v1/calibration/mode` | Read (`?port=0&card=0`) or set pixel calibration mode (`off`, `luminance`, `chromaticity`, `full`, `seam`) |
| `POST` | `/api/v1/calibration/seam` | Compute and upload cabinet edge / module seam correction (`seam`, `save_target`: `""`/`"spi"`/`"iic"`/`"both"`) |
| `POST` | `/api/v1/calibration/flash` | Flash control: `{"action": "reload"|"erase", "target": "spi"|"iic"|"seam"}` |
| `GET` / `POST` | `/api/v1/color/matrix` | Read or apply 3×3 gamut matrix (pass explicit `matrix`, or `src_gamut`, `dst_gamut`, `saturation`, `kelvin`, `enable`, `save`) |
| `GET` / `POST` | `/api/v1/demura` | Read Demura status or write 3×2048-byte low-gray uniformity tables (`config`, `save`) |
| `POST` | `/api/v1/firmware/inspect` | Inspect a `DataPackage` XML or ZIP manifest (`{"path": "..."}`) |

---

## WebSocket Event Stream (`/ws/events`)

Connect with any RFC 6455 WebSocket client to `ws://127.0.0.1:19180/ws/events`. The server responds to client Ping (`0x09`) frames with Pong (`0x0A`) and pushes UTF-8 JSON frames:

```json
{
  "type": "telemetry",
  "timestamp": "2026-12-04T12:00:00.123456Z",
  "data": {
    "endpoint": "serial:///dev/ttyUSB0",
    "sender": { "...": "..." },
    "scanners": [ ]
  }
}
```

### Event Types

| `type` | Trigger | Payload (`data`) |
| :--- | :--- | :--- |
| `connected` | Immediately after handshake | `service`, `version` (top-level keys) |
| `telemetry` | Every 2 seconds while connected | `endpoint`, `sender`, `scanners` |
| `alarm` | Alert threshold breached | `mars.AlertEvent` (`severity`, `source`, `code`, `message`) |
| `trace` | Raw Mars 3G packet (when started from GUI) | `direction` (`TX`/`RX`), `hex` |
| `topology_updated` | After `POST/PUT /api/v1/screen/topology` | `mars.ScreenTopology` |
| `funccard_updated` | After `POST /api/v1/funccard/relays` | `mars.FunctionCardInfo` |

### Quick Test with `websocat`

```bash
websocat ws://127.0.0.1:19180/ws/events
```
