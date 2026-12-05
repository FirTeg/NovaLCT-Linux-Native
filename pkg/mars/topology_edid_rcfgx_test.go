package mars

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestScreenTopologyRoundTrip(t *testing.T) {
	sim := NewMSD300Simulator()
	client := NewClient(sim, WithTimeout(500*time.Millisecond), WithRetries(1))
	defer client.Close()
	ctx := context.Background()

	// Read default 2x2 topology seeded on MSD300 simulator
	initial, err := client.ReadScreenTopology(ctx, 0)
	if err != nil {
		t.Fatalf("ReadScreenTopology failed: %v", err)
	}
	if len(initial.Cabinets) != 4 {
		t.Fatalf("expected 4 cabinets, got %d", len(initial.Cabinets))
	}
	w, h := initial.TotalBounds()
	if w != 512 || h != 512 {
		t.Fatalf("expected 512x512 wall, got %dx%d", w, h)
	}

	// Generate a new 1x4 horizontal snake across 2 ports with port 1 set as Slave redundancy
	topo := GenerateRegularTopology(0, 1, 4, 192, 192, 2, RouteTopLeftHorizSnake)
	topo.Ports[1].IsSlave = true
	topo.DeviceSlave = true

	if err := client.SendScreenTopology(ctx, topo, true); err != nil {
		t.Fatalf("SendScreenTopology failed: %v", err)
	}

	// Read back from simulator and verify coordinates, port areas, redundancy
	got, err := client.ReadScreenTopology(ctx, 0)
	if err != nil {
		t.Fatalf("ReadScreenTopology readback failed: %v", err)
	}
	if !got.DeviceSlave {
		t.Fatalf("expected DeviceSlave=true after write")
	}
	if !got.Ports[1].IsSlave {
		t.Fatalf("expected Port 1 IsSlave=true")
	}
	if got.Ports[0].Width != 384 || got.Ports[0].Height != 192 {
		t.Fatalf("unexpected Port 0 bounds: %+v", got.Ports[0])
	}
	if got.Ports[1].OffsetX != 384 || got.Ports[1].Width != 384 {
		t.Fatalf("unexpected Port 1 bounds: %+v", got.Ports[1])
	}

	// File persistence round-trip
	tmpPath := filepath.Join(t.TempDir(), "wall.scr.json")
	if err := SaveTopologyFile(tmpPath, got); err != nil {
		t.Fatalf("SaveTopologyFile: %v", err)
	}
	loaded, err := LoadTopologyFile(tmpPath)
	if err != nil {
		t.Fatalf("LoadTopologyFile: %v", err)
	}
	if len(loaded.Cabinets) != 4 {
		t.Fatalf("expected 4 loaded cabinets, got %d", len(loaded.Cabinets))
	}
}

