package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/novalct-linux/novalct/pkg/mars"
)

// cmdFuncCard manages NovaStar MFN300 multifunction cards (DeviceFunctionCard = 0x02):
// relays, power schedules, sensors, ambient lux, and RTC time sync.
func cmdFuncCard(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage: novalct funccard <subcommand> [flags] [args]

Subcommands:
  info                                    Probe MFN300 sensors, relays, power mode, RTC & Lux
  relay <0..7> <on|off>                   Switch a single power relay channel
  all <on|off>                            Switch all 8 power relays ON or OFF
  mode <manual|auto> [--delay N]          Set Manual or Scheduled power mode + step delay (sec)
  schedule read                           Read all 8 daily relay schedules
  schedule set <0..7> <HH:MM> <HH:MM>     Set Open/Close daily schedule for relay channel
  sync-time                               Sync host system clock to MFN300 RTC`)
		return 0
	}

	sub := strings.ToLower(args[0])
	rest := args[1:]

	fs := flag.NewFlagSet("funccard "+sub, flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	delaySec := fs.Int("delay", 2, "Relay sequential step delay in seconds (for mode)")
	if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
		return 2
	}

	// Default port/card for function card to 0 when not specified
	port := byte(cf.portAddr)
	card := uint16(cf.scanAddr)
	if port == mars.BroadcastPortAddr {
		port = 0
	}
	if card == mars.BroadcastScannerAddr {
		card = 0
	}

	client, _, err := openClient(&cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	defer client.Close()
	ctx := context.Background()

	switch sub {
	case "info", "status":
		fc, err := client.ProbeFunctionCard(ctx, byte(cf.senderAddr), port, card)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ProbeFunctionCard failed: %v\n", err)
			return 1
		}
		if cf.jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(fc)
			return 0
		}
		fmt.Printf("Function Card : %s (ModelID 0x%04X, Company 0x%04X, FPGA %s)\n",
			fc.ModelName, fc.ModelID, fc.CompanyID, fc.GoldenFPGA)
		tStr, hStr, vStr := "N/A", "N/A", "N/A"
		if fc.TempValid {
			tStr = fmt.Sprintf("%.1f °C", fc.TemperatureC)
		}
		if fc.HumidityValid {
			hStr = fmt.Sprintf("%.1f%%", fc.HumidityPct)
		}
		if fc.VoltageValid {
			vStr = fmt.Sprintf("%.2f V", fc.VoltageV)
		}
		fmt.Printf("Telemetry     : Temp %s | Humidity %s | Voltage %s | ExtLux %d lx | Audio %d kHz\n",
			tStr, hStr, vStr, fc.ExtLux, fc.AudioFreq)
		fmt.Printf("Power Config  : Mode=%s | StepDelay=%ds | RTC=%s\n\n", fc.PowerModeName, fc.StepDelaySec, fc.RTCTime)
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "CHANNEL\tSTATE\tDAILY SCHEDULE (OPEN - CLOSE)")
		for i := 0; i < 8; i++ {
			st := "OFF"
			if fc.Relays[i] {
				st = "ON"
			}
			fmt.Fprintf(tw, "Relay %d\t%s\t%s\n", i, st, fc.Schedules[i])
		}
		_ = tw.Flush()
		return 0

	case "relay":
		if fs.NArg() < 2 {
			fmt.Fprintln(os.Stderr, "Usage: novalct funccard relay [flags] <0..7> <on|off>")
			return 2
		}
		ch, err := strconv.Atoi(fs.Arg(0))
		if err != nil || ch < 0 || ch > 7 {
			fmt.Fprintf(os.Stderr, "Invalid relay channel %q (expected 0..7)\n", fs.Arg(0))
			return 2
		}
		on, err := parseOnOff(fs.Arg(1))
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 2
		}
		if err := client.SetRelayChannel(ctx, byte(cf.senderAddr), port, card, ch, on); err != nil {
			fmt.Fprintf(os.Stderr, "SetRelayChannel failed: %v\n", err)
			return 1
		}
		fmt.Printf("MFN300 Relay %d -> %s\n", ch, strings.ToUpper(fs.Arg(1)))
		return 0

	case "all":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct funccard all [flags] <on|off>")
			return 2
		}
		on, err := parseOnOff(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 2
		}
		if err := client.SetAllRelays(ctx, byte(cf.senderAddr), port, card, on); err != nil {
			fmt.Fprintf(os.Stderr, "SetAllRelays failed: %v\n", err)
			return 1
		}
		fmt.Printf("MFN300 All 8 Relays -> %s\n", strings.ToUpper(fs.Arg(0)))
		return 0

	case "mode":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct funccard mode [flags] <manual|auto> [--delay N]")
			return 2
		}
		mode := mars.PowerModeManual
		switch strings.ToLower(fs.Arg(0)) {
		case "manual", "0":
			mode = mars.PowerModeManual
		case "auto", "schedule", "1":
			mode = mars.PowerModeAuto
		default:
			fmt.Fprintf(os.Stderr, "Unknown power mode %q (valid: manual, auto)\n", fs.Arg(0))
			return 2
		}
		if err := client.SetPowerModeAndDelay(ctx, byte(cf.senderAddr), port, card, mode, clampByte(*delaySec)); err != nil {
			fmt.Fprintf(os.Stderr, "SetPowerModeAndDelay failed: %v\n", err)
			return 1
		}
		fmt.Printf("MFN300 Power Mode=%s, StepDelay=%ds\n", mode, *delaySec)
		return 0

	case "schedule":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct funccard schedule [flags] <read | set <0..7> <HH:MM> <HH:MM>>")
			return 2
		}
		act := strings.ToLower(fs.Arg(0))
		sched, err := client.ReadPowerSchedules(ctx, byte(cf.senderAddr), port, card)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ReadPowerSchedules failed: %v\n", err)
			return 1
		}
		if act == "read" {
			if cf.jsonOut {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				_ = enc.Encode(sched)
				return 0
			}
			for i, s := range sched {
				fmt.Printf("Relay %d: %s\n", i, s)
			}
			return 0
		}
		if act == "set" {
			if fs.NArg() < 4 {
				fmt.Fprintln(os.Stderr, "Usage: novalct funccard schedule set [flags] <0..7> <HH:MM> <HH:MM>")
				return 2
			}
			ch, err := strconv.Atoi(fs.Arg(1))
			if err != nil || ch < 0 || ch > 7 {
				fmt.Fprintf(os.Stderr, "Invalid channel %q\n", fs.Arg(1))
				return 2
			}
			oh, om, err := parseHHMM(fs.Arg(2))
			if err != nil {
				fmt.Fprintf(os.Stderr, "Invalid open time: %v\n", err)
				return 2
			}
			chh, cmm, err := parseHHMM(fs.Arg(3))
			if err != nil {
				fmt.Fprintf(os.Stderr, "Invalid close time: %v\n", err)
				return 2
			}
			sched[ch] = mars.RelaySchedule{
				Channel:     ch,
				OpenHour:    oh,
				OpenMinute:  om,
				CloseHour:   chh,
				CloseMinute: cmm,
			}
			if err := client.WritePowerSchedules(ctx, byte(cf.senderAddr), port, card, sched); err != nil {
				fmt.Fprintf(os.Stderr, "WritePowerSchedules failed: %v\n", err)
				return 1
			}
			fmt.Printf("Relay %d schedule updated: %s\n", ch, sched[ch])
			return 0
		}
		fmt.Fprintf(os.Stderr, "Unknown schedule action %q\n", act)
		return 2

	case "sync-time", "rtc":
		now := time.Now()
		if err := client.SyncFunctionCardTime(ctx, byte(cf.senderAddr), port, card, now); err != nil {
			fmt.Fprintf(os.Stderr, "SyncFunctionCardTime failed: %v\n", err)
			return 1
		}
		fmt.Printf("Synced MFN300 RTC to host time: %s\n", now.Format("2006-01-02 15:04:05"))
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown funccard subcommand: %q\n", sub)
		return 2
	}
}

// cmdSchedule manages the sending card's hardware autonomous brightness schedule (0x0A000000).
func cmdSchedule(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage: novalct schedule <subcommand> [flags] [args]

Subcommands:
  read                                        Read hardware brightness mode, Lux & timed entries
  mode <manual|schedule|auto|smart> [--save]  Switch brightness adjustment mode
  set <HH:MM=VAL,...> [--mode schedule] [--save]
                                              Write timed brightness points (VAL = 0..255 or 0%..100%)

Example:
  novalct schedule set --demo --mode schedule --save 07:00=70%,12:00=100%,21:00=40%`)
		return 0
	}

	sub := strings.ToLower(args[0])
	rest := args[1:]

	fs := flag.NewFlagSet("schedule "+sub, flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	modeStr := fs.String("mode", "schedule", "Brightness mode for 'set' (manual|schedule|auto|smart)")
	doSave := fs.Bool("save", false, "Save sender parameters to flash")
	if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
		return 2
	}

	client, _, err := openClient(&cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	defer client.Close()
	ctx := context.Background()

	switch sub {
	case "read", "show":
		bs, err := client.ReadBrightnessSchedule(ctx, byte(cf.senderAddr))
		if err != nil {
			fmt.Fprintf(os.Stderr, "ReadBrightnessSchedule failed: %v\n", err)
			return 1
		}
		if cf.jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(bs)
			return 0
		}
		fmt.Printf("Brightness Mode : %s | EnableGamma=%v | EnableGain=%v | Sender Ambient Lux=%d lx\n\n",
			bs.ModeName, bs.EnableGamma, bs.EnableGain, bs.EnvLux)
		if len(bs.Entries) == 0 {
			fmt.Println("No timed schedule entries stored.")
			return 0
		}
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "#\tTIME\tGLOBAL\tPCT\tR/G/B/VR")
		for i, e := range bs.Entries {
			fmt.Fprintf(tw, "%d\t%02d:%02d\t%d\t%d%%\t%d/%d/%d/%d\n",
				i, e.Hour, e.Minute, e.Global, int(e.Global)*100/255, e.Red, e.Green, e.Blue, e.VRed)
		}
		_ = tw.Flush()
		return 0

	case "mode":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct schedule mode [flags] <manual|schedule|auto|smart>")
			return 2
		}
		m, err := mars.ParseBrightAdjustMode(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 2
		}
		bs, err := client.ReadBrightnessSchedule(ctx, byte(cf.senderAddr))
		if err != nil {
			bs = &mars.BrightnessSchedule{EnableGamma: true, EnableGain: true}
		}
		bs.Mode = m
		if err := client.WriteBrightnessSchedule(ctx, byte(cf.senderAddr), bs, *doSave); err != nil {
			fmt.Fprintf(os.Stderr, "WriteBrightnessSchedule failed: %v\n", err)
			return 1
		}
		fmt.Printf("Hardware brightness mode set to: %s (saved=%v)\n", m, *doSave)
		return 0

	case "set":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct schedule set [flags] <HH:MM=VAL,...>")
			return 2
		}
		m, err := mars.ParseBrightAdjustMode(*modeStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 2
		}
		var entries []mars.BrightnessScheduleEntry
		for _, tok := range strings.Split(fs.Arg(0), ",") {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				continue
			}
			kv := strings.SplitN(tok, "=", 2)
			if len(kv) != 2 {
				fmt.Fprintf(os.Stderr, "Invalid entry %q (expected HH:MM=VAL)\n", tok)
				return 2
			}
			hh, mm, err := parseHHMM(kv[0])
			if err != nil {
				fmt.Fprintf(os.Stderr, "Invalid time in %q: %v\n", tok, err)
				return 2
			}
			lvl, err := parseBrightnessArg(kv[1])
			if err != nil {
				fmt.Fprintf(os.Stderr, "Invalid brightness in %q: %v\n", tok, err)
				return 2
			}
			entries = append(entries, mars.BrightnessScheduleEntry{
				Hour: hh, Minute: mm, Global: lvl, Red: 255, Green: 255, Blue: 255, VRed: 255,
			})
		}
		bs := &mars.BrightnessSchedule{
			Mode:        m,
			EnableGamma: true,
			EnableGain:  true,
			Entries:     entries,
		}
		if err := client.WriteBrightnessSchedule(ctx, byte(cf.senderAddr), bs, *doSave); err != nil {
			fmt.Fprintf(os.Stderr, "WriteBrightnessSchedule failed: %v\n", err)
			return 1
		}
		fmt.Printf("Wrote %d hardware brightness schedule points (Mode=%s, saved=%v)\n", len(entries), m, *doSave)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown schedule subcommand: %q\n", sub)
		return 2
	}
}

