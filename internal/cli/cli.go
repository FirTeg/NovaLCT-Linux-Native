package cli

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/novalct-linux/novalct/pkg/mars"
	"github.com/novalct-linux/novalct/pkg/transport"
)

var Version = "0.6.0"

// Run executes CLI subcommands. Returns exit code.
func Run(args []string) int {
	if len(args) == 0 {
		printUsage()
		return 0
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "-h", "--help", "help":
		printUsage()
		return 0
	case "version", "-V", "--version":
		fmt.Printf("novalct-linux %s (Full Native Linux Mars 3G Studio — GUI + CLI + API + ChipLib + Calibration)\n", Version)
		fmt.Println("Transports: Serial (MSD300/FTDI/CP210x 115200 8N1), USB BOT (0483:5720), LAN (UDP :3800 + TCP :5200), Raw Ethernet L2 (AF_PACKET), Demo MSD300 Simulator")
		return 0
	case "scan":
		return cmdScan(rest)
	case "info":
		return cmdInfo(rest)
	case "screen", "topology":
		return cmdScreen(rest)
	case "dvi":
		return cmdDVI(rest)
	case "edid":
		return cmdEDID(rest)
	case "brightness", "bright":
		return cmdBrightness(rest)
	case "gamma":
		return cmdGamma(rest)
	case "mode":
		return cmdMode(rest)
	case "test":
		return cmdTest(rest)
	case "monitor", "mon":
		return cmdMonitor(rest)
	case "funccard", "mfn300", "fc":
		return cmdFuncCard(rest)
	case "schedule", "sched":
		return cmdSchedule(rest)
	case "diag", "diagnostics":
		return cmdDiag(rest)
	case "firmware", "fw":
		return cmdFirmware(rest)
	case "chiplib", "chip":
		return cmdChipLib(rest)
	case "nrf":
		return cmdNRF(rest)
	case "gamma-lut", "gammalut":
		return cmdGammaLUT(rest)
	case "oe", "oetable":
		return cmdOE(rest)
	case "smartset", "smart":
		return cmdSmartSet(rest)
	case "calib", "calibration", "seam":
		return cmdCalib(rest)
	case "color", "gamut", "icc":
		return cmdColor(rest)
	case "demura":
		return cmdDemura(rest)
	case "save":
		return cmdSave(rest)
	case "reg":
		return cmdReg(rest)
	case "rcfgx":
		return cmdRcfgxFull(rest)
	case "serve", "api":
		return cmdServe(rest)
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %q\n\n", cmd)
		printUsage()
		return 2
	}
}

