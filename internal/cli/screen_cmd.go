package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/novalct-linux/novalct/pkg/api"
	"github.com/novalct-linux/novalct/pkg/mars"
	"github.com/novalct-linux/novalct/pkg/transport"
)

func cmdScreen(args []string) int {
	if len(args) == 0 {
		printScreenUsage()
		return 2
	}
	sub := strings.ToLower(args[0])
	rest := args[1:]

	switch sub {
	case "read":
		fs := flag.NewFlagSet("screen read", flag.ContinueOnError)
		var cf connFlags
		bindConnFlags(fs, &cf)
		outFile := fs.String("out", "", "Save read topology to JSON/.scr file")
		if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
			return 2
		}
		client, _, err := openClient(&cf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		defer client.Close()

		topo, err := client.ReadScreenTopology(context.Background(), byte(cf.senderAddr))
		if err != nil {
			fmt.Fprintf(os.Stderr, "ReadScreenTopology failed: %v\n", err)
			return 1
		}
		if *outFile != "" {
			if err := mars.SaveTopologyFile(*outFile, topo); err != nil {
				fmt.Fprintf(os.Stderr, "SaveTopologyFile failed: %v\n", err)
				return 1
			}
			fmt.Printf("Saved topology to %s\n", *outFile)
		}
		printTopology(topo, cf.jsonOut)
		return 0

	case "generate", "gen":
		fs := flag.NewFlagSet("screen generate", flag.ContinueOnError)
		var cf connFlags
		bindConnFlags(fs, &cf)
		rows := fs.Int("rows", 2, "Cabinet rows")
		cols := fs.Int("cols", 2, "Cabinet columns")
		cabW := fs.Int("w", 256, "Cabinet width in pixels")
		cabH := fs.Int("h", 256, "Cabinet height in pixels")
		ports := fs.Int("ports", 2, "Number of Ethernet ports to distribute across")
		pattern := fs.String("pattern", string(mars.RouteTopLeftHorizSnake), "Wiring pattern (tl-h-snake, tr-h-snake, bl-h-snake, br-h-snake, tl-v-snake, ...)")
		outFile := fs.String("out", "", "Write generated topology to file")
		doSend := fs.Bool("send", false, "Send generated topology immediately to connected controller")
		doSave := fs.Bool("save", false, "Save to flash after sending")
		if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
			return 2
		}

		topo := mars.GenerateRegularTopology(byte(cf.senderAddr), *rows, *cols, uint16(*cabW), uint16(*cabH), *ports, mars.RoutePattern(*pattern))
		if *outFile != "" {
			if err := mars.SaveTopologyFile(*outFile, topo); err != nil {
				fmt.Fprintf(os.Stderr, "SaveTopologyFile failed: %v\n", err)
				return 1
			}
			fmt.Printf("Wrote topology to %s\n", *outFile)
		}
		if *doSend {
			client, _, err := openClient(&cf)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			defer client.Close()
			if err := client.SendScreenTopology(context.Background(), topo, *doSave); err != nil {
				fmt.Fprintf(os.Stderr, "SendScreenTopology failed: %v\n", err)
				return 1
			}
			fmt.Printf("Sent %d-cabinet topology to hardware (save=%v)\n", len(topo.Cabinets), *doSave)
		}
		printTopology(topo, cf.jsonOut)
		return 0

	case "send":
		fs := flag.NewFlagSet("screen send", flag.ContinueOnError)
		var cf connFlags
		bindConnFlags(fs, &cf)
		doSave := fs.Bool("save", false, "Save to flash after sending")
		if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
			return 2
		}
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct screen send [flags] <topology.scr.json>")
			return 2
		}
		topo, err := mars.LoadTopologyFile(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "LoadTopologyFile failed: %v\n", err)
			return 1
		}
		client, _, err := openClient(&cf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		defer client.Close()

		if err := client.SendScreenTopology(context.Background(), topo, *doSave); err != nil {
			fmt.Fprintf(os.Stderr, "SendScreenTopology failed: %v\n", err)
			return 1
		}
		fmt.Printf("Sent screen topology (%d cabinets, %d ports) to controller (save=%v).\n",
			len(topo.Cabinets), len(topo.Ports), *doSave)
		return 0

	default:
		printScreenUsage()
		return 2
	}
}

