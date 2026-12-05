package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/novalct-linux/novalct/pkg/mars"
)

// cmdCalib handles pixel-by-pixel calibration, Edge/Seam (Bright & Dark Line) correction, and SPI/IIC flash ops.
func cmdCalib(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage: novalct calib <subcommand> [flags] [args]

Subcommands:
  status [--port 0 --card 0 --demo]       Read active calibration mode (0x02000051) & source
  mode <off|luma|chroma|full|seam>        Switch calibration / bright-dark-line mode
  seam [--w 256 --h 256 --mod-w 64 --mod-h 64 --top 1.05 --bottom 0.95 --left 1.0 --right 1.0
        --mod-h-gain 1.0 --mod-v-gain 1.0 --edge-px 1 --save spi|iic|both --out seam.csv --demo]
                                          Build Cabinet/Module Seam Correction map & upload to 0x07000000
  upload <file.csv> [--save spi|iic|both] Upload per-pixel calibration CSV to receiving card
  reload [--iic]                          Reload calibration coefficients from SPI or Module IIC Flash
  erase <spi|iic|seam>                    Erase stored calibration or seam coefficients in Flash`)
		return 0
	}

	sub := strings.ToLower(args[0])
	rest := args[1:]

	fs := flag.NewFlagSet("calib "+sub, flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	w := fs.Int("w", 256, "Cabinet width in pixels (for seam)")
	h := fs.Int("h", 256, "Cabinet height in pixels (for seam)")
	modW := fs.Int("mod-w", 64, "Module width in pixels")
	modH := fs.Int("mod-h", 64, "Module height in pixels")
	edgePx := fs.Int("edge-px", 1, "Seam edge thickness in pixels (1..4)")
	topG := fs.Float64("top", 1.0, "Top cabinet border gain (0.50..1.50)")
	botG := fs.Float64("bottom", 1.0, "Bottom cabinet border gain (0.50..1.50)")
	leftG := fs.Float64("left", 1.0, "Left cabinet border gain (0.50..1.50)")
	rightG := fs.Float64("right", 1.0, "Right cabinet border gain (0.50..1.50)")
	modHG := fs.Float64("mod-h-gain", 1.0, "Internal horizontal module seam gain")
	modVG := fs.Float64("mod-v-gain", 1.0, "Internal vertical module seam gain")
	saveTo := fs.String("save", "", "Persist to flash: spi | iic | both")
	outCSV := fs.String("out", "", "Optional CSV export path for generated seam map")
	fromIIC := fs.Bool("iic", false, "Reload from Module IIC Flash instead of SPI Flash")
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
	case "status":
		port, card := cf.unicastPortCard()
		mode, src, err := client.ReadCalibrationState(ctx, byte(cf.senderAddr), port, card)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ReadCalibrationState failed: %v\n", err)
			return 1
		}
		srcName := "SPI Flash"
		if src == 1 {
			srcName = "Module IIC Flash"
		}
		fmt.Printf("Calibration State (Port %d Card %d): Mode=%s (0x%02X) | Source=%s\n", port, card, mode, byte(mode), srcName)
		return 0

	case "mode":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct calib mode [flags] <off|luma|chroma|full|seam>")
			return 2
		}
		m, err := mars.ParseCalibrationMode(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 2
		}
		if err := client.SetCalibrationMode(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), m); err != nil {
			fmt.Fprintf(os.Stderr, "SetCalibrationMode failed: %v\n", err)
			return 1
		}
		fmt.Printf("Calibration mode set to: %s\n", m)
		return 0

	case "seam", "edge":
		sc := mars.SeamConfig{
			CabinetWidth:  *w,
			CabinetHeight: *h,
			ModuleWidth:   *modW,
			ModuleHeight:  *modH,
			EdgeWidthPx:   *edgePx,
			TopGain:       *topG,
			BottomGain:    *botG,
			LeftGain:      *leftG,
			RightGain:     *rightG,
			ModHorizGain:  *modHG,
			ModVertGain:   *modVG,
			FeatherEdges:  true,
		}
		cm := mars.NewUniformCalibrationMap(*w, *h, mars.CalibSeamOnly)
		mars.ApplySeamCorrection(cm, sc)
		if *outCSV != "" {
			if err := cm.SaveCalibrationCSV(*outCSV); err != nil {
				fmt.Fprintf(os.Stderr, "SaveCalibrationCSV failed: %v\n", err)
				return 1
			}
			fmt.Printf("Exported seam calibration map to %s\n", *outCSV)
		}
		n, err := client.UploadCalibrationMap(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), cm, *saveTo, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "UploadCalibrationMap failed: %v\n", err)
			return 1
		}
		fmt.Printf("Uploaded Seam Correction (%dx%d, %d bytes) -> 0x07000000 [Top=%.2f Bot=%.2f L=%.2f R=%.2f ModH=%.2f ModV=%.2f] (save=%q)\n",
			*w, *h, n, *topG, *botG, *leftG, *rightG, *modHG, *modVG, *saveTo)
		return 0

	case "upload":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct calib upload [flags] <calibration.csv>")
			return 2
		}
		cm, err := mars.LoadCalibrationCSV(fs.Arg(0))
		if err != nil {
			fmt.Fprintf(os.Stderr, "LoadCalibrationCSV failed: %v\n", err)
			return 1
		}
		n, err := client.UploadCalibrationMap(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), cm, *saveTo, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "UploadCalibrationMap failed: %v\n", err)
			return 1
		}
		fmt.Printf("Uploaded %s (%dx%d, Mode=%s, %d bytes) -> 0x07000000 (save=%q)\n",
			fs.Arg(0), cm.Width, cm.Height, cm.Mode, n, *saveTo)
		return 0

	case "reload":
		if err := client.ReloadCalibrationFlash(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), *fromIIC); err != nil {
			fmt.Fprintf(os.Stderr, "ReloadCalibrationFlash failed: %v\n", err)
			return 1
		}
		fmt.Printf("Reloaded calibration coefficients (fromIIC=%v)\n", *fromIIC)
		return 0

	case "erase":
		target := "spi"
		if fs.NArg() >= 1 {
			target = fs.Arg(0)
		}
		if err := client.EraseCalibrationFlash(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), target); err != nil {
			fmt.Fprintf(os.Stderr, "EraseCalibrationFlash failed: %v\n", err)
			return 1
		}
		fmt.Printf("Erased calibration flash (%s)\n", target)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown calib subcommand: %q\n", sub)
		return 2
	}
}

// cmdColor handles 3x3 Color Gamut Management, ICC v2/v4 profile inspection/mapping, and .cube 3D LUT baking.
func cmdColor(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage: novalct color <subcommand> [flags] [args]

Subcommands:
  gamut [--src srgb|p3|rec2020|adobe|<file.icc>] [--dst native|<ColorData.txt>]
        [--sat 1.0 --temp 6500 --apply --save --demo]
                                          Compute CIE 1931 Bradford 3x3 gamut transform & apply to HW
  matrix <read|reset> [--demo]            Read active 3x3 color matrix (0x02000063) or reset to identity
  icc inspect <file.icc>                  Parse ICC v2/v4 binary profile (header, XYZ primaries, white point)
  cube apply <file.cube> [--gamma 2.8 --save --demo]
                                          Parse Adobe .cube 1D/3D LUT, bake to Matrix + Gamma LUT & upload`)
		return 0
	}

	sub := strings.ToLower(args[0])
	rest := args[1:]

	fs := flag.NewFlagSet("color "+sub, flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	srcSpec := fs.String("src", "srgb", "Source gamut: srgb|p3|rec2020|adobe or path to .icc file")
	dstSpec := fs.String("dst", "native", "Target LED gamut: native|srgb|p3 or path to NovaStar ColorData.txt")
	sat := fs.Float64("sat", 1.0, "Perceptual saturation multiplier (0.0..2.0)")
	tempK := fs.Float64("temp", 6500, "Target color temperature in Kelvin (2800..10000)")
	gammaVal := fs.Float64("gamma", 2.8, "Target gamma when baking .cube LUT")
	doApply := fs.Bool("apply", false, "Write computed 3x3 matrix to hardware (0x02000063 / 0x02000130)")
	doSave := fs.Bool("save", false, "Save to receiving card SPI flash")
	if err := fs.Parse(reorderFlags(fs, rest)); err != nil {
		return 2
	}

	resolveGamut := func(spec string) (mars.GamutPrimaries, error) {
		low := strings.ToLower(strings.TrimSpace(spec))
		if g, ok := mars.StandardGamuts[low]; ok {
			return g, nil
		}
		ext := strings.ToLower(filepath.Ext(spec))
		if ext == ".icc" || ext == ".icm" {
			prof, err := mars.LoadICCProfile(spec)
			if err != nil {
				return mars.GamutPrimaries{}, err
			}
			return prof.Primaries, nil
		}
		if g, err := mars.ParseNovaColorDataXML(spec); err == nil {
			return *g, nil
		}
		return mars.GamutPrimaries{}, fmt.Errorf("unknown gamut or unreadable profile %q", spec)
	}

	switch sub {
	case "icc":
		if fs.NArg() < 2 || strings.ToLower(fs.Arg(0)) != "inspect" {
			fmt.Fprintln(os.Stderr, "Usage: novalct color icc inspect <profile.icc>")
			return 2
		}
		prof, err := mars.LoadICCProfile(fs.Arg(1))
		if err != nil {
			fmt.Fprintf(os.Stderr, "LoadICCProfile failed: %v\n", err)
			return 1
		}
		if cf.jsonOut {
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(prof)
			return 0
		}
		fmt.Printf("ICC Profile : %s (v%s, Class=%s, Space=%s, PCS=%s)\n",
			prof.Description, prof.Version, prof.DeviceClass, prof.ColorSpace, prof.PCS)
		fmt.Printf("Primaries   : R(%.4f, %.4f)  G(%.4f, %.4f)  B(%.4f, %.4f)  W(%.4f, %.4f)\n",
			prof.Primaries.Red.X, prof.Primaries.Red.Y,
			prof.Primaries.Green.X, prof.Primaries.Green.Y,
			prof.Primaries.Blue.X, prof.Primaries.Blue.Y,
			prof.Primaries.White.X, prof.Primaries.White.Y)
		return 0

	case "gamut":
		srcG, err := resolveGamut(*srcSpec)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Source gamut error: %v\n", err)
			return 1
		}
		dstG, err := resolveGamut(*dstSpec)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Target gamut error: %v\n", err)
			return 1
		}
		mat, err := mars.ComputeGamutMatrix(srcG, dstG)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ComputeGamutMatrix failed: %v\n", err)
			return 1
		}
		mat = mars.ApplySaturationAndTemp(mat, *sat, *tempK)
		fmt.Printf("Color Gamut Transform: %s  ->  %s (Sat=%.2f, Temp=%.0fK)\n", srcG.Name, dstG.Name, *sat, *tempK)
		for r := 0; r < 3; r++ {
			fmt.Printf("  [ %+8.4f  %+8.4f  %+8.4f ]\n", mat[r][0], mat[r][1], mat[r][2])
		}
		if *doApply {
			client, _, err := openClient(&cf)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			defer client.Close()
			if err := client.WriteColorMatrix(context.Background(), byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), mat, true, *doSave); err != nil {
				fmt.Fprintf(os.Stderr, "WriteColorMatrix failed: %v\n", err)
				return 1
			}
			fmt.Printf("Written 3x3 Color Matrix to 0x02000063 & enabled 0x02000130 (saved=%v)\n", *doSave)
		}
		return 0

	case "matrix":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: novalct color matrix [flags] <read|reset>")
			return 2
		}
		client, _, err := openClient(&cf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		defer client.Close()
		ctx := context.Background()

		if strings.EqualFold(fs.Arg(0), "reset") {
			if err := client.WriteColorMatrix(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), mars.IdentityColorMatrix(), false, *doSave); err != nil {
				fmt.Fprintf(os.Stderr, "Reset matrix failed: %v\n", err)
				return 1
			}
			fmt.Println("Color Matrix reset to Identity (color management disabled).")
			return 0
		}
		port, card := cf.unicastPortCard()
		mat, en, err := client.ReadColorMatrix(ctx, byte(cf.senderAddr), port, card)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ReadColorMatrix failed: %v\n", err)
			return 1
		}
		fmt.Printf("Active 3x3 Color Matrix (Port %d Card %d, Enabled=%v):\n", port, card, en)
		for r := 0; r < 3; r++ {
			fmt.Printf("  [ %+8.4f  %+8.4f  %+8.4f ]\n", mat[r][0], mat[r][1], mat[r][2])
		}
		return 0

	case "cube":
		if fs.NArg() < 2 || strings.ToLower(fs.Arg(0)) != "apply" {
			fmt.Fprintln(os.Stderr, "Usage: novalct color cube apply [flags] <look.cube>")
			return 2
		}
		cube, err := mars.LoadCubeLUT(fs.Arg(1))
		if err != nil {
			fmt.Fprintf(os.Stderr, "LoadCubeLUT failed: %v\n", err)
			return 1
		}
		mat, gam1536, magic256 := cube.BakeToHardware(*gammaVal)
		client, _, err := openClient(&cf)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		defer client.Close()
		ctx := context.Background()
		if err := client.WriteColorMatrix(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), mat, true, false); err != nil {
			fmt.Fprintf(os.Stderr, "WriteColorMatrix failed: %v\n", err)
			return 1
		}
		if err := client.WriteGammaLUT(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), gam1536, false); err != nil {
			fmt.Fprintf(os.Stderr, "WriteGammaLUT failed: %v\n", err)
			return 1
		}
		if err := client.WriteReg(ctx, byte(cf.senderAddr), mars.DeviceScanner, byte(cf.portAddr), uint16(cf.scanAddr), mars.RegScannerMagicGrayLut, magic256); err != nil {
			fmt.Fprintf(os.Stderr, "Write MagicGray LUT failed: %v\n", err)
			return 1
		}
		if *doSave {
			if err := client.SaveScannerParams(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr)); err != nil {
				fmt.Fprintf(os.Stderr, "SaveScannerParams failed: %v\n", err)
				return 1
			}
		}
		fmt.Printf("Applied .cube LUT %q (3D=%d, 1D=%d) -> 3x3 Matrix + 1536B Gamma + 256B MagicGray (saved=%v)\n",
			cube.Title, cube.Size3D, cube.Size1D, *doSave)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown color subcommand: %q\n", sub)
		return 2
	}
}