func printUsage() {
	fmt.Printf(`NovaLCT Linux (%s) — Complete Native Go LED Controller Studio (GUI + CLI + API)

Usage:
  novalct                                Launch native Desktop GUI
  novalct gui [flags]                    Launch native Desktop GUI (optional --target / --demo)
  novalct testtool [flags]               Launch native fullscreen LED TestTool pattern generator
  novalct <command> [flags] [args]       Run headless CLI command (no X11/Wayland needed)

Commands:
  scan        Discover Serial (MSD300/FTDI/CP210x), Raw USB (0483:5720), LAN (:3800), and L2 NICs
  info        Probe Sending Card (ModelID/SN/DVI/Temp) and all connected Receiving Cards
  screen      Read, generate, or send LED Screen Topology (cabinets, ports, snake routing, redundancy)
  dvi         Read or configure Sending Card DVI input geometry, video source, mirror & 18-bit gamma
  edid        Read, generate, inspect, or write 256-byte VESA EDID on the Sending Card
  rcfgx       Inspect, readback (export), or send .rcfgx / .rcfg configs to Receiving Cards
  chiplib     List/inspect 157+ NovaStar JS Driver ICs & run gain/reset scripts via pure-Go goja VM
  nrf         List, inspect, or apply NovaStar JSON5 .nrf receiving-card chip profiles
  smartset    5-step Smart Setting (enter/exit probe mode, build & flash RunLine + Gamma + OE)
  gamma-lut   Read or synthesize & flash custom 1536-byte 16-bit RGB Gamma LUTs (0x05000000)
  oe          Read or synthesize & flash 512B/1024B OE pulse-width tables (0x06000000 / 0x11000000)
  calib       Pixel calibration (0x07000000), Bright/Dark Line Seam Correction & SPI/IIC Flash ops
  color       3x3 Color Gamut Management (sRGB/P3/Rec.2020/ICC v2-v4), ColorData XML & .cube 3D LUT
  demura      Demura / low-grayscale uniformity LUTs (Coef_R/G/B 0x21/22/23000000 + 0x13000000)
  brightness  Set Global/RGB brightness (0..255 or 0%%..100%%)
  gamma       Set Gamma value (1.0..4.0)
  mode        Switch Screen Control mode: normal | blackout | freeze
  test        Set hardware Test Pattern: off | red | green | blue | white | hline | vline | diag | gray | age
  monitor     Read live telemetry (Temp, Voltage, Humidity, Smoke, Fans, BER) with optional --watch
  funccard    Control MFN300 Multifunction Card (8 relays, daily schedules, power mode, Lux, RTC sync)
  schedule    Configure Sending Card hardware autonomous brightness schedule (0x0A000000)
  diag        Extended diagnostics: BER start/read/clear, 9-rail voltages, flat-cable & threshold alerts
  firmware    Inspect & flash NovaStar DataPackage XML / ZIP (FPGA/MCU) with ModelID safety interlock
  save        Solidify Sender and/or Receiving Card settings to non-volatile Flash
  reg         Low-level Mars 3G register read/write (hex dump)
  serve       Start local XCenter-compatible HTTP REST + WebSocket API daemon (:19180)
  version     Show version and supported transports

Common Target Flags:
  -t, --target URI    serial:///dev/ttyUSB0 | usb://0483:5720 | tcp://IP:5200 | eth://enp3s0 | demo://msd300
  --demo              Use built-in MSD300 + 4x Receiving Cards + MFN300 wire simulator
  -v, --trace         Print raw Mars 3G TX/RX hex frames to stderr
  --json              Emit machine-readable JSON output

Examples:
  novalct calib seam --demo --w 64 --h 64 --top 1.08 --bottom 0.95 --mod-h-gain 1.03 --save spi
  novalct color gamut --demo --src srgb --dst native --sat 1.05 --temp 6500 --apply --save
  novalct demura generate --demo --low-boost 1.12 --comp 4 --apply --save
  novalct gui --demo
`, Version)
}

type connFlags struct {
	target     string
	demo       bool
	trace      bool
	jsonOut    bool
	senderAddr int
	portAddr   int
	scanAddr   int
	timeoutMs  int
}

func bindConnFlags(fs *flag.FlagSet, cf *connFlags) {
	fs.StringVar(&cf.target, "target", "", "Target URI (/dev/ttyUSB0, tcp://ip:5200, usb://0483:5720, eth://eth0, demo://msd300)")
	fs.StringVar(&cf.target, "t", "", "Shorthand for --target")
	fs.BoolVar(&cf.demo, "demo", false, "Connect to built-in MSD300 wire-level simulator")
	fs.BoolVar(&cf.trace, "trace", false, "Print raw TX/RX Mars 3G hex frames")
	fs.BoolVar(&cf.trace, "v", false, "Shorthand for --trace")
	fs.BoolVar(&cf.jsonOut, "json", false, "Output JSON")
	fs.IntVar(&cf.senderAddr, "sender", 0, "Sender card address (default 0)")
	fs.IntVar(&cf.portAddr, "port", int(mars.BroadcastPortAddr), "Ethernet port index (255 = broadcast all ports)")
	fs.IntVar(&cf.scanAddr, "card", int(mars.BroadcastScannerAddr), "Receiving card index (65535 = broadcast all cards)")
	fs.IntVar(&cf.timeoutMs, "timeout", 1200, "RPC timeout in milliseconds")
}

func openClient(cf *connFlags) (*mars.Client, transport.Endpoint, error) {
	uri := cf.target
	if cf.demo {
		uri = "demo://msd300"
	} else if uri == "" {
		// Auto-select first likely NovaStar hardware device if available
		ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
		defer cancel()
		eps := transport.DiscoverAll(ctx, transport.DiscoverOptions{LANTimeout: 600 * time.Millisecond})
		for _, ep := range eps {
			if ep.NovaLikely {
				uri = ep.URI
				break
			}
		}
		if uri == "" {
			return nil, transport.Endpoint{}, fmt.Errorf("no NovaStar controller detected (specify -t /dev/ttyUSB0, -t tcp://IP:5200, or --demo)")
		}
	}

	rwc, ep, err := transport.OpenURI(uri)
	if err != nil {
		return nil, ep, err
	}

	opts := []mars.ClientOption{
		mars.WithTimeout(time.Duration(cf.timeoutMs) * time.Millisecond),
	}
	if cf.trace {
		opts = append(opts, mars.WithTrace(func(ev mars.TraceEvent) {
			fmt.Fprintf(os.Stderr, "[%s] %s (%dB) % X\n", ev.Timestamp.Format("15:04:05.000"), ev.Direction, len(ev.Raw), ev.Raw)
		}))
	}
	return mars.NewClient(rwc, opts...), ep, nil
}

