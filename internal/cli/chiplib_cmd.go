package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/novalct-linux/novalct/pkg/chiplib"
	"github.com/novalct-linux/novalct/pkg/mars"
)

func loadChipReg(dir string) *chiplib.Registry {
	if strings.TrimSpace(dir) != "" {
		reg, _ := chiplib.LoadDirectories(dir)
		return reg
	}
	return chiplib.LoadDefault()
}

// cmdChipLib runs NovaStar ChipLib/*.js driver IC definitions natively in pure Go via goja.
func cmdChipLib(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage: novalct chiplib <subcommand> [flags] [args]

Subcommands:
  list [--dir PATH] [--search QUERY] [--json]
                                          List all loaded NovaStar JS Driver ICs (via goja)
  info <CHIP_NAME_OR_ID> [--dir PATH]     Inspect driver IC BaseProp, XBit & Current Gain steps
  gain <CHIP> --r N --g N --b N           Execute JS updateRegisterByGain & serialize register bytes
  reset <CHIP> --scan 16 --subfields 32   Execute JS resetRegValue for scan ratio & subfields`)
		return 0
	}

	sub := strings.ToLower(args[0])
	rest := args[1:]

	fs := flag.NewFlagSet("chiplib "+sub, flag.ContinueOnError)
	dir := fs.String("dir", "", "Custom ChipLib directory containing *.js files")
	search := fs.String("search", "", "Filter chips by name/ID substring")
	jsonOut := fs.Bool("json", false, "Output JSON")
	rGain := fs.Int("r", 32, "Red current gain step")
	gGain := fs.Int("g", 32, "Green current gain step")
	bGain := fs.Int("b", 32, "Blue current gain step")
	scanCnt := fs.Int("scan", 16, "Scan ratio for resetRegValue")
	subFields := fs.Int("subfields", 32, "Subfield count for resetRegValue")
	if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
		return 2
	}

	reg := loadChipReg(*dir)

	switch sub {
	case "list", "ls":
		chips := reg.Search(*search)
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(chips)
			return 0
		}
		fmt.Printf("ChipLib Registry: %d driver ICs loaded (showing %d)\n\n", reg.Count(), len(chips))
		tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tNAME\tCH\tMAX SCAN\tPWM\tGAIN\tREGS\tDIALECT")
		for _, c := range chips {
			fmt.Fprintf(tw, "%s\t%s\t%d\t1/%d\t%v\t%v\t%d\t%s\n",
				c.IDHex, c.Name, c.BaseProp.ChannelCnt, c.BaseProp.MaxScanCnt,
				c.BaseProp.IsPWMChip, c.BaseProp.IsSupportCurrentGain, c.BaseProp.RegGroupCnt, c.Dialect)
		}
		_ = tw.Flush()
		return 0

	case "info", "show":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct chiplib info [flags] <CHIP_NAME_OR_ID>")
			return 2
		}
		p, err := reg.Find(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(p)
			return 0
		}
		fmt.Printf("Driver IC : %s (ID %s, Version %d, Dialect: %s)\n", p.Name, p.IDHex, p.Version, p.Dialect)
		fmt.Printf("Source    : %s\n", p.SourceFile)
		fmt.Printf("Hardware  : Channels=%d | MaxScan=1/%d | PWM=%v | DoubleLock=%v | CurrentGain=%v | RegGroups=%d (Cfg=%d)\n",
			p.BaseProp.ChannelCnt, p.BaseProp.MaxScanCnt, p.BaseProp.IsPWMChip, p.BaseProp.IsDoubleLock,
			p.BaseProp.IsSupportCurrentGain, p.BaseProp.RegGroupCnt, p.BaseProp.CfgRegNum)
		fmt.Printf("XBit      : Width=%d | Mode=%d | GrayDepth=%d | HighValid=%d\n",
			p.XBitData.XBitWidth, p.XBitData.XBitMode, p.XBitData.XBitGrayDepth, p.XBitData.XBitHighValidEn)
		fmt.Printf("JS Funcs  : %s\n", strings.Join(p.Functions, ", "))
		if len(p.GainInfo.Steps) > 0 {
			lo := p.GainInfo.Steps[0]
			mid := p.GainInfo.Steps[len(p.GainInfo.Steps)/2]
			hi := p.GainInfo.Steps[len(p.GainInfo.Steps)-1]
			fmt.Printf("Gain Map  : %d steps (range %d..%d): step %d=%.2f%%, step %d=%.2f%%, step %d=%.2f%%\n",
				len(p.GainInfo.Steps), p.GainInfo.Min, p.GainInfo.Max,
				lo.Step, lo.Percent, mid.Step, mid.Percent, hi.Step, hi.Percent)
		}
		return 0

	case "gain":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct chiplib gain [flags] <CHIP> --r N --g N --b N")
			return 2
		}
		groups, raw, err := reg.UpdateRegisterByGain(fs.Arg(0), *rGain, *gGain, *bGain, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		if *jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]any{"groups": groups, "register_bytes": raw})
			return 0
		}
		fmt.Printf("Updated register groups via goja (R=%d, G=%d, B=%d):\n", *rGain, *gGain, *bGain)
		for i, g := range groups {
			fmt.Printf("  Group[%2d]: R=0x%04X  G=0x%04X  B=0x%04X\n", i, g.R, g.G, g.B)
		}
		if len(raw) > 0 {
			fmt.Printf("Serialized FPGA Register Payload (%d bytes): % X\n", len(raw), raw[:min(len(raw), 32)])
		}
		return 0

	case "reset":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct chiplib reset [flags] <CHIP> --scan 16 --subfields 32")
			return 2
		}
		groups, err := reg.ResetRegisters(fs.Arg(0), *scanCnt, *subFields, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		fmt.Printf("Reset registers via goja (Scan=1/%d, SubFields=%d):\n", *scanCnt, *subFields)
		for i, g := range groups {
			fmt.Printf("  Group[%2d]: R=0x%04X  G=0x%04X  B=0x%04X\n", i, g.R, g.G, g.B)
		}
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown chiplib subcommand: %q\n", sub)
		return 2
	}
}

// cmdNRF lists, inspects, or applies NovaStar JSON5 `.nrf` receiving-card driver profiles.
func cmdNRF(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage: novalct nrf <subcommand> [flags] [args]

Subcommands:
  list [--dir PATH]                       List all discovered NovaStar .nrf profiles (42 built-in)
  inspect <file.nrf>                      Parse .nrf (JSON5/hex) and display cabinet/IC configuration
  apply <file.nrf> [--chip-id 0x22] [--save] [--demo]
                                          Convert .nrf to Mars 3G ReceivingCardConfig & flash to card`)
		return 0
	}

	sub := strings.ToLower(args[0])
	rest := args[1:]

	fs := flag.NewFlagSet("nrf "+sub, flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	dir := fs.String("dir", "", "Directory to search for .nrf files")
	chipIDStr := fs.String("chip-id", "0x22", "Driver IC ID byte to stamp in ParamBlock512[0x0C]")
	doSave := fs.Bool("save", false, "Save receiving card parameters to SPI flash")
	if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
		return 2
	}

	switch sub {
	case "list", "ls":
		var files []string
		if *dir != "" {
			files = chiplib.DiscoverNRFFiles(*dir)
		} else {
			files = chiplib.DiscoverNRFFiles()
		}
		if cf.jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(files)
			return 0
		}
		fmt.Printf("Discovered %d NovaStar .nrf profiles:\n", len(files))
		for _, f := range files {
			fmt.Printf("  %-22s %s\n", strings.TrimSuffix(filepath.Base(f), ".nrf"), f)
		}
		return 0

	case "inspect", "show":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct nrf inspect <file.nrf>")
			return 2
		}
		prof, err := chiplib.LoadNRF(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "LoadNRF failed: %v\n", err)
			return 1
		}
		if cf.jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(prof)
			return 0
		}
		scan := 0
		if len(prof.LampBoards) > 0 {
			scan = prof.LampBoards[0].ScanCount
		}
		fmt.Printf("NRF Profile : %s (Version %d)\n", prof.Name, prof.Version)
		fmt.Printf("Cabinet     : %dx%d px (%dx%d modules) | PhysGroups=%d | LogicGroups=%d | Scan=1/%d\n",
			prof.Width, prof.Height, prof.ModuleCols, prof.ModuleRows,
			prof.PhysicalDataGroupCount, prof.LogicalDataGroupCount, scan)
		fmt.Printf("Performance : GrayDepth=%dbit | RefNumPerVs=%d | DCLKCycle=%d | GCLKRate=%d | MinOE=%d | MaxGamma=%d\n",
			prof.CapabilityParam.GrayDepth, prof.CapabilityParam.RefNumPerVs,
			prof.CapabilityParam.DclkUnitCycle, prof.CapabilityParam.GclkRate,
			prof.CapabilityParam.MinOE, prof.CapabilityParam.MaxGamma)
		fmt.Printf("IC Regs     : %d RGB register groups\n", len(prof.RegValueGroups))
		for i := 0; i < len(prof.RegValueGroups) && i < 6; i++ {
			g := prof.RegValueGroups[i]
			fmt.Printf("  Reg[%2d]: R=0x%04X  G=0x%04X  B=0x%04X\n", i, g.R, g.G, g.B)
		}
		return 0

	case "apply", "send":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct nrf apply [flags] <file.nrf>")
			return 2
		}
		prof, err := chiplib.LoadNRF(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "LoadNRF failed: %v\n", err)
			return 1
		}
		cid, _ := strconv.ParseUint(*chipIDStr, 0, 8)
		rc := prof.ToReceivingCardConfig(byte(cid))

		client, _, err := openClient(&cf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		defer client.Close()

		if err := client.SendReceivingCardConfig(context.Background(), byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), rc, *doSave); err != nil {
			fmt.Fprintf(os.Stderr, "SendReceivingCardConfig failed: %v\n", err)
			return 1
		}
		fmt.Printf("Applied NRF %q (%dx%d, 1/%d scan, %d-bit gray, gamma=%.1f) to hardware (saved=%v)\n",
			prof.Name, rc.CabinetWidth, rc.CabinetHeight, rc.ScanType, rc.GrayDepth, rc.Gamma, *doSave)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown nrf subcommand: %q\n", sub)
		return 2
	}
}