// cmdDiag runs extended Stage 3 diagnostics: BER detection/clear, 9-channel voltages, flat-cable check & threshold alerts.
func cmdDiag(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage: novalct diag <subcommand> [flags] [args]

Subcommands:
  cards                                   Full 82-byte diagnostics (9 voltages, flat cables, door, BER)
  ber <enable|disable|read|clear>         Control and query Bit Error Rate packet diagnostics
  check [--max-temp 65 --min-volt 4.2 --max-volt 5.5 --max-ber 10 --webhook URL]
                                          Evaluate health thresholds & exit non-zero if alarms trigger`)
		return 0
	}

	sub := strings.ToLower(args[0])
	rest := args[1:]

	fs := flag.NewFlagSet("diag "+sub, flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	maxTemp := fs.Float64("max-temp", 65.0, "Max allowed temperature (°C)")
	minVolt := fs.Float64("min-volt", 4.2, "Min allowed voltage (V)")
	maxVolt := fs.Float64("max-volt", 5.5, "Max allowed voltage (V)")
	maxBER := fs.Int("max-ber", 10, "Max allowed BER packet count")
	webhook := fs.String("webhook", "", "Optional HTTP webhook URL for alert notifications")
	if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
		return 2
	}

	client, _, err := openClient(&cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	defer client.Close()
	ctx := context.Background()

	switch sub {
	case "ber":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct diag ber [flags] <enable|disable|read|clear>")
			return 2
		}
		act := strings.ToLower(fs.Arg(0))
		switch act {
		case "enable", "start":
			if err := client.SetBERDetection(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), true); err != nil {
				fmt.Fprintf(os.Stderr, "SetBERDetection(true) failed: %v\n", err)
				return 1
			}
			fmt.Println("BER detection ENABLED.")
			return 0
		case "disable", "stop":
			if err := client.SetBERDetection(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), false); err != nil {
				fmt.Fprintf(os.Stderr, "SetBERDetection(false) failed: %v\n", err)
				return 1
			}
			fmt.Println("BER detection DISABLED.")
			return 0
		case "clear", "reset":
			if err := client.ClearBERCount(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr)); err != nil {
				fmt.Fprintf(os.Stderr, "ClearBERCount failed: %v\n", err)
				return 1
			}
			fmt.Println("BER counters CLEARED.")
			return 0
		case "read":
			sender, err := client.ProbeSender(ctx, byte(cf.senderAddr))
			if err != nil {
				fmt.Fprintf(os.Stderr, "ProbeSender failed: %v\n", err)
				return 1
			}
			scanners := client.DiscoverScanners(ctx, byte(cf.senderAddr), sender.PortCount, 32)
			tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "PORT\tCARD\tMODEL\tBER ENABLED\tERROR PACKETS")
			for _, sc := range scanners {
				en, cnt, _ := client.ReadBERCount(ctx, byte(cf.senderAddr), sc.PortAddr, sc.ScanBoardAddr)
				fmt.Fprintf(tw, "%d\t%d\t%s\t%v\t%d\n", sc.PortAddr, sc.ScanBoardAddr, sc.ModelName, en, cnt)
			}
			_ = tw.Flush()
			return 0
		default:
			fmt.Fprintf(os.Stderr, "Unknown BER action %q\n", act)
			return 2
		}

	case "cards", "cables", "check":
		sender, err := client.ProbeSender(ctx, byte(cf.senderAddr))
		if err != nil {
			fmt.Fprintf(os.Stderr, "ProbeSender failed: %v\n", err)
			return 1
		}
		scanners := client.DiscoverScanners(ctx, byte(cf.senderAddr), sender.PortCount, 32)
		diags := make([]*mars.ScannerDiagnostics, 0, len(scanners))
		for _, sc := range scanners {
			if d, err := client.ReadScannerDiagnostics(ctx, byte(cf.senderAddr), sc.PortAddr, sc.ScanBoardAddr); err == nil {
				d.ModelName = sc.ModelName
				diags = append(diags, d)
			}
		}
		fc, _ := client.ProbeFunctionCard(ctx, byte(cf.senderAddr), 0, 0)

		cfg := mars.DefaultAlertConfig()
		cfg.MaxTempC = *maxTemp
		cfg.MinVoltV = *minVolt
		cfg.MaxVoltV = *maxVolt
		cfg.MaxBER = uint16(*maxBER)
		cfg.WebhookURL = *webhook
		am := mars.NewAlertManager(cfg)
		alarms := am.Evaluate(sender, diags, fc)

		if cf.jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]any{
				"sender":      sender,
				"diagnostics": diags,
				"funccard":    fc,
				"alerts":      alarms,
			})
			if sub == "check" && len(alarms) > 0 {
				return 3
			}
			return 0
		}

		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "PORT\tCARD\tMODEL\tTEMP\tMAIN V\tRAILS (V1..V5)\tFLAT CABLE\tDOOR\tBER")
		for _, d := range diags {
			cable := "OK"
			if !d.FlatCableOK {
				cable = fmt.Sprintf("FAULT %v", d.FaultyModules)
			}
			door := "Closed"
			if d.CabinetDoorOpen {
				door = "OPEN"
			}
			tStr, vStr := "N/A", "N/A"
			if d.TempValid {
				tStr = fmt.Sprintf("%.1f°C", d.TemperatureC)
			}
			if d.VoltageValid {
				vStr = fmt.Sprintf("%.2fV", d.VoltageV)
			}
			rails := fmt.Sprintf("%.1f/%.1f/%.1f/%.1f/%.1fV",
				d.Voltages9[0], d.Voltages9[1], d.Voltages9[2], d.Voltages9[3], d.Voltages9[4])
			fmt.Fprintf(tw, "%d\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%d (en=%v)\n",
				d.PortAddr, d.ScanBoardAddr, d.ModelName, tStr, vStr, rails, cable, door, d.BERCount, d.BEREnabled)
		}
		_ = tw.Flush()

		if len(alarms) == 0 {
			fmt.Println("\nHealth Check: ALL OK (0 alarms)")
			return 0
		}
		fmt.Printf("\nHealth Check: %d ALARM(S) DETECTED:\n", len(alarms))
		for _, a := range alarms {
			fmt.Printf("  [%s] %s (%s): %s\n", strings.ToUpper(string(a.Severity)), a.Source, a.Code, a.Message)
		}
		if sub == "check" {
			return 3
		}
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown diag subcommand: %q\n", sub)
		return 2
	}
}

// cmdFirmware inspects or flashes NovaStar *_Config.xml / .zip firmware packages over Mars 3G.
func cmdFirmware(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage: novalct firmware <subcommand> [flags] <package.xml | firmware.zip>

Subcommands:
  inspect <file>                          Parse NovaStar DataPackage XML or ZIP and print manifest
  flash <file> [--dry-run] [--force] [--reboot] [--no-wait]
                                          Verify target ModelID and flash FPGA/MCU firmware over Mars 3G

Safety:
  By default, flashing refuses to write if hardware ModelID != package ModuleID (use --force to override).
  Use --dry-run to validate model compatibility and command plan without writing to hardware.`)
		return 0
	}

	sub := strings.ToLower(args[0])
	rest := args[1:]

	fs := flag.NewFlagSet("firmware "+sub, flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	dryRun := fs.Bool("dry-run", false, "Validate ModelID & execution plan without writing to hardware")
	force := fs.Bool("force", false, "Override ModelID safety interlock (DANGEROUS on real hardware)")
	reboot := fs.Bool("reboot", true, "Execute EndSendCmd restart commands after flashing")
	noWait := fs.Bool("no-wait", false, "Skip inter-command WaitTime delays (for simulator/testing)")
	if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintf(os.Stderr, "Usage: novalct firmware %s [flags] <package.xml | firmware.zip>\n", sub)
		return 2
	}

	pkgPath := fs.Arg(0)
	pkg, err := mars.LoadFirmwarePackage(pkgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "LoadFirmwarePackage failed: %v\n", err)
		return 1
	}

	switch sub {
	case "inspect":
		if cf.jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(pkg)
			return 0
		}
		fmt.Printf("Firmware Package : %s\n", pkg.SourcePath)
		fmt.Printf("Target Device    : %s | ModelID: 0x%04X (%d) — %s\n",
			pkg.DeviceTypes, pkg.ModuleID, pkg.ModuleID, pkg.ModelName)
		fmt.Printf("Version / Marker : %s | %s | Created: %s\n",
			pkg.Version, pkg.BigMarker, pkg.CreatePackageTime)
		fmt.Printf("Payloads Ready   : %v (%d bytes total across %d files)\n\n",
			pkg.AllPayloadsLoaded(), pkg.TotalPayloadBytes(), len(pkg.Files))

		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "LABEL\tADDR\tVERSION\tFILE\tPAYLOAD\tCOMMANDS")
		for _, f := range pkg.Files {
			pl := "MISSING (manifest only)"
			if f.PayloadLoaded {
				pl = fmt.Sprintf("%d B (sha256:%s)", f.PayloadSize, f.SHA256[:10])
			}
			var cmds []string
			for _, c := range f.Commands {
				cmds = append(cmds, c.CmdName)
			}
			fmt.Fprintf(tw, "%s\t0x%08X\t%s\t%s\t%s\t%s\n",
				f.FileLabel, f.Address, f.Version, f.FileName, pl, strings.Join(cmds, ","))
		}
		_ = tw.Flush()
		if len(pkg.EndSendCmd) > 0 {
			fmt.Println("\nEndSendCmd:")
			for _, c := range pkg.EndSendCmd {
				fmt.Printf("  - %s -> 0x%08X data=%s wait=%dms\n", c.CmdName, c.Address, c.DataRaw, c.WaitTimeMs)
			}
		}
		return 0

	case "flash":
		client, _, err := openClient(&cf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		defer client.Close()

		lastPct := -1
		opts := mars.FlashOptions{
			DryRun:             *dryRun,
			ForceModelMismatch: *force,
			SkipWaitDelays:     *noWait || cf.demo,
			RebootAfterFlash:   *reboot,
			OnProgress: func(stage string, done, total int64) {
				if total <= 0 {
					return
				}
				pct := int(done * 100 / total)
				if pct != lastPct && (pct%10 == 0 || pct == 100) {
					lastPct = pct
					fmt.Fprintf(os.Stderr, "\r[%3d%%] %s (%d/%d bytes)", pct, stage, done, total)
				}
			},
		}

		res, err := client.FlashFirmware(context.Background(), pkg, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), opts)
		if lastPct >= 0 {
			fmt.Fprintln(os.Stderr)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "FlashFirmware failed: %v\n", err)
			return 1
		}
		if cf.jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(res)
			return 0
		}
		mode := "FLASH COMPLETE"
		if res.DryRun {
			mode = "DRY-RUN VERIFIED"
		}
		fmt.Printf("%s: target=0x%04X, files=%d, bytes=%d, duration=%dms\n",
			mode, res.TargetModelID, res.FilesFlashed, res.TotalBytes, res.DurationMs)
		for _, step := range res.Steps {
			fmt.Printf("  • %s\n", step)
		}
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown firmware subcommand: %q\n", sub)
		return 2
	}
}

func parseOnOff(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "on", "1", "true", "open":
		return true, nil
	case "off", "0", "false", "close":
		return false, nil
	default:
		return false, fmt.Errorf("invalid state %q (expected on or off)", s)
	}
}

func parseHHMM(s string) (byte, byte, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 {
		return 0, 0, fmt.Errorf("expected HH:MM, got %q", s)
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil || h < 0 || h > 23 {
		return 0, 0, fmt.Errorf("invalid hour in %q", s)
	}
	m, err := strconv.Atoi(parts[1])
	if err != nil || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("invalid minute in %q", s)
	}
	return byte(h), byte(m), nil
}