// reorderFlags allows flags to appear before OR after positional arguments (GNU-style).
func reorderFlags(fs *flag.FlagSet, args []string) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			if !strings.Contains(a, "=") {
				name := strings.TrimLeft(a, "-")
				if f := fs.Lookup(name); f != nil {
					if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
						if i+1 < len(args) {
							i++
							flags = append(flags, args[i])
						}
					}
				}
			}
		} else {
			pos = append(pos, a)
		}
	}
	return append(flags, pos...)
}

func cmdScan(args []string) int {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	includeL2 := fs.Bool("l2", false, "Include physical Ethernet interfaces for raw L2 mode")
	jsonOut := fs.Bool("json", false, "Output JSON")
	lanMs := fs.Int("lan-timeout", 1000, "LAN UDP discovery wait in ms")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*lanMs+500)*time.Millisecond)
	defer cancel()

	eps := transport.DiscoverAll(ctx, transport.DiscoverOptions{
		IncludeDemo:       true,
		IncludeEthernetL2: *includeL2,
		LANTimeout:        time.Duration(*lanMs) * time.Millisecond,
	})

	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(eps)
		return 0
	}

	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "TYPE\tURI\tNOVASTAR\tDESCRIPTION")
	for _, ep := range eps {
		mark := ""
		if ep.NovaLikely {
			mark = "YES"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", strings.ToUpper(string(ep.Kind)), ep.URI, mark, ep.Description)
	}
	_ = tw.Flush()
	return 0
}

