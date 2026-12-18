<div align="center">

<img src="packaging/desktop/novalct-linux.png" width="72" height="72" alt="NovaLCT Linux logo" />

# NovaLCT Linux

**Нативная Linux-студия управления LED-экранами NovaStar (протокол Mars 3G)**
Единый Go-бинарник · Десктопный GUI (Wayland / X11, RU / EN) · Headless CLI · Полноэкранный TestTool · REST и WebSocket API

[![CI](https://img.shields.io/github/actions/workflow/status/FirTeg/NovaLCT-Linux-Native/ci.yml?branch=main&style=flat&label=CI)](https://github.com/FirTeg/NovaLCT-Linux-Native/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/FirTeg/NovaLCT-Linux-Native?style=flat&color=2b8ae2)](https://github.com/FirTeg/NovaLCT-Linux-Native/releases)
[![Go](https://img.shields.io/badge/Go-1.24%2B-00ADD8?style=flat&logo=go&logoColor=white)](https://go.dev/)
[![Platform](https://img.shields.io/badge/Linux-Wayland%20%7C%20X11-1b1f28?style=flat&logo=linux&logoColor=white)](#установка)
[![Packages](https://img.shields.io/badge/Packages-.deb%20%7C%20.rpm%20%7C%20Arch-2ebd76?style=flat)](https://github.com/FirTeg/NovaLCT-Linux-Native/releases)
[![License](https://img.shields.io/github/license/FirTeg/NovaLCT-Linux-Native?style=flat&color=6e788a)](LICENSE)

[English](README.md) · **Русский**

</div>

<br />

<p align="center">
  <img src="docs/screenshots/topology-ru.png" alt="NovaLCT Linux — Схема подключения экрана" width="100%" />
</p>

---

## Особенности

- **100% нативный Linux:** чистая реализация протокола **Mars 3G** на Go — без Wine, виртуальных машин и внешних обёрток `libusb`.
- **Один бинарник — три режима работы:** десктопный GUI (Fyne v2, русский и английский языки), консольный CLI для SSH и скриптов, а также локальный HTTP/WebSocket API (`:19180`).
- **Проверено на реальном железе:** протестировано на физическом контроллере **NovaStar MSD300** по USB-Serial (`/dev/ttyUSB0`, Silicon Labs CP210x, `115200 8N1`, отклик ~9 мс) без `root` благодаря udev-правилам.
- **Встроенный симулятор:** можно проверить все экраны, маршруты кабелей, калибровку и API офлайн через `demo://msd300`.

## Скриншоты интерфейса

| Мониторинг и диагностика (RU) | Обзор оборудования (EN) |
| :---: | :---: |
| <img src="docs/screenshots/monitoring-ru.png" alt="Мониторинг и диагностика" /> | <img src="docs/screenshots/overview-en.png" alt="Обзор оборудования" /> |

<details>
<summary><strong>Ещё скриншоты (Экран и тест-паттерны)</strong></summary>
<br />
<img src="docs/screenshots/control-en.png" alt="Управление экраном и тесты" width="100%" />
</details>

## Возможности

| Раздел | Функционал |
| :--- | :--- |
| **Подключение** | USB-Serial (`termios` `115200 8N1` — FTDI, CP210x), Raw USB BOT (`usbfs` `0483:5720`), LAN (`UDP :3800` + `TCP :5200`), Raw Ethernet L2 (`AF_PACKET`, `cap_net_raw`), встроенный симулятор `demo://msd300` |
| **Настройка экрана** | Интерактивный редактор схемы LED-стены (8 маршрутов, зоны портов, резервирование Master/Slave, `.scr`), чтение/редактирование/запись `.rcfgx`/`.rcfg`, настройки DVI, генератор и прошивка 256-байтных VESA EDID 1.3 + CEA-861 |
| **Драйверы IC и тайминги** | Встроенный JS-движок `goja` для `ChipLib/*.js` и расчёта усиления тока, парсер и запись JSON5-профилей `.nrf`, мастер Smart Setting, визуальный редактор 16-битной Gamma LUT и таблиц импульсов OE |
| **Управление и цвет** | Яркость, поканальное усиление RGB и гамма в реальном времени, режимы Норма / Стоп-кадр / Затемнение (Blackout), аппаратные тесты, попиксельная калибровка и коррекция стыков (тепловая карта), матрица охвата 3×3 (CIE 1931), ICC v2/v4, запекание `.cube` 3D LUT, Demura |
| **Диагностика и система** | Телеметрия 9 линий питания, температуры, влажности, целостности шлейфов и BER с порогами и Webhook, карта MFN300 (8 реле, RTC, датчики), автономное расписание яркости, прошивка `DataPackage` (XML/ZIP) с блокировкой по `ModelID` и `Dry-Run`, отладчик пакетов Mars 3G, нативный полноэкранный **TestTool** |

## Поддержка оборудования

| Контроллер / Транспорт | Протокол | Статус |
| :--- | :--- | :--- |
| **MSD300 / MCTRL300** (USB-Serial CP210x / FTDI) | Serial `115200 8N1` (`termios`) | Проверено на реальном железе |
| **MSD600 / MCTRL600 / MCTRL660** | Serial `115200 8N1` (`termios`) | Реализовано (Mars 3G) |
| **NovaPro HD / VX4S / VX6S** | Raw USB BOT (`0483:5720` `usbfs`) | Реализовано (ждут отзывов) |
| **VX-серия / MCTRL660 Pro / H-серия** | LAN (`UDP :3800` + `TCP :5200`) | Реализовано (ждут отзывов) |
| **Приёмные карты напрямую (A5s / A8s / A10s / MRV)** | Raw Ethernet L2 (`AF_PACKET`) | Реализовано (ждут отзывов) |
| **Встроенный симулятор** (`demo://msd300`) | MSD300 + 4 приёмные карты + MFN300 | Проверено тестами |

Если проверил работу на другом контроллере NovaStar — создай [отчёт совместимости](https://github.com/FirTeg/NovaLCT-Linux-Native/issues/new?template=hardware_report.md) с выводом `novalct info -v`.

## Установка

Готовые пакеты (содержат `/usr/bin/novalct`, ярлык в меню приложений и правила `udev` для работы без `sudo`) доступны в разделе [**Releases**](https://github.com/FirTeg/NovaLCT-Linux-Native/releases):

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

> После первой установки переподключи USB-кабель контроллера (или выполни `sudo udevadm control --reload-rules && sudo udevadm trigger`), чтобы `/dev/ttyUSB*` открывался без прав `root`.

### Сборка из исходников

Требуется **Go 1.24+** и заголовки OpenGL / X11 / Wayland для Fyne:

```bash
git clone https://github.com/FirTeg/NovaLCT-Linux-Native.git
cd NovaLCT-Linux-Native
make build      # сборка bin/novalct
make test       # запуск всех unit-, integration- и GUI-тестов
make packages   # сборка .deb, .rpm и .pkg.tar.zst в dist/
```

## Быстрый старт

### Десктопный GUI и TestTool

```bash
novalct                            # запуск GUI (язык определяется по локали системы)
novalct gui --lang ru              # принудительно русский (или --lang en)
novalct gui --demo                 # запуск со встроенным симулятором MSD300
novalct testtool --fullscreen      # полноэкранный генератор тест-паттернов (Wayland/X11)
```

### Консольный CLI (работает по SSH без X11/Wayland)

```bash
novalct scan                                           # поиск Serial, USB, LAN и Demo устройств
novalct info -t serial:///dev/ttyUSB0 -v               # опрос контроллера + сырой TX/RX дамп
novalct info --demo                                    # проверка на симуляторе MSD300
novalct brightness -t serial:///dev/ttyUSB0 --set 180  # установить яркость (0..255)
novalct mode -t serial:///dev/ttyUSB0 --blackout       # затемнение / --freeze / --normal
novalct save -t serial:///dev/ttyUSB0                  # сохранить параметры во Flash
novalct serve --addr 127.0.0.1:19180                   # запустить локальный HTTP + WebSocket API
```

### Локальный REST и WebSocket API

Запуск через `novalct serve` или кнопку **API** в верхней панели GUI. Полный список всех 37 эндпоинтов и событий `/ws/events` — в [документации API](docs/API.md):

```bash
curl http://127.0.0.1:19180/api/v1/health
curl -X POST http://127.0.0.1:19180/api/v1/screen/brightness -d '{"global":200,"save":false}'
curl -X POST http://127.0.0.1:19180/api/v1/screen/mode -d '{"mode":"blackout"}'
```

Телеметрия и трассировка пакетов Mars 3G транслируются в реальном времени на `ws://127.0.0.1:19180/ws/events`.

## Удаление

- **Arch / CachyOS:** `sudo pacman -Rns novalct-linux`
- **Ubuntu / Debian:** `sudo apt remove --purge novalct-linux`
- **Fedora:** `sudo dnf remove novalct-linux`
- **Настройки GUI (опционально):** `rm -rf ~/.config/fyne/org.novalct.linux ~/.config/fyne/org.novalct.linux.testtool`

## Отказ от ответственности и лицензия

Независимая открытая реализация протокола Mars 3G для Linux; проект не связан с Xi'an NovaStar Tech Co., Ltd.

Распространяется под лицензией [MIT](LICENSE).