func printScreenUsage() {
	fmt.Fprintln(os.Stderr, `Usage:
  novalct screen read     [flags] [--out wall.scr.json]
  novalct screen generate [flags] --rows 2 --cols 2 --w 256 --h 256 --ports 2 [--pattern tl-h-snake] [--out file] [--send] [--save]
  novalct screen send     [flags] <wall.scr.json> [--save]`)
}

func printTopology(topo *mars.ScreenTopology, jsonOut bool) {
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(topo)
		return
	}
	w, h := topo.TotalBounds()
	role := "Master"
	if topo.DeviceSlave {
		role = "Slave (Redundancy)"
	}
	fmt.Printf("Screen Topology: %s | Wall Size: %dx%d px | Sender Role: %s\n\n", topo.Name, w, h, role)

	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "PORT\tENABLED\tLOAD AREA\tOFFSET\tCARDS\tROLE")
	for _, p := range topo.Ports {
		pr := "Master"
		if p.IsSlave {
			pr = "Slave"
		}
		fmt.Fprintf(tw, "%d\t%v\t%dx%d\t(%d,%d)\t%d\t%s\n",
			p.PortAddr, p.Enabled, p.Width, p.Height, p.OffsetX, p.OffsetY, p.CardCount, pr)
	}
	_ = tw.Flush()

	fmt.Println()
	tw2 := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw2, "PORT\tCARD\tX\tY\tWIDTH\tHEIGHT\tMODEL")
	for _, c := range topo.Cabinets {
		fmt.Fprintf(tw2, "%d\t%d\t%d\t%d\t%d\t%d\t%s\n",
			c.PortAddr, c.ScanBoardAddr, c.X, c.Y, c.Width, c.Height, c.ModelName)
	}
	_ = tw2.Flush()
}

func cmdDVI(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage:\n  novalct dvi read [flags]\n  novalct dvi set  [flags] --w 1920 --h 1080 [--x 0 --y 0 --source 0 --mirror 0 --18bit --save]")
		return 2
	}
	sub := strings.ToLower(args[0])
	rest := args[1:]

	switch sub {
	case "read":
		fs := flag.NewFlagSet("dvi read", flag.ContinueOnError)
		var cf connFlags
		bindConnFlags(fs, &cf)
		if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
			return 2
		}
		client, _, err := openClient(&cf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		defer client.Close()

		cfg, err := client.ReadDVIConfig(context.Background(), byte(cf.senderAddr))
		if err != nil {
			fmt.Fprintf(os.Stderr, "ReadDVIConfig failed: %v\n", err)
			return 1
		}
		if cf.jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(cfg)
			return 0
		}
		fmt.Printf("DVI Signal : %v (%.2f Hz)\n", cfg.DVISignal, cfg.FieldRateHz)
		fmt.Printf("Resolution : %dx%d (RealWidth=%d), Offset=(%d, %d)\n", cfg.Width, cfg.Height, cfg.RealWidth, cfg.OffsetX, cfg.OffsetY)
		fmt.Printf("Source=%d  | VirtualMap=%d | Mirror=%d | 18-bit Gamma=%v\n", cfg.VideoSource, cfg.VirtualMap, cfg.MirrorDisplay, cfg.Enable18Bit)
		return 0

	case "set":
		fs := flag.NewFlagSet("dvi set", flag.ContinueOnError)
		var cf connFlags
		bindConnFlags(fs, &cf)
		w := fs.Int("w", 1920, "DVI active width")
		h := fs.Int("h", 1080, "DVI active height")
		ox := fs.Int("x", 0, "DVI offset X")
		oy := fs.Int("y", 0, "DVI offset Y")
		src := fs.Int("source", 0, "Video source index (0=DVI, 1=HDMI)")
		vmap := fs.Int("vmap", 0, "VirtualMap mode")
		mirror := fs.Int("mirror", 0, "Mirror display mode (0..3)")
		en18 := fs.Bool("18bit", false, "Enable 18-bit gamma")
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

		cfg := mars.DVIConfig{
			VideoSource:   byte(*src),
			Width:         uint16(*w),
			Height:        uint16(*h),
			OffsetX:       uint16(*ox),
			OffsetY:       uint16(*oy),
			RealWidth:     uint16(*w),
			VirtualMap:    byte(*vmap),
			MirrorDisplay: byte(*mirror),
			Enable18Bit:   *en18,
		}
		if err := client.WriteDVIConfig(context.Background(), byte(cf.senderAddr), cfg, *doSave); err != nil {
			fmt.Fprintf(os.Stderr, "WriteDVIConfig failed: %v\n", err)
			return 1
		}
		fmt.Printf("DVI config updated: %dx%d offset=(%d,%d) source=%d 18bit=%v (save=%v)\n",
			cfg.Width, cfg.Height, cfg.OffsetX, cfg.OffsetY, cfg.VideoSource, cfg.Enable18Bit, *doSave)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown dvi subcommand %q (use read or set)\n", sub)
		return 2
	}
}

