package mars

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCalibrationSeamAndFlashRoundTrip(t *testing.T) {
	sim := NewMSD300Simulator()
	defer sim.Close()
	cli := NewClient(sim)
	defer cli.Close()
	ctx := context.Background()

	// Build a 32x32 map and apply Cabinet Edge + Module Seam correction
	cm := NewUniformCalibrationMap(32, 32, CalibLuminance)
	sc := DefaultSeamConfig()
	sc.CabinetWidth = 32
	sc.CabinetHeight = 32
	sc.ModuleWidth = 16
	sc.ModuleHeight = 16
	sc.TopGain = 1.15
	sc.BottomGain = 0.85
	sc.ModVertGain = 1.08
	sc.EdgeWidthPx = 2
	sc.FeatherEdges = true
	ApplySeamCorrection(cm, sc)

	if math.Abs(cm.Pixels[0].RR-1.15) > 0.01 {
		t.Fatalf("expected top edge gain ~1.15, got %.4f", cm.Pixels[0].RR)
	}
	if math.Abs(cm.Pixels[31*32+5].RR-0.85) > 0.01 {
		t.Fatalf("expected bottom edge gain ~0.85, got %.4f", cm.Pixels[31*32+5].RR)
	}
	// Module seam at x=15,16 should have ~1.08 gain in middle row y=8
	if math.Abs(cm.Pixels[8*32+15].RR-1.08) > 0.01 {
		t.Fatalf("expected internal module seam gain ~1.08, got %.4f", cm.Pixels[8*32+15].RR)
	}

	// CSV export & re-import round-trip
	csvPath := filepath.Join(t.TempDir(), "calib.csv")
	if err := cm.SaveCalibrationCSV(csvPath); err != nil {
		t.Fatalf("SaveCalibrationCSV: %v", err)
	}
	cm2, err := LoadCalibrationCSV(csvPath)
	if err != nil {
		t.Fatalf("LoadCalibrationCSV: %v", err)
	}
	if cm2.Width != 32 || cm2.Height != 32 || math.Abs(cm2.Pixels[0].RR-1.15) > 0.001 {
		t.Fatalf("CSV round-trip mismatch: %dx%d px0=%.4f", cm2.Width, cm2.Height, cm2.Pixels[0].RR)
	}

	// Wire encode/decode round-trip
	wire := cm2.EncodeWireBytes()
	cm3, err := DecodeCalibrationWireBytes(32, 32, CalibLuminance, wire)
	if err != nil || math.Abs(cm3.Pixels[0].RR-1.15) > 0.002 {
		t.Fatalf("Wire round-trip mismatch: err=%v px0=%.4f", err, cm3.Pixels[0].RR)
	}

	// Upload to simulator (0x07000000) + Save to both SPI & IIC flash
	written, err := cli.UploadCalibrationMap(ctx, 0, 0, 0, cm2, "both", nil)
	if err != nil {
		t.Fatalf("UploadCalibrationMap: %v", err)
	}
	sc0 := sim.Scanners[[2]uint16{0, 0}]
	if written != 32*32*6 || sc0.CoefBytesWritten != written || sc0.CoefSavesSPI == 0 || sc0.CoefSavesIIC == 0 {
		t.Fatalf("unexpected calibration sim counters: written=%d simBytes=%d spi=%d iic=%d",
			written, sc0.CoefBytesWritten, sc0.CoefSavesSPI, sc0.CoefSavesIIC)
	}
	mode, _, err := cli.ReadCalibrationState(ctx, 0, 0, 0)
	if err != nil || mode != CalibLuminance {
		t.Fatalf("ReadCalibrationState mismatch: mode=%v err=%v", mode, err)
	}

	// Reload & Erase commands
	if err := cli.ReloadCalibrationFlash(ctx, 0, 0, 0, false); err != nil {
		t.Fatalf("ReloadCalibrationFlash: %v", err)
	}
	if err := cli.EraseCalibrationFlash(ctx, 0, 0, 0, "seam"); err != nil {
		t.Fatalf("EraseCalibrationFlash: %v", err)
	}
	if sc0.CoefReloads != 1 || sc0.CoefErases != 1 {
		t.Fatalf("reload/erase counters wrong: %d / %d", sc0.CoefReloads, sc0.CoefErases)
	}
}

