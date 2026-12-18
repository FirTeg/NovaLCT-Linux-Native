package mars

import (
	"archive/zip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestFunctionCardControl(t *testing.T) {
	sim := NewMSD300Simulator()
	defer sim.Close()
	cli := NewClient(sim)
	defer cli.Close()
	ctx := context.Background()

	fc, err := cli.ProbeFunctionCard(ctx, 0, 0, 0)
	if err != nil {
		t.Fatalf("ProbeFunctionCard failed: %v", err)
	}
	if fc.ModelID != 0x3101 || fc.ModelName != "MFN300" {
		t.Fatalf("unexpected function card model: 0x%04X (%s)", fc.ModelID, fc.ModelName)
	}
	if fc.ExtLux != 420 {
		t.Fatalf("expected ExtLux=420, got %d", fc.ExtLux)
	}
	if !fc.Relays[0] || fc.Relays[4] {
		t.Fatalf("unexpected default relay states: %v", fc.Relays)
	}

	// Toggle channel 4 ON and channel 0 OFF
	if err := cli.SetRelayChannel(ctx, 0, 0, 0, 4, true); err != nil {
		t.Fatalf("SetRelayChannel(4, true): %v", err)
	}
	if err := cli.SetRelayChannel(ctx, 0, 0, 0, 0, false); err != nil {
		t.Fatalf("SetRelayChannel(0, false): %v", err)
	}
	fc, _ = cli.ProbeFunctionCard(ctx, 0, 0, 0)
	if fc.Relays[0] || !fc.Relays[4] {
		t.Fatalf("relay state mismatch after toggle: %v", fc.Relays)
	}

	// All relays ON, then OFF
	if err := cli.SetAllRelays(ctx, 0, 0, 0, true); err != nil {
		t.Fatalf("SetAllRelays(true): %v", err)
	}
	fc, _ = cli.ProbeFunctionCard(ctx, 0, 0, 0)
	for i, on := range fc.Relays {
		if !on {
			t.Fatalf("expected relay %d ON after SetAllRelays(true)", i)
		}
	}

	// Power mode + step delay
	if err := cli.SetPowerModeAndDelay(ctx, 0, 0, 0, PowerModeAuto, 5); err != nil {
		t.Fatalf("SetPowerModeAndDelay: %v", err)
	}

	// Write schedules
	var sched [8]RelaySchedule
	for i := 0; i < 8; i++ {
		sched[i] = RelaySchedule{
			Channel:     i,
			OpenHour:    byte(6 + i),
			OpenMinute:  15,
			OpenSecond:  0,
			CloseHour:   23,
			CloseMinute: 30,
			CloseSecond: 0,
		}
	}
	if err := cli.WritePowerSchedules(ctx, 0, 0, 0, sched); err != nil {
		t.Fatalf("WritePowerSchedules: %v", err)
	}

	// Sync RTC
	refTime := time.Date(2026, 12, 4, 14, 35, 12, 0, time.UTC)
	if err := cli.SyncFunctionCardTime(ctx, 0, 0, 0, refTime); err != nil {
		t.Fatalf("SyncFunctionCardTime: %v", err)
	}

	fc2, err := cli.ProbeFunctionCard(ctx, 0, 0, 0)
	if err != nil {
		t.Fatalf("re-probe failed: %v", err)
	}
	if fc2.PowerMode != PowerModeAuto || fc2.StepDelaySec != 5 {
		t.Fatalf("power mode/delay mismatch: %v / %d", fc2.PowerMode, fc2.StepDelaySec)
	}
	if fc2.Schedules[2].OpenHour != 8 || fc2.Schedules[2].OpenMinute != 15 || fc2.Schedules[2].CloseHour != 23 {
		t.Fatalf("schedule round-trip mismatch: %+v", fc2.Schedules[2])
	}
	if fc2.RTCTime != "2026-12-04 14:35:12" {
		t.Fatalf("RTC round-trip mismatch: got %q", fc2.RTCTime)
	}
}