func cmdEDID(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, `Usage:
  novalct edid read     [flags] [--out file.edid]
  novalct edid generate [flags] --w 1920 --h 1080 [--hz 60 --name "MSD300 LED"] [--out file.edid] [--write] [--save]
  novalct edid write    [flags] <file.edid> [--save]
  novalct edid inspect  [--json] <file.edid>`)
		return 2
	}
	sub := strings.ToLower(args[0])
	rest := args[1:]

	switch sub {
	case "read":
		fs := flag.NewFlagSet("edid read", flag.ContinueOnError)
		var cf connFlags
		bindConnFlags(fs, &cf)
		outFile := fs.String("out", "", "Save 256B EDID binary to file")
		if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
			return 2
		}
		client, _, err := openClient(&cf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		defer client.Close()

		raw, info, err := client.ReadEDID(context.Background(), byte(cf.senderAddr))
		if err != nil {
			fmt.Fprintf(os.Stderr, "ReadEDID failed: %v\n", err)
			return 1
		}
		if *outFile != "" {
			if err := mars.SaveEDIDFile(*outFile, raw); err != nil {
				fmt.Fprintf(os.Stderr, "SaveEDIDFile failed: %v\n", err)
				return 1
			}
			fmt.Printf("Saved 256-byte EDID to %s\n", *outFile)
		}
		printEDIDInfo(info, cf.jsonOut)
		return 0

	case "generate", "gen":
		fs := flag.NewFlagSet("edid generate", flag.ContinueOnError)
		var cf connFlags
		bindConnFlags(fs, &cf)
		w := fs.Int("w", 1920, "Preferred width")
		h := fs.Int("h", 1080, "Preferred height")
		hz := fs.Float64("hz", 60.0, "Refresh rate Hz")
		name := fs.String("name", "NOVASTAR LED", "EDID monitor name (up to 13 ASCII chars)")
		outFile := fs.String("out", "", "Save generated .edid file")
		doWrite := fs.Bool("write", false, "Write generated EDID directly to sending card (0x08000000)")
		doSave := fs.Bool("save", false, "Save sender parameters to flash after writing")
		if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
			return 2
		}

		raw, err := mars.GenerateEDID(*w, *h, *hz, *name)
		if err != nil {
			fmt.Fprintf(os.Stderr, "GenerateEDID failed: %v\n", err)
			return 2
		}
		info, _ := mars.ParseEDID(raw)
		if *outFile != "" {
			if err := mars.SaveEDIDFile(*outFile, raw); err != nil {
				fmt.Fprintf(os.Stderr, "SaveEDIDFile failed: %v\n", err)
				return 1
			}
			fmt.Printf("Wrote 256-byte VESA EDID to %s\n", *outFile)
		}
		if *doWrite {
			client, _, err := openClient(&cf)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			defer client.Close()
			if err := client.WriteEDID(context.Background(), byte(cf.senderAddr), raw, *doSave); err != nil {
				fmt.Fprintf(os.Stderr, "WriteEDID failed: %v\n", err)
				return 1
			}
			fmt.Printf("Written EDID to sending card (save=%v).\n", *doSave)
		}
		printEDIDInfo(info, cf.jsonOut)
		return 0

	case "write":
		fs := flag.NewFlagSet("edid write", flag.ContinueOnError)
		var cf connFlags
		bindConnFlags(fs, &cf)
		doSave := fs.Bool("save", false, "Save sender parameters to flash")
		if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
			return 2
		}
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct edid write [flags] <file.edid> [--save]")
			return 2
		}
		raw, info, err := mars.LoadEDIDFile(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "LoadEDIDFile failed: %v\n", err)
			return 1
		}
		client, _, err := openClient(&cf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		defer client.Close()
		if err := client.WriteEDID(context.Background(), byte(cf.senderAddr), raw, *doSave); err != nil {
			fmt.Fprintf(os.Stderr, "WriteEDID failed: %v\n", err)
			return 1
		}
		fmt.Printf("Written %s (%dx%d @ %.2f Hz) to sending card (save=%v).\n",
			fs.Arg(0), info.PreferredWidth, info.PreferredHeight, info.RefreshHz, *doSave)
		return 0

	case "inspect":
		fs := flag.NewFlagSet("edid inspect", flag.ContinueOnError)
		jsonOut := fs.Bool("json", false, "Output JSON")
		if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
			return 2
		}
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct edid inspect [--json] <file.edid>")
			return 2
		}
		_, info, err := mars.LoadEDIDFile(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		printEDIDInfo(info, *jsonOut)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown edid subcommand %q\n", sub)
		return 2
	}
}