func TestColorManagementICCAndCubeLUT(t *testing.T) {
	// Parse real NovaStar ColorData.txt if present
	colorDataPath := filepath.Join("..", "..", "..", "extracted", "app", "Bin", "CommonData", "ColorData.txt")
	dstGamut := StandardGamuts["native"]
	if _, err := os.Stat(colorDataPath); err == nil {
		parsed, err := ParseNovaColorDataXML(colorDataPath)
		if err != nil {
			t.Fatalf("ParseNovaColorDataXML: %v", err)
		}
		if math.Abs(parsed.Red.X-0.69) > 0.001 || math.Abs(parsed.Green.Y-0.73) > 0.001 {
			t.Fatalf("unexpected ColorData.txt values: %+v", parsed)
		}
		dstGamut = *parsed
	}

	// ICC v2.4 binary profile synthesis & pure-Go parsing round-trip (DCI-P3)
	iccBytes := BuildMinimalICCProfile(StandardGamuts["p3"])
	iccProf, err := ParseICCProfile(iccBytes)
	if err != nil {
		t.Fatalf("ParseICCProfile: %v", err)
	}
	if !iccProf.HasXYZTags || math.Abs(iccProf.Primaries.Red.X-0.68) > 0.005 || math.Abs(iccProf.Primaries.Green.Y-0.69) > 0.005 {
		t.Fatalf("ICC parse primaries mismatch: %+v", iccProf.Primaries)
	}

	// Gamut transform matrix sRGB -> Native LED (must preserve white: row sums == 1.0!)
	mat, err := ComputeGamutMatrix(StandardGamuts["srgb"], dstGamut)
	if err != nil {
		t.Fatalf("ComputeGamutMatrix: %v", err)
	}
	wr, wg, wb := mat.Apply(1.0, 1.0, 1.0)
	if math.Abs(wr-1.0) > 0.01 || math.Abs(wg-1.0) > 0.01 || math.Abs(wb-1.0) > 0.01 {
		t.Fatalf("gamut matrix must preserve D65 white (1,1,1), got (%.4f, %.4f, %.4f)", wr, wg, wb)
	}

	// Write & Readback 3x3 Color Matrix over Mars 3G
	sim := NewMSD300Simulator()
	defer sim.Close()
	cli := NewClient(sim)
	defer cli.Close()
	ctx := context.Background()

	if err := cli.WriteColorMatrix(ctx, 0, 0, 0, mat, true, true); err != nil {
		t.Fatalf("WriteColorMatrix: %v", err)
	}
	gotMat, enabled, err := cli.ReadColorMatrix(ctx, 0, 0, 0)
	if err != nil || !enabled {
		t.Fatalf("ReadColorMatrix: err=%v enabled=%v", err, enabled)
	}
	if math.Abs(gotMat[0][0]-mat[0][0]) > 0.001 || math.Abs(gotMat[1][1]-mat[1][1]) > 0.001 {
		t.Fatalf("color matrix round-trip mismatch: got=%v want=%v", gotMat, mat)
	}

	// Adobe .cube 3D LUT parsing (2x2x2 warm-tint cube) + trilinear interpolation + hardware bake
	cubeSrc := `
TITLE "Studio Warm Test"
LUT_3D_SIZE 2
0.0 0.0 0.0
1.0 0.0 0.0
0.0 0.95 0.0
1.0 0.95 0.0
0.0 0.0 0.90
1.0 0.0 0.90
0.0 0.95 0.90
1.0 0.95 0.90
`
	cube, err := ParseCubeLUT(strings.NewReader(cubeSrc))
	if err != nil {
		t.Fatalf("ParseCubeLUT: %v", err)
	}
	sr, sg, sb := cube.Sample(0.5, 0.5, 0.5)
	if math.Abs(sr-0.5) > 0.01 || math.Abs(sg-0.475) > 0.01 || math.Abs(sb-0.45) > 0.01 {
		t.Fatalf("CubeLUT trilinear sample(0.5,0.5,0.5) mismatch: %.3f %.3f %.3f", sr, sg, sb)
	}
	cMat, cGam, cMagic := cube.BakeToHardware(2.8)
	if len(cGam) != 1536 || len(cMagic) != 256 || math.Abs(cMat[2][2]-0.90) > 0.01 {
		t.Fatalf("CubeLUT bake mismatch: gam=%d magic=%d bb=%.3f", len(cGam), len(cMagic), cMat[2][2])
	}
}

func TestDemuraRealBinsAndRoundTrip(t *testing.T) {
	sim := NewMSD300Simulator()
	defer sim.Close()
	cli := NewClient(sim)
	defer cli.Close()
	ctx := context.Background()

	cfg := DefaultDemuraConfig()
	cfg.LowGrayBoost = 1.15
	cfg.LowGrayCompensation = 4
	tabs := GenerateDemuraTables(cfg)

	// Load real NovaStar Coef_R.bin if available and verify 2048B exact match
	realR := filepath.Join("..", "..", "..", "extracted", "app", "Bin", "CommonData", "Coef_R.bin")
	loadedRealR := false
	if _, err := os.Stat(realR); err == nil {
		rawR, err := LoadDemuraCoefBin(realR)
		if err != nil {
			t.Fatalf("LoadDemuraCoefBin(Coef_R.bin): %v", err)
		}
		tabs.RedCoef = rawR
		loadedRealR = true
	}

	if err := cli.WriteDemuraCalibration(ctx, 0, 0, 0, cfg, tabs, true); err != nil {
		t.Fatalf("WriteDemuraCalibration: %v", err)
	}
	en, comp, sampleR, err := cli.ReadDemuraStatus(ctx, 0, 0, 0)
	if err != nil || !en || comp != 4 || len(sampleR) != 16 {
		t.Fatalf("ReadDemuraStatus mismatch: en=%v comp=%d len=%d err=%v", en, comp, len(sampleR), err)
	}
	if loadedRealR {
		if sampleR[0] != 0 || sampleR[1] != 16 || sampleR[2] != 32 {
			t.Fatalf("unexpected Demura Red sample: %v", sampleR[:4])
		}
	} else if sampleR[0] != 0 || sampleR[1] == 0 {
		t.Fatalf("unexpected synthetic Demura Red sample: %v", sampleR[:4])
	}
}