func cmdInfo(args []string) int {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	maxCards := fs.Int("max-cards", 16, "Max receiving cards to probe per port")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return 2
	}

	client, ep, err := openClient(&cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	defer client.Close()

	ctx := context.Background()
	sender, err := client.ProbeSender(ctx, byte(cf.senderAddr))
	if err != nil {
		fmt.Fprintf(os.Stderr, "ProbeSender failed on %s: %v\n", ep.URI, err)
		return 1
	}
	scanners := client.DiscoverScanners(ctx, byte(cf.senderAddr), sender.PortCount, uint16(*maxCards))

	if cf.jsonOut {
		out := map[string]any{
			"endpoint": ep,
			"sender":   sender,
			"scanners": scanners,
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(out)
		return 0
	}

	fmt.Printf("Connection : %s\n", ep.DisplayName())
	fmt.Printf("Sender     : %s (ModelID 0x%04X, Company 0x%04X)\n", sender.ModelName, sender.ModelID, sender.CompanyID)
	fmt.Printf("Serial Num : %s  | Protocol: 0x%04X | MaxPayload: %d B | BootMode: %v\n",
		sender.SerialNumber, sender.ProtocolVer, sender.MaxPayload, sender.BootMode)
	dviStr := "NO SIGNAL"
	if sender.DVISignal {
		dviStr = fmt.Sprintf("ACTIVE %dx%d @ %.2f Hz", sender.DVIWidth, sender.DVIHeight, sender.DVIFieldRateHz)
	}
	tempStr := "N/A"
	if sender.TempValid {
		tempStr = fmt.Sprintf("%.1f °C", sender.TemperatureC)
	}
	humStr := "N/A"
	if sender.HumidityValid {
		humStr = fmt.Sprintf("%.1f%%", sender.HumidityPct)
	}
	rtcStr := ""
	if sender.RTC != "" {
		rtcStr = " | RTC: " + sender.RTC
	}
	fmt.Printf("DVI Input  : %s  | Temp: %s | Humidity: %s | PortLinkMask: 0x%02X%s\n\n",
		dviStr, tempStr, humStr, sender.PortLinkMask, rtcStr)

	if len(scanners) == 0 {
		fmt.Println("No receiving cards responded.")
		return 0
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "PORT\tCARD\tMODEL\tFPGA\tSIZE\tBRIGHT\tGAMMA\tMODE\tTEST\tTEMP\tVOLT")
	for _, sc := range scanners {
		tStr, vStr := "N/A", "N/A"
		if sc.Monitor.TempValid {
			tStr = fmt.Sprintf("%.1f°C", sc.Monitor.TemperatureC)
		}
		if sc.Monitor.VoltageValid {
			vStr = fmt.Sprintf("%.2fV", sc.Monitor.VoltageV)
		}
		fmt.Fprintf(tw, "%d\t%d\t%s\t%s\t%dx%d\t%d (%d%%)\t%.1f\t%s\t%s\t%s\t%s\n",
			sc.PortAddr, sc.ScanBoardAddr, sc.ModelName, sc.FPGAGoldenVer,
			sc.Width, sc.Height,
			sc.Brightness.Global, int(sc.Brightness.Global)*100/255,
			sc.Gamma, sc.ControlMode, sc.TestMode,
			tStr, vStr)
	}
	_ = tw.Flush()
	return 0
}

func cmdBrightness(args []string) int {
	fs := flag.NewFlagSet("brightness", flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	rVal := fs.Int("r", -1, "Red gain (0..255)")
	gVal := fs.Int("g", -1, "Green gain (0..255)")
	bVal := fs.Int("b", -1, "Blue gain (0..255)")
	vrVal := fs.Int("vr", -1, "Virtual Red gain (0..255)")
	doSave := fs.Bool("save", false, "Save to receiving card SPI flash after applying")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "Usage: novalct brightness [flags] <0..255 | 0%..100%>")
		return 2
	}

	level, err := parseBrightnessArg(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 2
	}

	client, _, err := openClient(&cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	defer client.Close()

	ctx := context.Background()
	if *rVal >= 0 || *gVal >= 0 || *bVal >= 0 || *vrVal >= 0 {
		bi := mars.BrightnessInfo{Global: level, Red: 255, Green: 255, Blue: 255, VRed: 255}
		if *rVal >= 0 {
			bi.Red = clampByte(*rVal)
		}
		if *gVal >= 0 {
			bi.Green = clampByte(*gVal)
		}
		if *bVal >= 0 {
			bi.Blue = clampByte(*bVal)
		}
		if *vrVal >= 0 {
			bi.VRed = clampByte(*vrVal)
		}
		err = client.SetBrightness(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), bi)
	} else {
		err = client.SetGlobalBrightness(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), level)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "SetBrightness failed: %v\n", err)
		return 1
	}
	fmt.Printf("Brightness set to %d/255 (%d%%)\n", level, int(level)*100/255)

	if *doSave {
		if err := client.SaveScannerParams(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr)); err != nil {
			fmt.Fprintf(os.Stderr, "SaveScannerParams failed: %v\n", err)
			return 1
		}
		fmt.Println("Saved to receiving card flash.")
	}
	return 0
}

func cmdGamma(args []string) int {
	fs := flag.NewFlagSet("gamma", flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	doSave := fs.Bool("save", false, "Save to flash after applying")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "Usage: novalct gamma [flags] <1.0..4.0>")
		return 2
	}
	g, err := strconv.ParseFloat(fs.Arg(0), 64)
	if err != nil || g < 1.0 || g > 4.0 {
		fmt.Fprintf(os.Stderr, "Invalid gamma %q (expected 1.0..4.0)\n", fs.Arg(0))
		return 2
	}

	client, _, err := openClient(&cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	defer client.Close()

	ctx := context.Background()
	if err := client.SetGamma(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), g); err != nil {
		fmt.Fprintf(os.Stderr, "SetGamma failed: %v\n", err)
		return 1
	}
	fmt.Printf("Gamma set to %.1f\n", g)
	if *doSave {
		if err := client.SaveScannerParams(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr)); err != nil {
			fmt.Fprintf(os.Stderr, "Save failed: %v\n", err)
			return 1
		}
		fmt.Println("Saved to receiving card flash.")
	}
	return 0
}

func cmdMode(args []string) int {
	fs := flag.NewFlagSet("mode", flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "Usage: novalct mode [flags] <normal|blackout|freeze>")
		return 2
	}

	var mode mars.ControlMode
	switch strings.ToLower(fs.Arg(0)) {
	case "normal", "on", "live":
		mode = mars.ControlNormal
	case "blackout", "black", "kill", "off":
		mode = mars.ControlBlackout
	case "freeze", "lock", "pause":
		mode = mars.ControlFreeze
	default:
		fmt.Fprintf(os.Stderr, "Unknown mode %q (valid: normal, blackout, freeze)\n", fs.Arg(0))
		return 2
	}

	client, _, err := openClient(&cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	defer client.Close()

	if err := client.SetControlMode(context.Background(), byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), mode); err != nil {
		fmt.Fprintf(os.Stderr, "SetControlMode failed: %v\n", err)
		return 1
	}
	fmt.Printf("Screen control mode set to: %s\n", mode)
	return 0
}