// cmdDemura manages Demura / multi-level low-grayscale uniformity calibration (0x21/22/23000000 + 0x13000000).
func cmdDemura(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println(`Usage: novalct demura <subcommand> [flags]

Subcommands:
  status [--port 0 --card 0 --demo]       Read Demura enable flag, low-gray comp & sample LUT
  enable [--demo]                         Enable GrayScale / Low-Luminance Demura calibration
  disable [--demo]                        Disable GrayScale / Low-Luminance Demura calibration
  generate [--low-boost 1.15 --comp 4 --thresh 4 --r-bin Coef_R.bin --g-bin Coef_G.bin --b-bin Coef_B.bin --apply --save --demo]
                                          Synthesize or load 2048B Coef_*.bin Demura LUTs & flash to HW`)
		return 0
	}

	sub := strings.ToLower(args[0])
	rest := args[1:]

	fs := flag.NewFlagSet("demura "+sub, flag.ContinueOnError)
	var cf connFlags
	bindConnFlags(fs, &cf)
	boost := fs.Float64("low-boost", 1.0, "Low-gray boost multiplier (0.50..2.00)")
	comp := fs.Int("comp", 0, "Low-gray compensation level (0..255)")
	thresh := fs.Int("thresh", 4, "No-correction low-gray threshold")
	rBin := fs.String("r-bin", "", "Optional 2048B NovaStar Coef_R.bin file")
	gBin := fs.String("g-bin", "", "Optional 2048B NovaStar Coef_G.bin file")
	bBin := fs.String("b-bin", "", "Optional 2048B NovaStar Coef_B.bin file")
	doApply := fs.Bool("apply", true, "Upload Demura tables to receiving card")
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
	case "status":
		port, card := cf.unicastPortCard()
		en, cmp, sample, err := client.ReadDemuraStatus(ctx, byte(cf.senderAddr), port, card)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ReadDemuraStatus failed: %v\n", err)
			return 1
		}
		fmt.Printf("Demura Status (Port %d Card %d): Enabled=%v | LowGrayComp=%d | Red LUT[0..7]=%v\n",
			port, card, en, cmp, sample[:min(8, len(sample))])
		return 0

	case "enable", "disable":
		enabled := sub == "enable"
		val := byte(0)
		if enabled {
			val = 1
		}
		if err := client.WriteReg(ctx, byte(cf.senderAddr), mars.DeviceScanner, byte(cf.portAddr), uint16(cf.scanAddr), mars.RegScannerGrayCoefEnable, []byte{val}); err != nil {
			fmt.Fprintf(os.Stderr, "Set GrayCoefEnable failed: %v\n", err)
			return 1
		}
		if err := client.WriteReg(ctx, byte(cf.senderAddr), mars.DeviceScanner, byte(cf.portAddr), uint16(cf.scanAddr), mars.RegScannerLowLumCorrectOn, []byte{val}); err != nil {
			fmt.Fprintf(os.Stderr, "Set LowLumCorrectOn failed: %v\n", err)
			return 1
		}
		fmt.Printf("Demura calibration set to: Enabled=%v\n", enabled)
		return 0

	case "generate", "apply":
		cfg := mars.DefaultDemuraConfig()
		cfg.Enabled = true
		cfg.LowGrayBoost = *boost
		cfg.LowGrayCompensation = clampByte(*comp)
		cfg.NoCorrThreshold = uint16(*thresh)
		tabs := mars.GenerateDemuraTables(cfg)
		if *rBin != "" {
			raw, err := mars.LoadDemuraCoefBin(*rBin)
			if err != nil {
				fmt.Fprintf(os.Stderr, "r-bin error: %v\n", err)
				return 1
			}
			tabs.RedCoef = raw
		}
		if *gBin != "" {
			raw, err := mars.LoadDemuraCoefBin(*gBin)
			if err != nil {
				fmt.Fprintf(os.Stderr, "g-bin error: %v\n", err)
				return 1
			}
			tabs.GreenCoef = raw
		}
		if *bBin != "" {
			raw, err := mars.LoadDemuraCoefBin(*bBin)
			if err != nil {
				fmt.Fprintf(os.Stderr, "b-bin error: %v\n", err)
				return 1
			}
			tabs.BlueCoef = raw
		}
		if *doApply {
			if err := client.WriteDemuraCalibration(ctx, byte(cf.senderAddr), byte(cf.portAddr), uint16(cf.scanAddr), cfg, tabs, *doSave); err != nil {
				fmt.Fprintf(os.Stderr, "WriteDemuraCalibration failed: %v\n", err)
				return 1
			}
		}
		fmt.Printf("Demura Calibration applied (3x2048B GrayScale R/G/B + 1024B LowGray, boost=%.2f, comp=%d, thresh=%d, saved=%v)\n",
			cfg.LowGrayBoost, cfg.LowGrayCompensation, cfg.NoCorrThreshold, *doSave)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown demura subcommand: %q\n", sub)
		return 2
	}
}