func printEDIDInfo(info *mars.EDIDInfo, jsonOut bool) {
	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(info)
		return
	}
	fmt.Printf("EDID v%s | Manufacturer: %s (Product 0x%04X) | Name: %s\n",
		info.EDIDVersion, info.Manufacturer, info.ProductCode, info.MonitorName)
	fmt.Printf("Preferred : %dx%d @ %.2f Hz (PixelClock %d kHz, HBlank=%d, VBlank=%d)\n",
		info.PreferredWidth, info.PreferredHeight, info.RefreshHz, info.PixelClockKHz, info.HBlank, info.VBlank)
	fmt.Printf("Checksums : Base=%v | CEA-861 Ext=%v (%d bytes, %d extension(s))\n",
		info.BaseChecksumOK, info.ExtChecksumOK, info.RawLength, info.Extensions)
}

func cmdRcfgxFull(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, `Usage:
  novalct rcfgx inspect  [--json] <file.rcfgx|file.rcfg>
  novalct rcfgx readback [flags] [--port 0 --card 0] [--out cabinet.rcfgx]
  novalct rcfgx send     [flags] <file.rcfgx> [--port 255 --card 65535 --save]`)
		return 2
	}
	sub := strings.ToLower(args[0])
	switch sub {
	case "inspect":
		return cmdRcfgxInspect(args[1:])
	case "readback", "read":
		fs := flag.NewFlagSet("rcfgx readback", flag.ContinueOnError)
		var cf connFlags
		bindConnFlags(fs, &cf)
		outFile := fs.String("out", "", "Export readback config as ZIP .rcfgx file")
		if err := fs.Parse(reorderFlags(fs, args[1:])); err != nil {
			return 2
		}
		client, _, err := openClient(&cf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		defer client.Close()

		port := byte(cf.portAddr)
		card := uint16(cf.scanAddr)
		if port == mars.BroadcastPortAddr {
			port = 0
		}
		if card == mars.BroadcastScannerAddr {
			card = 0
		}
		cfg, err := client.ReadReceivingCardConfig(context.Background(), byte(cf.senderAddr), port, card)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ReadReceivingCardConfig failed: %v\n", err)
			return 1
		}
		if *outFile != "" {
			if err := mars.ExportRcfgx(*outFile, cfg); err != nil {
				fmt.Fprintf(os.Stderr, "ExportRcfgx failed: %v\n", err)
				return 1
			}
			fmt.Printf("Exported receiving card (port=%d card=%d) config to %s\n", port, card, *outFile)
		}
		if cf.jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(cfg)
			return 0
		}
		fmt.Printf("Card    : %s (ModelID 0x%04X) at Port %d / Card %d\n", cfg.ModelName, cfg.ModelID, port, card)
		fmt.Printf("Cabinet : %dx%d px (%dx%d modules of %dx%d)\n",
			cfg.CabinetWidth, cfg.CabinetHeight, cfg.CabinetCols, cfg.CabinetRows, cfg.ModuleWidth, cfg.ModuleHeight)
		fmt.Printf("Driver  : ChipType=0x%02X | Scan=1/%d | OE=%d | Decode=%d | Groups=%d/%d | Gray=%dbit | Ref=%d\n",
			cfg.ChipType, cfg.ScanType, cfg.OEPolarity, cfg.DecodeType, cfg.PhysDataGroups, cfg.LogicDataGroups, cfg.GrayDepth, cfg.RefNumPerVs)
		fmt.Printf("Color   : Gamma=%.1f | GlobalBright=%d | GammaLUT=%d B\n", cfg.Gamma, cfg.GlobalBrightness, len(cfg.GammaTable))
		return 0

	case "send":
		fs := flag.NewFlagSet("rcfgx send", flag.ContinueOnError)
		var cf connFlags
		bindConnFlags(fs, &cf)
		doSave := fs.Bool("save", false, "Save to SPI flash after sending")
		if err := fs.Parse(reorderFlags(fs, args[1:])); err != nil {
			return 2
		}
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct rcfgx send [flags] <file.rcfgx> [--save]")
			return 2
		}
		cfg, _, err := mars.LoadRcfgxForSend(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "LoadRcfgxForSend failed: %v\n", err)
			return 1
		}
		client, _, err := openClient(&cf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		defer client.Close()

		if err := client.SendReceivingCardConfig(context.Background(), byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), cfg, *doSave); err != nil {
			fmt.Fprintf(os.Stderr, "SendReceivingCardConfig failed: %v\n", err)
			return 1
		}
		fmt.Printf("Sent %s (%dx%d, scan 1/%d, gamma %.1f) to receiving card(s) (save=%v).\n",
			fs.Arg(0), cfg.CabinetWidth, cfg.CabinetHeight, cfg.ScanType, cfg.Gamma, *doSave)
		return 0

	default:
		// Backwards-compatible shorthand: `novalct rcfgx path/to/file.rcfgx`
		return cmdRcfgxInspect(args)
	}
}