func TestBrightnessScheduleRoundTrip(t *testing.T) {
	sim := NewMSD300Simulator()
	defer sim.Close()
	cli := NewClient(sim)
	defer cli.Close()
	ctx := context.Background()

	bs, err := cli.ReadBrightnessSchedule(ctx, 0)
	if err != nil {
		t.Fatalf("ReadBrightnessSchedule: %v", err)
	}
	if len(bs.Entries) != 3 || bs.EnvLux != 420 {
		t.Fatalf("unexpected default brightness schedule: entries=%d lux=%d", len(bs.Entries), bs.EnvLux)
	}

	custom := &BrightnessSchedule{
		Mode:        BrightModeSchedule,
		EnableGamma: true,
		EnableGain:  true,
		Entries: []BrightnessScheduleEntry{
			{Hour: 6, Minute: 30, Global: 140, Red: 255, Green: 250, Blue: 245, VRed: 255},
			{Hour: 11, Minute: 0, Global: 255, Red: 255, Green: 255, Blue: 255, VRed: 255},
			{Hour: 18, Minute: 45, Global: 160, Red: 255, Green: 240, Blue: 230, VRed: 255},
			{Hour: 22, Minute: 30, Global: 64, Red: 255, Green: 255, Blue: 255, VRed: 255},
		},
	}
	if err := cli.WriteBrightnessSchedule(ctx, 0, custom, true); err != nil {
		t.Fatalf("WriteBrightnessSchedule: %v", err)
	}
	if !sim.SavedSender {
		t.Fatalf("expected SavedSender=true after WriteBrightnessSchedule(save=true)")
	}

	got, err := cli.ReadBrightnessSchedule(ctx, 0)
	if err != nil {
		t.Fatalf("re-read schedule: %v", err)
	}
	if got.Mode != BrightModeSchedule || len(got.Entries) != 4 {
		t.Fatalf("schedule header mismatch: mode=%v len=%d", got.Mode, len(got.Entries))
	}
	if got.Entries[2].Hour != 18 || got.Entries[2].Minute != 45 || got.Entries[2].Global != 160 || got.Entries[2].Blue != 230 {
		t.Fatalf("entry[2] mismatch: %+v", got.Entries[2])
	}
}