func cmdTest(args []string) int {
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "Usage: novalct test [flags] <off|red|green|blue|white|hline|vline|diag|gray|age>")
		return 2
	}
	tm, err := mars.ParseTestMode(strings.ToLower(fs.Arg(0)))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 2
	}

	client, _, err := openClient(&cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	defer client.Close()

	if err := client.SetTestMode(context.Background(), byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), tm); err != nil {
		fmt.Fprintf(os.Stderr, "SetTestMode failed: %v\n", err)
		return 1
	}
	fmt.Printf("Test pattern set to: %s\n", tm)
	return 0
}

func cmdMonitor(args []string) int {
	fs := flag.NewFlagSet("monitor", flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	watch := fs.Bool("watch", false, "Continuously poll telemetry")
	interval := fs.Duration("interval", 2*time.Second, "Polling interval in --watch mode")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return 2
	}

	client, ep, err := openClient(&cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	defer client.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pollOnce := func() error {
		sender, err := client.ProbeSender(ctx, byte(cf.senderAddr))
		if err != nil {
			return err
		}
		scanners := client.DiscoverScanners(ctx, byte(cf.senderAddr), sender.PortCount, 16)
		if cf.jsonOut {
			enc := json.NewEncoder(os.Stdout)
			_ = enc.Encode(map[string]any{
				"timestamp": time.Now().Format(time.RFC3339),
				"sender":    sender,
				"scanners":  scanners,
			})
			return nil
		}
		if *watch {
			fmt.Print("\033[H\033[2J")
		}
		senderTemp := "N/A"
		if sender.TempValid {
			senderTemp = fmt.Sprintf("%.1f°C", sender.TemperatureC)
		}
		fmt.Printf("[%s] %s — %s | DVI: %v (%dx%d@%.1fHz) | Sender Temp: %s\n\n",
			time.Now().Format("15:04:05"), ep.URI, sender.ModelName,
			sender.DVISignal, sender.DVIWidth, sender.DVIHeight, sender.DVIFieldRateHz, senderTemp)
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "PORT\tCARD\tMODEL\tTEMP\tVOLT\tHUMIDITY\tSMOKE\tFANS\tBER")
		for _, sc := range scanners {
			smoke := "OK"
			if sc.Monitor.SmokeAlarm {
				smoke = "ALARM!"
			}
			tStr, vStr, hStr := "N/A", "N/A", "N/A"
			if sc.Monitor.TempValid {
				tStr = fmt.Sprintf("%.1f°C", sc.Monitor.TemperatureC)
			}
			if sc.Monitor.VoltageValid {
				vStr = fmt.Sprintf("%.2fV", sc.Monitor.VoltageV)
			}
			if sc.Monitor.HumidityValid {
				hStr = fmt.Sprintf("%.1f%%", sc.Monitor.HumidityPct)
			}
			fmt.Fprintf(tw, "%d\t%d\t%s\t%s\t%s\t%s\t%s\t%v\t%d\n",
				sc.PortAddr, sc.ScanBoardAddr, sc.ModelName,
				tStr, vStr, hStr,
				smoke, sc.Monitor.FanSpeeds, sc.Monitor.BERCount)
		}
		_ = tw.Flush()
		return nil
	}

	if err := pollOnce(); err != nil {
		fmt.Fprintf(os.Stderr, "Monitor error: %v\n", err)
		return 1
	}
	if !*watch {
		return 0
	}

	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return 0
		case <-ticker.C:
			if err := pollOnce(); err != nil {
				fmt.Fprintf(os.Stderr, "Monitor error: %v\n", err)
			}
		}
	}
}

func cmdSave(args []string) int {
	fs := flag.NewFlagSet("save", flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	saveSender := fs.Bool("sender-flash", true, "Save sending card parameters")
	saveScanner := fs.Bool("scanner-flash", true, "Save receiving card parameters to SPI flash")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return 2
	}

	client, _, err := openClient(&cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	defer client.Close()

	ctx := context.Background()
	if *saveSender {
		if err := client.SaveSenderParams(ctx, byte(cf.senderAddr)); err != nil {
			fmt.Fprintf(os.Stderr, "SaveSenderParams failed: %v\n", err)
			return 1
		}
		fmt.Println("Sender parameters saved to flash.")
	}
	if *saveScanner {
		if err := client.SaveScannerParams(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr)); err != nil {
			fmt.Fprintf(os.Stderr, "SaveScannerParams failed: %v\n", err)
			return 1
		}
		fmt.Println("Receiving card parameters saved to SPI flash.")
	}
	return 0
}

