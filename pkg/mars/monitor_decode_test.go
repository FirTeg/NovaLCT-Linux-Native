package mars

import (
	"context"
	"math"
	"testing"
)

func TestDecodeTempNovaLCTWireFormat(t *testing.T) {
	cases := []struct {
		name  string
		bytes []byte
		wantC float64
		valid bool
	}{
		// Real NovaStar receiving card bytes verified against NovaLCT V5.9.1 TGProtocolParser:
		// b[0]: bit7 (0x80) = valid, bit0 (0x01) = negative sign; b[1]: magnitude * 0.5 C.
		{name: "34.5C positive", bytes: []byte{0x80, 0x45}, wantC: 34.5, valid: true},
		{name: "36.0C positive (previously -64C bug)", bytes: []byte{0x80, 0x48}, wantC: 36.0, valid: true},
		{name: "25.0C positive", bytes: []byte{0x80, 0x32}, wantC: 25.0, valid: true},
		{name: "0.0C valid zero", bytes: []byte{0x80, 0x00}, wantC: 0.0, valid: true},
		{name: "-12.5C negative", bytes: []byte{0x81, 0x19}, wantC: -12.5, valid: true},
		{name: "127.5C max positive", bytes: []byte{0x80, 0xFF}, wantC: 127.5, valid: true},
		{name: "invalid bit7 clear", bytes: []byte{0x00, 0x45}, wantC: 0.0, valid: false},
		{name: "all zeros invalid", bytes: []byte{0x00, 0x00}, wantC: 0.0, valid: false},
		{name: "unpopulated 0xFFFF invalid", bytes: []byte{0xFF, 0xFF}, wantC: 0.0, valid: false},
		{name: "short slice", bytes: []byte{0x80}, wantC: 0.0, valid: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := decodeTemp(tc.bytes)
			if ok != tc.valid {
				t.Fatalf("decodeTemp(% X) valid=%v, want %v", tc.bytes, ok, tc.valid)
			}
			if ok && math.Abs(got-tc.wantC) > 1e-9 {
				t.Fatalf("decodeTemp(% X) = %.2f, want %.2f", tc.bytes, got, tc.wantC)
			}
		})
	}

	for _, tempC := range []float64{-25.5, -0.5, 0.0, 22.0, 34.5, 68.5, 127.5} {
		enc := encodeTemp(tempC)
		dec, ok := decodeTemp(enc[:])
		if !ok || math.Abs(dec-tempC) > 1e-9 {
			t.Fatalf("round-trip encodeTemp(%.1f) -> % X -> (%.1f, %v)", tempC, enc, dec, ok)
		}
	}
}

func TestDecodeMonitorTelemetryBytes(t *testing.T) {
	if h, ok := decodeHumidity(0x80 | 45); !ok || h != 45.0 {
		t.Fatalf("decodeHumidity(valid 45%%) = (%.1f, %v)", h, ok)
	}
	if _, ok := decodeHumidity(45); ok {
		t.Fatalf("decodeHumidity(invalid bit7=0) should be invalid")
	}
	if _, ok := decodeHumidity(0xFF); ok {
		t.Fatalf("decodeHumidity(0xFF) should be invalid")
	}

	if v, ok := decodeVoltage(0x80 | 50); !ok || math.Abs(v-5.0) > 1e-9 {
		t.Fatalf("decodeVoltage(valid 5.0V) = (%.2f, %v)", v, ok)
	}
	if _, ok := decodeVoltage(50); ok {
		t.Fatalf("decodeVoltage(invalid bit7=0) should be invalid")
	}

	if alarm, ok := decodeSmoke(0x80); !ok || alarm {
		t.Fatalf("decodeSmoke(0x80) = (alarm=%v, ok=%v), want (false, true)", alarm, ok)
	}
	if alarm, ok := decodeSmoke(0x81); !ok || !alarm {
		t.Fatalf("decodeSmoke(0x81) = (alarm=%v, ok=%v), want (true, true)", alarm, ok)
	}
	if alarm, ok := decodeSmoke(0x00); ok || alarm {
		t.Fatalf("decodeSmoke(0x00) = (alarm=%v, ok=%v), want (false, false)", alarm, ok)
	}
}