// cmdGammaLUT reads or generates & flashes 1536-byte custom 16-bit RGB Gamma LUTs (0x05000000).
func cmdGammaLUT(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage: novalct gamma-lut <subcommand> [flags]

Subcommands:
  read [--port 0 --card 0 --demo]         Read live 16-bit RGB Gamma LUT from receiving card
  generate [--gamma 2.8 --r-gamma 0 --g-gamma 0 --b-gamma 0 --low-gray 0 --write --save --demo]
                                          Synthesize 1536-byte RGB Gamma LUT and optionally write to HW`)
		return 0
	}

	sub := strings.ToLower(args[0])
	rest := args[1:]

	fs := flag.NewFlagSet("gamma-lut "+sub, flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	gammaVal := fs.Float64("gamma", 2.8, "Master gamma (1.0..4.0)")
	rGam := fs.Float64("r-gamma", 0, "Optional Red gamma override")
	gGam := fs.Float64("g-gamma", 0, "Optional Green gamma override")
	bGam := fs.Float64("b-gamma", 0, "Optional Blue gamma override")
	lowGray := fs.Int("low-gray", 0, "Low-gray linear lift steps (0..16)")
	doWrite := fs.Bool("write", false, "Write generated 1536B Gamma LUT to receiving card (0x05000000)")
	doSave := fs.Bool("save", false, "Save to SPI flash after writing")
	if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
		return 2
	}

	switch sub {
	case "read":
		port, card := cf.unicastPortCard()
		client, _, err := openClient(&cf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		defer client.Close()
		curves, _, err := client.ReadGammaLUT(context.Background(), byte(cf.senderAddr), port, card)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ReadGammaLUT failed: %v\n", err)
			return 1
		}
		fmt.Printf("Gamma LUT (Port %d Card %d) — Sampled R/G/B 16-bit output codes:\n", port, card)
		for _, idx := range []int{0, 1, 4, 16, 32, 64, 128, 192, 255} {
			fmt.Printf("  In[%3d]: R=%5d  G=%5d  B=%5d\n", idx, curves[0][idx], curves[1][idx], curves[2][idx])
		}
		return 0

	case "generate", "gen":
		p := mars.DefaultGammaCurveParams()
		p.Gamma = *gammaVal
		p.LowGrayOffset = *lowGray
		p.PerChannelGamma = [3]float64{*rGam, *gGam, *bGam}
		lut, curves := mars.GenerateGammaLUT16(p)
		fmt.Printf("Generated 1536-byte 16-bit Gamma LUT (master=%.2f, low-gray=%d):\n", p.Gamma, p.LowGrayOffset)
		for _, idx := range []int{0, 1, 8, 32, 64, 128, 192, 255} {
			fmt.Printf("  In[%3d]: R=%5d  G=%5d  B=%5d\n", idx, curves[0][idx], curves[1][idx], curves[2][idx])
		}
		if *doWrite {
			client, _, err := openClient(&cf)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			defer client.Close()
			if err := client.WriteGammaLUT(context.Background(), byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), lut, *doSave); err != nil {
				fmt.Fprintf(os.Stderr, "WriteGammaLUT failed: %v\n", err)
				return 1
			}
			fmt.Printf("Written 1536B Gamma LUT to 0x05000000 (saved=%v)\n", *doSave)
		}
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown gamma-lut subcommand: %q\n", sub)
		return 2
	}
}

// cmdOE reads or generates & flashes OE pulse-width tables (0x06000000 512B / 0x11000000 1024B).
func cmdOE(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage: novalct oe <subcommand> [flags]

Subcommands:
  read [--extended] [--demo]              Read live OE pulse table from receiving card
  generate [--gray-depth 14 --scan 16 --ref 64 --min-oe 24 --ratio 0.92 --extended --write --save --demo]
                                          Synthesize OE timing table and optionally write to hardware`)
		return 0
	}

	sub := strings.ToLower(args[0])
	rest := args[1:]

	fs := flag.NewFlagSet("oe "+sub, flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	grayDepth := fs.Int("gray-depth", 14, "Grayscale bit depth (10..16)")
	scanRatio := fs.Int("scan", 16, "Scan ratio 1/N")
	refNum := fs.Int("ref", 64, "RefNumPerVs subfields")
	minOE := fs.Int("min-oe", 24, "Minimum OE pulse width ticks")
	ratio := fs.Float64("ratio", 0.92, "Active light-time ratio (0.1..1.0)")
	extended := fs.Bool("extended", false, "Use 1024B NewOETable (0x11000000) instead of 512B (0x06000000)")
	doWrite := fs.Bool("write", false, "Write OE table to hardware")
	doSave := fs.Bool("save", false, "Save to SPI flash after writing")
	if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
		return 2
	}

	switch sub {
	case "read":
		port, card := cf.unicastPortCard()
		client, _, err := openClient(&cf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		defer client.Close()
		_, pulses, err := client.ReadOETable(context.Background(), byte(cf.senderAddr), port, card, *extended)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ReadOETable failed: %v\n", err)
			return 1
		}
		fmt.Printf("OE Table (%d entries, extended=%v): first 16 ticks = %v\n", len(pulses), *extended, pulses[:min(16, len(pulses))])
		return 0

	case "generate", "gen":
		p := mars.OEParams{
			GrayDepth:      *grayDepth,
			RefNumPerVs:    *refNum,
			ScanRatio:      *scanRatio,
			MinOEWidth:     uint16(*minOE),
			LightTimeRatio: *ratio,
			HighValid:      true,
			Extended1024:   *extended,
		}
		raw, pulses := mars.GenerateOETable(p)
		fmt.Printf("Generated OE Table (%d bytes / %d pulses, gray=%dbit, scan=1/%d, ref=%d):\n  First 16 ticks: %v\n",
			len(raw), len(pulses), p.GrayDepth, p.ScanRatio, p.RefNumPerVs, pulses[:min(16, len(pulses))])
		if *doWrite {
			client, _, err := openClient(&cf)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			defer client.Close()
			if err := client.WriteOETable(context.Background(), byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), raw, *extended, *doSave); err != nil {
				fmt.Fprintf(os.Stderr, "WriteOETable failed: %v\n", err)
				return 1
			}
			fmt.Printf("Written %dB OE Table to hardware (saved=%v)\n", len(raw), *doSave)
		}
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown oe subcommand: %q\n", sub)
		return 2
	}
}

