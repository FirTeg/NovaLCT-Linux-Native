package mars

import (
	"context"
	"testing"
)

func TestGammaLUTAndOETableRoundTrip(t *testing.T) {
	sim := NewMSD300Simulator()
	defer sim.Close()
	cli := NewClient(sim)
	defer cli.Close()
	ctx := context.Background()

	// Custom 16-bit RGB Gamma LUT with per-channel gamma & low-gray lift
	gp := GammaCurveParams{
		Gamma:           2.6,
		MaxOutput:       65535,
		LowGrayOffset:   6,
		PerChannelGamma: [3]float64{2.6, 2.7, 2.8},
		PerChannelGain:  [3]float64{1.0, 0.96, 0.92},
	}
	lut, curves := GenerateGammaLUT16(gp)
	if len(lut) != 1536 {
		t.Fatalf("expected 1536B LUT, got %d", len(lut))
	}
	if curves[0][0] != 0 || curves[0][255] != 65535 || curves[2][255] >= curves[0][255] {
		t.Fatalf("unexpected gamma endpoints: R[255]=%d B[255]=%d", curves[0][255], curves[2][255])
	}
	if curves[0][1] == 0 {
		t.Fatalf("expected non-zero low-gray lifted code at index 1")
	}

	if err := cli.WriteGammaLUT(ctx, 0, 0, 0, lut, true); err != nil {
		t.Fatalf("WriteGammaLUT: %v", err)
	}
	gotCurves, _, err := cli.ReadGammaLUT(ctx, 0, 0, 0)
	if err != nil {
		t.Fatalf("ReadGammaLUT: %v", err)
	}
	if gotCurves[1][128] != curves[1][128] || gotCurves[2][255] != curves[2][255] {
		t.Fatalf("Gamma LUT round-trip mismatch")
	}

	// Legacy 512B & Extended 1024B OE Table round-trip
	oe512, pulses512 := GenerateOETable(DefaultOEParams())
	if len(oe512) != 512 || len(pulses512) != 256 {
		t.Fatalf("unexpected 512B OE table size: %d/%d", len(oe512), len(pulses512))
	}
	if err := cli.WriteOETable(ctx, 0, 0, 0, oe512, false, false); err != nil {
		t.Fatalf("WriteOETable(512): %v", err)
	}
	_, gotP512, err := cli.ReadOETable(ctx, 0, 0, 0, false)
	if err != nil || gotP512[0] != pulses512[0] || gotP512[13] != pulses512[13] {
		t.Fatalf("OE 512B round-trip mismatch: err=%v", err)
	}

	pExt := DefaultOEParams()
	pExt.Extended1024 = true
	oe1024, pulses1024 := GenerateOETable(pExt)
	if err := cli.WriteOETable(ctx, 0, 0, 0, oe1024, true, true); err != nil {
		t.Fatalf("WriteOETable(1024): %v", err)
	}
	_, gotP1024, err := cli.ReadOETable(ctx, 0, 0, 0, true)
	if err != nil || len(gotP1024) != 512 || gotP1024[100] != pulses1024[100] {
		t.Fatalf("OE 1024B round-trip mismatch: err=%v len=%d", err, len(gotP1024))
	}
}

func TestSmartSettingWizardEndToEnd(t *testing.T) {
	sim := NewMSD300Simulator()
	defer sim.Close()
	cli := NewClient(sim)
	defer cli.Close()
	ctx := context.Background()

	// Enter Smart Setting visual probe mode
	if err := cli.EnterSmartSetMode(ctx, 0, 0, 0); err != nil {
		t.Fatalf("EnterSmartSetMode: %v", err)
	}
	if sim.Scanners[[2]uint16{0, 0}].SmartSetMode != 0x01 {
		t.Fatalf("expected SmartSetMode=1 on simulator")
	}

	// Derive 1/16 scan ratio for 64px module, 2 groups, 2 lit rows per group
	if got := DeriveScanRatio(64, 2, 2); got != 16 {
		t.Fatalf("DeriveScanRatio(64,2,2) = %d, want 16", got)
	}

	// Apply full Smart Setting (512B params + 1664B ModuleRunLine + 2048B ScanBoardRunLine + 1536B Gamma + 512B OE + Save)
	cfg := DefaultSmartSettingConfig()
	cfg.ModuleWidth = 80
	cfg.ModuleHeight = 40
	cfg.CabinetCols = 2
	cfg.CabinetRows = 4
	cfg.ModuleGroups = 2
	cfg.ScanRatio = 10
	cfg.RGBOrder = "GRB"

	rc, err := cli.ApplySmartSetting(ctx, 0, 0, 0, cfg, true)
	if err != nil {
		t.Fatalf("ApplySmartSetting failed: %v", err)
	}
	if rc.CabinetWidth != 160 || rc.CabinetHeight != 160 {
		t.Fatalf("unexpected smartset cabinet size: %dx%d", rc.CabinetWidth, rc.CabinetHeight)
	}

	sc0 := sim.Scanners[[2]uint16{0, 0}]
	if sc0.SmartSetMode != 0x00 || !sc0.SavedFlash || sc0.GenLinearRunLineCount == 0 {
		t.Fatalf("smartset finalize flags wrong: mode=%d saved=%v genLinear=%d",
			sc0.SmartSetMode, sc0.SavedFlash, sc0.GenLinearRunLineCount)
	}
	if sc0.Width != 160 || sc0.Height != 160 || sc0.ScanRatio != 10 {
		t.Fatalf("simulator params mismatch after smartset: %dx%d scan=%d", sc0.Width, sc0.Height, sc0.ScanRatio)
	}
}