func cmdReg(args []string) int {
	fs := flag.NewFlagSet("reg", flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return 2
	}
	if fs.NArg() < 4 {
		fmt.Fprintln(os.Stderr, "Usage:")
		fmt.Fprintln(os.Stderr, "  novalct reg [flags] read  <sender|scanner|func> <0xADDR> <LEN>")
		fmt.Fprintln(os.Stderr, "  novalct reg [flags] write <sender|scanner|func> <0xADDR> <HEXBYTES>")
		return 2
	}

	action := strings.ToLower(fs.Arg(0))
	dev, err := parseDeviceType(fs.Arg(1))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 2
	}
	addr, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(fs.Arg(2)), "0x"), 16, 32)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Invalid hex address %q: %v\n", fs.Arg(2), err)
		return 2
	}

	client, _, err := openClient(&cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	defer client.Close()

	// Default port/card to 0 for Sender or raw Scanner reads when not explicitly overridden
	port := byte(cf.portAddr)
	card := uint16(cf.scanAddr)
	if dev == mars.DeviceSender || (action == "read" && dev == mars.DeviceScanner) {
		if port == mars.BroadcastPortAddr {
			port = 0
		}
		if card == mars.BroadcastScannerAddr {
			card = 0
		}
	}

	ctx := context.Background()
	switch action {
	case "read":
		length, err := strconv.ParseUint(fs.Arg(3), 0, 32)
		if err != nil || length == 0 {
			fmt.Fprintf(os.Stderr, "Invalid length %q\n", fs.Arg(3))
			return 2
		}
		data, err := client.ReadReg(ctx, byte(cf.senderAddr), dev, port, card, uint32(addr), uint32(length))
		if err != nil {
			fmt.Fprintf(os.Stderr, "ReadReg failed: %v\n", err)
			return 1
		}
		fmt.Printf("READ %s addr=0x%08X (%d bytes):\n%s", dev, addr, len(data), hex.Dump(data))
		return 0

	case "write":
		cleanHex := strings.ReplaceAll(strings.TrimPrefix(strings.ToLower(fs.Arg(3)), "0x"), " ", "")
		payload, err := hex.DecodeString(cleanHex)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Invalid hex payload %q: %v\n", fs.Arg(3), err)
			return 2
		}
		if err := client.WriteReg(ctx, byte(cf.senderAddr), dev, port, card, uint32(addr), payload); err != nil {
			fmt.Fprintf(os.Stderr, "WriteReg failed: %v\n", err)
			return 1
		}
		fmt.Printf("WROTE %d bytes to %s addr=0x%08X: % X\n", len(payload), dev, addr, payload)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown reg action %q (use read or write)\n", action)
		return 2
	}
}

func parseBrightnessArg(s string) (byte, error) {
	if strings.HasSuffix(s, "%") {
		pct, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		if err != nil || pct < 0 || pct > 100 {
			return 0, fmt.Errorf("invalid brightness percentage %q", s)
		}
		return byte(pct*255.0/100.0 + 0.5), nil
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 || v > 255 {
		return 0, fmt.Errorf("invalid brightness %q (expected 0..255 or 0%%..100%%)", s)
	}
	return byte(v), nil
}

func parseDeviceType(s string) (mars.DeviceType, error) {
	switch strings.ToLower(s) {
	case "sender", "0":
		return mars.DeviceSender, nil
	case "scanner", "receiver", "rv", "1":
		return mars.DeviceScanner, nil
	case "func", "function", "2":
		return mars.DeviceFunctionCard, nil
	case "dist", "distributor", "3":
		return mars.DeviceDistributor, nil
	default:
		return 0, fmt.Errorf("unknown device type %q (valid: sender, scanner, func, dist)", s)
	}
}

func (cf *connFlags) unicastPortCard() (byte, uint16) {
	port, card := byte(cf.portAddr), uint16(cf.scanAddr)
	if port == mars.BroadcastPortAddr {
		port = 0
	}
	if card == mars.BroadcastScannerAddr {
		card = 0
	}
	return port, card
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func clampByte(v int) byte {
	return byte(min(max(v, 0), 255))
}
