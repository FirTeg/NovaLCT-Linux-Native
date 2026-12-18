package chiplib

import (
	"context"
	"testing"

	"github.com/novalct-linux/novalct/pkg/mars"
)

func TestLoadAllNovaStarChipLibJS(t *testing.T) {
	reg := LoadDefault()
	t.Logf("Loaded %d unique driver ICs from %v (errors: %d)", reg.Count(), reg.DirsLoaded, len(reg.LoadErrors))
	if len(reg.LoadErrors) > 0 {
		for _, e := range reg.LoadErrors {
			t.Logf("  load warning: %s", e)
		}
	}
	if reg.Count() < 100 && len(reg.DirsLoaded) > 0 {
		t.Fatalf("expected >=100 driver ICs from extracted NovaLCT ChipLib, got %d", reg.Count())
	}

	// Verify ICND2153P introspection & JS execution in goja
	p, err := reg.Find("ICND2153P")
	if err != nil {
		t.Fatalf("Find(ICND2153P): %v", err)
	}
	if p.ID != 0x0102 || p.BaseProp.ChannelCnt != 16 || !p.BaseProp.IsPWMChip {
		t.Fatalf("unexpected ICND2153P metadata: %+v", p)
	}
	// Execute real JS resetRegValue + updateRegisterByGain when external ChipLib files are loaded
	if p.Dialect != "builtin" {
		if len(p.GainInfo.Steps) != 64 {
			t.Fatalf("expected 64 current gain steps for ICND2153P, got %d", len(p.GainInfo.Steps))
		}
		resetGroups, err := reg.ResetRegisters("ICND2153P", 16, 32, nil)
		if err != nil {
			t.Fatalf("ResetRegisters(ICND2153P): %v", err)
		}
		if len(resetGroups) == 0 {
			t.Fatalf("expected non-empty register groups from resetRegValue")
		}
		// Bit 8..12 should carry ScanCnt-1 = 15 (0x0F00)
		if (resetGroups[0].R & 0x1F00) != (15 << 8) {
			t.Fatalf("expected scan bits 0x0F00 in reg[0].R, got 0x%04X", resetGroups[0].R)
		}

		upd, _, err := reg.UpdateRegisterByGain("ICND2153P", 0x20, 0x1E, 0x1A, resetGroups)
		if err != nil {
			t.Fatalf("UpdateRegisterByGain(ICND2153P): %v", err)
		}
		if len(upd) == 0 {
			t.Fatalf("expected updated groups")
		}
	}
}

func TestLoadAll42NRFFilesAndApplyToSimulator(t *testing.T) {
	files := DiscoverNRFFiles()
	t.Logf("Discovered %d .nrf files", len(files))
	if len(files) == 0 {
		t.Skip("no .nrf files found in search dirs")
	}

	var first *NRFProfile
	for _, f := range files {
		prof, err := LoadNRF(f)
		if err != nil {
			t.Errorf("LoadNRF(%s) failed: %v", f, err)
			continue
		}
		if prof.Width <= 0 || prof.Height <= 0 {
			t.Errorf("NRF %s invalid dimensions %dx%d", prof.Name, prof.Width, prof.Height)
		}
		if first == nil {
			first = prof
		}
	}
	if first == nil {
		t.Fatalf("no valid NRF profiles parsed")
	}
	t.Logf("Sample NRF %s: %dx%d (%dx%d modules), scan=1/%d, gray=%dbit, ref=%d, regGroups=%d",
		first.Name, first.Width, first.Height, first.ModuleCols, first.ModuleRows,
		first.LampBoards[0].ScanCount, first.CapabilityParam.GrayDepth,
		first.CapabilityParam.RefNumPerVs, len(first.RegValueGroups))

	// Convert NRF -> ReceivingCardConfig and flash onto MSD300Simulator!
	sim := mars.NewMSD300Simulator()
	defer sim.Close()
	cli := mars.NewClient(sim)
	defer cli.Close()

	rc := first.ToReceivingCardConfig(0xA8)
	if err := cli.SendReceivingCardConfig(context.Background(), 0, 0, 0, rc, true); err != nil {
		t.Fatalf("SendReceivingCardConfig from NRF failed: %v", err)
	}
	got, err := cli.ReadReceivingCardConfig(context.Background(), 0, 0, 0)
	if err != nil {
		t.Fatalf("ReadReceivingCardConfig after NRF apply: %v", err)
	}
	if int(got.CabinetWidth) != first.Width || int(got.CabinetHeight) != first.Height {
		t.Fatalf("cabinet size mismatch after NRF apply: got %dx%d, want %dx%d",
			got.CabinetWidth, got.CabinetHeight, first.Width, first.Height)
	}
}