func TestDVIConfigAndEDIDRoundTrip(t *testing.T) {
	sim := NewMSD300Simulator()
	client := NewClient(sim, WithTimeout(500*time.Millisecond), WithRetries(1))
	defer client.Close()
	ctx := context.Background()

	// Write & read back DVI config
	wantDVI := DVIConfig{
		VideoSource:   1,
		Width:         1280,
		Height:        720,
		OffsetX:       64,
		OffsetY:       32,
		RealWidth:     1280,
		VirtualMap:    1,
		MirrorDisplay: 2,
		Enable18Bit:   true,
	}
	if err := client.WriteDVIConfig(ctx, 0, wantDVI, true); err != nil {
		t.Fatalf("WriteDVIConfig: %v", err)
	}
	gotDVI, err := client.ReadDVIConfig(ctx, 0)
	if err != nil {
		t.Fatalf("ReadDVIConfig: %v", err)
	}
	if gotDVI.Width != 1280 || gotDVI.Height != 720 || gotDVI.OffsetX != 64 || gotDVI.OffsetY != 32 || !gotDVI.Enable18Bit || gotDVI.MirrorDisplay != 2 {
		t.Fatalf("DVI mismatch: %+v", gotDVI)
	}

	// Generate custom LED wall EDID (1024x512@60Hz), write to sender, read back
	edidRaw, err := GenerateEDID(1024, 512, 60.0, "MSD300 WALL")
	if err != nil {
		t.Fatalf("GenerateEDID: %v", err)
	}
	parsed, err := ParseEDID(edidRaw)
	if err != nil {
		t.Fatalf("ParseEDID: %v", err)
	}
	if !parsed.BaseChecksumOK || !parsed.ExtChecksumOK {
		t.Fatalf("EDID checksums invalid: %+v", parsed)
	}
	if parsed.PreferredWidth != 1024 || parsed.PreferredHeight != 512 || parsed.Manufacturer != "NVS" {
		t.Fatalf("EDID fields mismatch: %+v", parsed)
	}

	if err := client.WriteEDID(ctx, 0, edidRaw, true); err != nil {
		t.Fatalf("WriteEDID: %v", err)
	}
	_, readInfo, err := client.ReadEDID(ctx, 0)
	if err != nil {
		t.Fatalf("ReadEDID: %v", err)
	}
	if readInfo.PreferredWidth != 1024 || readInfo.PreferredHeight != 512 || readInfo.MonitorName != "MSD300 WALL" {
		t.Fatalf("EDID readback mismatch: %+v", readInfo)
	}

	// Validate parsing a real NovaStar .edid file if extracted directory is present
	realEDID := filepath.Join("..", "..", "..", "extracted", "app", "Bin", "CommonData", "EDID_File", "EDID_HDMI.edid")
	if _, err := os.Stat(realEDID); err == nil {
		_, realInfo, err := LoadEDIDFile(realEDID)
		if err != nil {
			t.Fatalf("LoadEDIDFile real EDID_HDMI.edid failed: %v", err)
		}
		if realInfo.PreferredWidth != 1920 || realInfo.PreferredHeight != 1080 || !realInfo.BaseChecksumOK {
			t.Fatalf("real EDID_HDMI.edid parsed unexpectedly: %+v", realInfo)
		}
	}
}

func TestRcfgxReadbackExportAndSend(t *testing.T) {
	sim := NewMSD300Simulator()
	client := NewClient(sim, WithTimeout(500*time.Millisecond), WithRetries(1))
	defer client.Close()
	ctx := context.Background()

	// Read full ReceivingCardConfig from card (0, 0)
	cfg, err := client.ReadReceivingCardConfig(ctx, 0, 0, 0)
	if err != nil {
		t.Fatalf("ReadReceivingCardConfig: %v", err)
	}
	if cfg.CabinetWidth != 256 || cfg.CabinetHeight != 256 || len(cfg.GammaTable) != 1536 {
		t.Fatalf("unexpected initial cfg: W=%d H=%d gammaLen=%d", cfg.CabinetWidth, cfg.CabinetHeight, len(cfg.GammaTable))
	}

	// Modify parameters and export as .rcfgx ZIP archive
	cfg.CabinetWidth = 192
	cfg.CabinetHeight = 384
	cfg.ScanType = 32
	cfg.Gamma = 2.4
	rcfgxPath := filepath.Join(t.TempDir(), "test_cabinet.rcfgx")
	if err := ExportRcfgx(rcfgxPath, cfg); err != nil {
		t.Fatalf("ExportRcfgx: %v", err)
	}

	// Reload .rcfgx and send to card (1, 1) with SPI flash save
	loadedCfg, sum, err := LoadRcfgxForSend(rcfgxPath)
	if err != nil {
		t.Fatalf("LoadRcfgxForSend: %v", err)
	}
	if !sum.IsZip || loadedCfg.CabinetWidth != 192 || loadedCfg.CabinetHeight != 384 || loadedCfg.ScanType != 32 {
		t.Fatalf("loaded .rcfgx mismatch: %+v", loadedCfg)
	}

	if err := client.SendReceivingCardConfig(ctx, 0, 1, 1, loadedCfg, true); err != nil {
		t.Fatalf("SendReceivingCardConfig: %v", err)
	}

	// Verify hardware readback on card (1, 1)
	rb, err := client.ReadReceivingCardConfig(ctx, 0, 1, 1)
	if err != nil {
		t.Fatalf("ReadReceivingCardConfig verify: %v", err)
	}
	if rb.CabinetWidth != 192 || rb.CabinetHeight != 384 || rb.ScanType != 32 || rb.Gamma < 2.39 || rb.Gamma > 2.41 {
		t.Fatalf("readback verify mismatch: %+v", rb)
	}
}