// cmdSmartSet runs headless Smart Setting steps (enter/exit probe mode or apply module geometry + RunLines + Gamma + OE).
func cmdSmartSet(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage: novalct smartset <subcommand> [flags]

Subcommands:
  enter [--demo]                          Enter Smart Setting visual probe mode (0x02000104 = 1)
  exit [--demo]                           Exit Smart Setting probe mode (0x02000104 = 0)
  apply [--mod-w 64 --mod-h 64 --cols 4 --rows 4 --scan 16 --groups 2 --chip 0x22 --rgb RGB --snake --save --demo]
                                          Build & write ParamBlock512 + RunLines + Gamma LUT + OE Table`)
		return 0
	}

	sub := strings.ToLower(args[0])
	rest := args[1:]

	fs := flag.NewFlagSet("smartset "+sub, flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	modW := fs.Int("mod-w", 64, "Module width in pixels")
	modH := fs.Int("mod-h", 64, "Module height in pixels")
	cols := fs.Int("cols", 4, "Module columns per cabinet")
	rows := fs.Int("rows", 4, "Module rows per cabinet")
	groups := fs.Int("groups", 2, "Data groups per module")
	scan := fs.Int("scan", 16, "Scan ratio 1/N (or 0 to derive from --lit-rows)")
	litRows := fs.Int("lit-rows", 0, "Observed simultaneously lit rows (auto-derives scan ratio)")
	chipStr := fs.String("chip", "0x22", "Driver IC ID byte")
	rgbOrder := fs.String("rgb", "RGB", "Color channel order: RGB|RBG|GRB|GBR|BRG|BGR")
	snake := fs.Bool("snake", true, "Use serpentine module shift-register routing")
	gammaVal := fs.Float64("gamma", 2.8, "Target gamma (1.0..4.0)")
	doSave := fs.Bool("save", false, "Save to SPI flash after applying")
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
	case "enter":
		if err := client.EnterSmartSetMode(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr)); err != nil {
			fmt.Fprintf(os.Stderr, "EnterSmartSetMode failed: %v\n", err)
			return 1
		}
		fmt.Println("Entered Smart Setting mode (0x02000104 = 0x01).")
		return 0

	case "exit":
		if err := client.ExitSmartSetMode(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr)); err != nil {
			fmt.Fprintf(os.Stderr, "ExitSmartSetMode failed: %v\n", err)
			return 1
		}
		fmt.Println("Exited Smart Setting mode (0x02000104 = 0x00).")
		return 0

	case "apply":
		cid, _ := strconv.ParseUint(*chipStr, 0, 8)
		cfg := mars.DefaultSmartSettingConfig()
		cfg.ChipType = byte(cid)
		cfg.ModuleWidth = byte(*modW)
		cfg.ModuleHeight = byte(*modH)
		cfg.CabinetCols = byte(*cols)
		cfg.CabinetRows = byte(*rows)
		cfg.ModuleGroups = byte(*groups)
		cfg.LitRows = *litRows
		if *scan > 0 {
			cfg.ScanRatio = byte(*scan)
		} else if *litRows > 0 {
			cfg.ScanRatio = mars.DeriveScanRatio(*modH, *groups, *litRows)
		}
		cfg.RGBOrder = *rgbOrder
		cfg.SerpentineRouting = *snake
		cfg.Gamma = *gammaVal

		rc, err := client.ApplySmartSetting(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), cfg, *doSave)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ApplySmartSetting failed: %v\n", err)
			return 1
		}
		fmt.Printf("Smart Setting applied: Cabinet %dx%d (%dx%d modules of %dx%d), 1/%d scan, %s order, Gamma %.1f (saved=%v)\n",
			rc.CabinetWidth, rc.CabinetHeight, rc.CabinetCols, rc.CabinetRows,
			rc.ModuleWidth, rc.ModuleHeight, rc.ScanType, cfg.RGBOrder, rc.Gamma, *doSave)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown smartset subcommand: %q\n", sub)
		return 2
	}
}