func TestReadScannerMonitorRawHardwarePayload(t *testing.T) {
	sim := NewMSD300Simulator()
	defer sim.Close()
	cli := NewClient(sim)
	defer cli.Close()
	ctx := context.Background()

	// Inject raw real-hardware monitoring registers on card (0, 0):
	// -10.5 C ([0x81, 0x15]), 52% RH (0x80|52), 4.9V (0x80|49), monitor card attached (0xFF),
	// smoke sensor valid & OK (0x80), fan0 = 40*50 RPM (0x80|40).
	sim.mu.Lock()
	sc0 := sim.Scanners[[2]uint16{0, 0}]
	sc0.RawRegs[RegScannerTemp] = 0x81
	sc0.RawRegs[RegScannerTemp+1] = 0x15
	sc0.RawRegs[RegScannerHumidity] = 0x80 | 52
	sc0.RawRegs[RegScannerVoltage] = 0x80 | 49
	sc0.RawRegs[RegScannerMonCardFlag] = 0xFF
	sc0.RawRegs[RegScannerMonCardSmoke] = 0x80
	sc0.RawRegs[RegScannerMonCardFans] = 0x80 | 40
	sim.mu.Unlock()

	mon, err := cli.ReadScannerMonitor(ctx, 0, 0, 0)
	if err != nil {
		t.Fatalf("ReadScannerMonitor: %v", err)
	}
	if !mon.TempValid || math.Abs(mon.TemperatureC-(-10.5)) > 1e-9 {
		t.Fatalf("temp = (%.2f, valid=%v), want (-10.5, true)", mon.TemperatureC, mon.TempValid)
	}
	if !mon.HumidityValid || mon.HumidityPct != 52.0 {
		t.Fatalf("humidity = (%.1f, valid=%v), want (52.0, true)", mon.HumidityPct, mon.HumidityValid)
	}
	if !mon.VoltageValid || math.Abs(mon.VoltageV-4.9) > 1e-9 {
		t.Fatalf("voltage = (%.2f, valid=%v), want (4.9, true)", mon.VoltageV, mon.VoltageValid)
	}
	if !mon.MonitorCardFound {
		t.Fatalf("expected MonitorCardFound=true for raw[0x20]=0xFF")
	}
	if !mon.SmokeValid || mon.SmokeAlarm {
		t.Fatalf("smoke = (alarm=%v, valid=%v), want (false, true)", mon.SmokeAlarm, mon.SmokeValid)
	}
	if mon.FanSpeeds[0] != 40 {
		t.Fatalf("fan0 = %d, want 40", mon.FanSpeeds[0])
	}

	// Verify invalid sensor registers do not trigger false alarms in AlertManager
	sim.mu.Lock()
	sc0.RawRegs[RegScannerTemp] = 0x00
	sc0.RawRegs[RegScannerTemp+1] = 0xFE // 127 C raw value, but bit 7 invalid!
	sc0.RawRegs[RegScannerVoltage] = 0x00
	sim.mu.Unlock()

	diag, err := cli.ReadScannerDiagnostics(ctx, 0, 0, 0)
	if err != nil {
		t.Fatalf("ReadScannerDiagnostics: %v", err)
	}
	if diag.TempValid || diag.VoltageValid {
		t.Fatalf("expected TempValid=false VoltageValid=false, got temp=%v volt=%v", diag.TempValid, diag.VoltageValid)
	}
	am := NewAlertManager(DefaultAlertConfig())
	if alerts := am.Evaluate(nil, []*ScannerDiagnostics{diag}, nil); len(alerts) != 0 {
		t.Fatalf("expected 0 alerts for invalid sensors, got %+v", alerts)
	}
}