func cmdRcfgxInspect(args []string) int {
	fs := flag.NewFlagSet("rcfgx inspect", flag.ContinueOnError)
	jsonOut := fs.Bool("json", false, "Output JSON")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "Usage: novalct rcfgx inspect [--json] <file.rcfgx|file.rcfg|Config.xml>")
		return 2
	}
	sum, err := mars.InspectRcfgx(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	if *jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(sum)
		return 0
	}
	fmt.Printf("File    : %s (ZIP archive: %v)\n", sum.FilePath, sum.IsZip)
	if len(sum.Entries) > 0 {
		fmt.Printf("Entries : %d files\n", len(sum.Entries))
		for _, e := range sum.Entries {
			fmt.Printf("  - %-40s %d B\n", e.Name, e.Size)
		}
	}
	if len(sum.Properties) > 0 {
		fmt.Println("\nParsed Properties:")
		keys := make([]string, 0, len(sum.Properties))
		for k := range sum.Properties {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Printf("  %-28s = %s\n", k, sum.Properties[k])
		}
	}
	return 0
}

func cmdServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	listen := fs.String("listen", api.DefaultListenAddr, "HTTP/WebSocket listen address")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return 2
	}

	client, ep, err := openClient(&cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	defer client.Close()

	srv := api.NewServer(*listen, Version, func() (*mars.Client, transport.Endpoint) {
		return client, ep
	})
	bound, err := srv.Start()
	if err != nil {
		fmt.Fprintf(os.Stderr, "API server failed: %v\n", err)
		return 1
	}

	fmt.Printf("NovaLCT Linux HTTP/WebSocket API (%s) listening on http://%s\n", Version, bound)
	fmt.Printf("Connected controller : %s\n", ep.DisplayName())
	fmt.Printf("REST Endpoints       : /api/v1/{health,scan,device/info,screen/topology,screen/brightness,screen/gamma,screen/mode,screen/test,screen/save,sender/dvi,sender/edid,rcfgx/readback,rcfgx/send,monitor}\n")
	fmt.Printf("WebSocket Stream     : ws://%s/ws/events\n", bound)
	fmt.Println("Press Ctrl+C to stop.")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	shutCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Stop(shutCtx)
	return 0
}