func TestDiagnosticsBERAndAlerts(t *testing.T) {
	sim := NewMSD300Simulator()
	defer sim.Close()
	cli := NewClient(sim)
	defer cli.Close()
	ctx := context.Background()

	// Enable BER detection
	if err := cli.SetBERDetection(ctx, 0, 0, 0, true); err != nil {
		t.Fatalf("SetBERDetection: %v", err)
	}

	// Inject faults into simulator card (0, 0)
	sim.mu.Lock()
	sc0 := sim.Scanners[[2]uint16{0, 0}]
	sc0.BERCount = 27
	sc0.BaseTempC = 72.5
	sc0.ModuleStatus[3] = 0x04 // flat cable fault on module #3
	sc0.SmokeAlarm = 1
	sim.mu.Unlock()

	diag, err := cli.ReadScannerDiagnostics(ctx, 0, 0, 0)
	if err != nil {
		t.Fatalf("ReadScannerDiagnostics: %v", err)
	}
	if !diag.BEREnabled || diag.BERCount != 27 {
		t.Fatalf("BER mismatch: en=%v count=%d", diag.BEREnabled, diag.BERCount)
	}
	if diag.FlatCableOK || len(diag.FaultyModules) != 1 || diag.FaultyModules[0] != 3 {
		t.Fatalf("flat cable diagnostics mismatch: ok=%v faulty=%v", diag.FlatCableOK, diag.FaultyModules)
	}
	if !diag.SmokeAlarm || diag.Voltages9[0] < 4.5 || diag.Voltages9[7] < 3.0 {
		t.Fatalf("diagnostics voltage/smoke mismatch: smoke=%v v9=%v", diag.SmokeAlarm, diag.Voltages9)
	}

	// Set up webhook receiver to verify AlertManager delivery
	var whMu sync.Mutex
	var whEvents []AlertEvent
	whCh := make(chan AlertEvent, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ev AlertEvent
		if err := json.NewDecoder(r.Body).Decode(&ev); err == nil {
			whMu.Lock()
			whEvents = append(whEvents, ev)
			whMu.Unlock()
			whCh <- ev
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := DefaultAlertConfig()
	cfg.WebhookURL = srv.URL
	cfg.CooldownSec = 30
	am := NewAlertManager(cfg)

	sender, _ := cli.ProbeSender(ctx, 0)
	triggered := am.Evaluate(sender, []*ScannerDiagnostics{diag}, nil)
	if len(triggered) < 4 {
		t.Fatalf("expected >=4 triggered alerts (HIGH_TEMP, SMOKE, HIGH_BER, FLAT_CABLE), got %d: %+v", len(triggered), triggered)
	}

	// Second immediate evaluation should be deduplicated by cooldown
	triggered2 := am.Evaluate(sender, []*ScannerDiagnostics{diag}, nil)
	if len(triggered2) != 0 {
		t.Fatalf("expected cooldown deduplication (0 new alerts), got %d", len(triggered2))
	}

	// Wait for at least 1 webhook callback
	select {
	case <-whCh:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for webhook delivery")
	}

	// Clear BER and confirm count drops to 0
	if err := cli.ClearBERCount(ctx, 0, 0, 0); err != nil {
		t.Fatalf("ClearBERCount: %v", err)
	}
	_, cnt, err := cli.ReadBERCount(ctx, 0, 0, 0)
	if err != nil || cnt != 0 {
		t.Fatalf("expected BER count 0 after clear, got %d (err=%v)", cnt, err)
	}
}

func TestFirmwareXMLAndZipFlash(t *testing.T) {
	// Parse real NovaLCT V5.9.1 A10SPro_Config.xml if present in workspace
	realXML := filepath.Join("..", "..", "..", "extracted", "app", "Bin", "Config", "A10SPro_Config.xml")
	if _, err := os.Stat(realXML); err == nil {
		pkg, err := LoadFirmwareXML(realXML)
		if err != nil {
			t.Fatalf("LoadFirmwareXML(A10SPro_Config.xml) failed: %v", err)
		}
		if pkg.ModuleID != 0x4802 {
			t.Fatalf("expected A10s Pro ModuleID 0x4802, got 0x%04X", pkg.ModuleID)
		}
		if len(pkg.Files) < 2 {
			t.Fatalf("expected >=2 FileInfo entries in A10SPro_Config.xml, got %d", len(pkg.Files))
		}
		// Verify parsing of dash-separated byte command "2-72" in ScannerMCUSave
		foundDash := false
		for _, f := range pkg.Files {
			for _, cmd := range f.Commands {
				if cmd.DataRaw == "2-72" {
					b, err := cmd.ParseDataBytes()
					if err != nil || len(b) != 2 || b[0] != 2 || b[1] != 72 {
						t.Fatalf("ParseDataBytes(2-72) failed: %v %v", b, err)
					}
					foundDash = true
				}
			}
		}
		if !foundDash {
			t.Fatalf("expected to test 2-72 command parsing in A10SPro_Config.xml")
		}
	}

	// Build a complete synthetic A5s (0x4508 = 17672) firmware ZIP and flash it to simulator
	tmpDir := t.TempDir()
	zipPath := filepath.Join(tmpDir, "A5s_test_fw.zip")
	xmlManifest := `<?xml version="1.0"?>
<DataPackage>
  <BigMarker>Test A5s Firmware</BigMarker>
  <DeviceTypes>Scanner</DeviceTypes>
  <ModuleID>17672</ModuleID>
  <Version>4.7.3.0</Version>
  <EndSendCmd>
    <CommandConfig>
      <CmdName>ScannerMCURestart</CmdName>
      <IsCommonCmd>true</IsCommonCmd>
      <Data>0</Data>
      <Address>16777344</Address>
      <WaitTime>10</WaitTime>
      <ExecuteTimes>1</ExecuteTimes>
    </CommandConfig>
    <CommandConfig>
      <CmdName>ScannerFPGARestart</CmdName>
      <IsCommonCmd>true</IsCommonCmd>
      <Data>0</Data>
      <Address>16777227</Address>
      <WaitTime>10</WaitTime>
      <ExecuteTimes>1</ExecuteTimes>
    </CommandConfig>
  </EndSendCmd>
  <FileInfo>
    <IsSupportBroadcast>true</IsSupportBroadcast>
    <IsMCUFile>true</IsMCUFile>
    <FileLabel>MCU</FileLabel>
    <Version>4.7.3.0</Version>
    <Address>150994944</Address>
    <FileName>a5s_mcu.dat</FileName>
    <CommandConfig>
      <CmdName>SendFileData</CmdName>
      <IsCommonCmd>false</IsCommonCmd>
      <Address>150994944</Address>
    </CommandConfig>
    <CommandConfig>
      <CmdName>ScannerMCUSave</CmdName>
      <IsCommonCmd>true</IsCommonCmd>
      <Data>2-72</Data>
      <Address>16777346</Address>
      <WaitTime>10</WaitTime>
      <ExecuteTimes>1</ExecuteTimes>
    </CommandConfig>
  </FileInfo>
  <FileInfo>
    <IsSupportBroadcast>true</IsSupportBroadcast>
    <IsMCUFile>false</IsMCUFile>
    <FileLabel>FPGA</FileLabel>
    <Version>4.7.3.0</Version>
    <Address>134217728</Address>
    <FileName>a5s_fpga.dat</FileName>
    <CommandConfig>
      <CmdName>SendFileData</CmdName>
      <IsCommonCmd>false</IsCommonCmd>
      <Address>134217728</Address>
    </CommandConfig>
    <CommandConfig>
      <CmdName>ScannerFPGASave</CmdName>
      <IsCommonCmd>true</IsCommonCmd>
      <Data>5</Data>
      <Address>16777228</Address>
      <WaitTime>10</WaitTime>
      <ExecuteTimes>1</ExecuteTimes>
    </CommandConfig>
  </FileInfo>
</DataPackage>`

	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	writeEntry := func(name string, data []byte) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(data)
	}
	writeEntry("A5S_Config.xml", []byte(xmlManifest))
	writeEntry("a5s_mcu.dat", make([]byte, 2048))
	writeEntry("a5s_fpga.dat", make([]byte, 4096))
	_ = zw.Close()
	_ = zf.Close()

	pkg, err := LoadFirmwarePackage(zipPath)
	if err != nil {
		t.Fatalf("LoadFirmwarePackage(zip): %v", err)
	}
	if !pkg.AllPayloadsLoaded() || pkg.TotalPayloadBytes() != 6144 {
		t.Fatalf("zip payload check failed: loaded=%v total=%d", pkg.AllPayloadsLoaded(), pkg.TotalPayloadBytes())
	}

	sim := NewMSD300Simulator()
	defer sim.Close()
	cli := NewClient(sim)
	defer cli.Close()
	ctx := context.Background()

	// Safety interlock check: Port 1 Card 0 is MRV336 (0x4301) != A5s (0x4508)
	if _, err := cli.FlashFirmware(ctx, pkg, 0, 1, 0, FlashOptions{SkipWaitDelays: true}); err == nil {
		t.Fatalf("expected ModelID safety interlock error when flashing A5s firmware onto MRV336")
	}

	// Dry-run against Port 0 Card 0 (A5s = 0x4508) must NOT mutate simulator
	dryRes, err := cli.FlashFirmware(ctx, pkg, 0, 0, 0, FlashOptions{DryRun: true, RebootAfterFlash: true})
	if err != nil {
		t.Fatalf("DryRun FlashFirmware failed: %v", err)
	}
	if !dryRes.DryRun || dryRes.FilesFlashed != 2 || sim.Scanners[[2]uint16{0, 0}].FirmwareBytesWritten != 0 {
		t.Fatalf("DryRun verification failed: res=%+v written=%d", dryRes, sim.Scanners[[2]uint16{0, 0}].FirmwareBytesWritten)
	}

	// Real flash against Port 0 Card 0 (A5s)
	var progressCalls int
	res, err := cli.FlashFirmware(ctx, pkg, 0, 0, 0, FlashOptions{
		SkipWaitDelays:   true,
		RebootAfterFlash: true,
		OnProgress: func(stage string, done, total int64) {
			progressCalls++
		},
	})
	if err != nil {
		t.Fatalf("FlashFirmware failed: %v", err)
	}
	sc0 := sim.Scanners[[2]uint16{0, 0}]
	if res.TotalBytes != 6144 || sc0.FirmwareBytesWritten != 6144 || sc0.FirmwareSaves != 2 || sc0.FirmwareReboots != 2 {
		t.Fatalf("unexpected flash counters: resBytes=%d written=%d saves=%d reboots=%d",
			res.TotalBytes, sc0.FirmwareBytesWritten, sc0.FirmwareSaves, sc0.FirmwareReboots)
	}
	if progressCalls < 20 {
		t.Fatalf("expected frequent chunk progress callbacks, got %d", progressCalls)
	}
}
