package mars

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func TestPacketEncodeDecodeReadRequest(t *testing.T) {
	req := &Packet{
		SrcAddr:       SourcePCAddr,
		DstAddr:       0x00,
		DeviceType:    DeviceSender,
		PortAddr:      0x00,
		ScanBoardAddr: 0x0000,
		Op:            OpRead,
		SerialNum:     0x01,
		RegAddr:       RegSenderModelID, // 0x00000002
		ReadLen:       2,
	}

	raw, err := req.Encode()
	if err != nil {
		t.Fatalf("Encode error: %v", err)
	}
	if len(raw) != MinFrameSize {
		t.Fatalf("expected %d bytes, got %d", MinFrameSize, len(raw))
	}
	if raw[0] != 0x55 || raw[1] != 0xAA {
		t.Fatalf("bad preamble: %X %X", raw[0], raw[1])
	}
	if raw[12] != 0x02 || raw[13] != 0x00 || raw[14] != 0x00 || raw[15] != 0x00 {
		t.Fatalf("bad reg addr LE bytes: %X", raw[12:16])
	}
	if raw[16] != 0x02 || raw[17] != 0x00 {
		t.Fatalf("bad read len LE bytes: %X", raw[16:18])
	}

	dec, err := Decode(raw)
	if err != nil {
		t.Fatalf("Decode error: %v", err)
	}
	if dec.IsReply || dec.Op != OpRead || dec.RegAddr != RegSenderModelID || dec.ReadLen != 2 {
		t.Fatalf("decoded mismatch: %+v", dec)
	}

	// Corrupt checksum byte and confirm rejection
	raw[len(raw)-1] ^= 0x01
	if _, err := Decode(raw); err == nil {
		t.Fatalf("expected checksum error on corrupted frame")
	}
}

func TestStreamParserFragmentedAndNoisy(t *testing.T) {
	p1 := &Packet{
		IsReply:       true,
		Ack:           AckOK,
		SerialNum:     7,
		SrcAddr:       0x00,
		DstAddr:       SourcePCAddr,
		DeviceType:    DeviceScanner,
		PortAddr:      1,
		ScanBoardAddr: 2,
		Op:            OpRead,
		RegAddr:       RegScannerGlobalBright,
		Data:          []byte{0xCC, 0xFF, 0xEE, 0xDD, 0xFF},
	}
	p2 := &Packet{
		IsReply:    true,
		Ack:        AckOK,
		SerialNum:  8,
		SrcAddr:    0x00,
		DstAddr:    SourcePCAddr,
		DeviceType: DeviceSender,
		Op:         OpWrite,
		RegAddr:    RegSenderSaveParams,
	}
	b1, _ := p1.Encode()
	b2, _ := p2.Encode()

	// Combine leading garbage + false preamble + b1 + garbage + b2
	stream := append([]byte{0x00, 0xAA, 0x55, 0x11, 0x22}, b1...)
	stream = append(stream, 0xDE, 0xAD)
	stream = append(stream, b2...)

	sp := NewReplyStreamParser()
	var got []*Packet
	// Feed 3 bytes at a time
	for i := 0; i < len(stream); i += 3 {
		end := i + 3
		if end > len(stream) {
			end = len(stream)
		}
		got = append(got, sp.Feed(stream[i:end])...)
	}

	if len(got) != 2 {
		t.Fatalf("expected 2 decoded packets, got %d", len(got))
	}
	if got[0].SerialNum != 7 || !bytes.Equal(got[0].Data, p1.Data) {
		t.Fatalf("pkt 0 mismatch: %+v", got[0])
	}
	if got[1].SerialNum != 8 || got[1].RegAddr != RegSenderSaveParams {
		t.Fatalf("pkt 1 mismatch: %+v", got[1])
	}
}

func TestMSD300SimulatorEndToEnd(t *testing.T) {
	sim := NewMSD300Simulator()
	client := NewClient(sim, WithTimeout(500*time.Millisecond), WithRetries(1))
	defer client.Close()

	ctx := context.Background()

	// Probe Sender (MSD300)
	sender, err := client.ProbeSender(ctx, 0)
	if err != nil {
		t.Fatalf("ProbeSender failed: %v", err)
	}
	if sender.ModelID != 0x0001 {
		t.Fatalf("expected MSD300 ModelID 0x0001, got 0x%04X", sender.ModelID)
	}
	if !sender.DVISignal || sender.DVIWidth != 1920 || sender.DVIHeight != 1080 {
		t.Fatalf("unexpected DVI info: %+v", sender)
	}

	// Discover Scanners across 2 ports
	scanners := client.DiscoverScanners(ctx, 0, sender.PortCount, 8)
	if len(scanners) != 4 {
		t.Fatalf("expected 4 simulated scanners, got %d", len(scanners))
	}

	// Brightness & Gamma broadcast write + readback
	wantBright := BrightnessInfo{Global: 128, Red: 240, Green: 230, Blue: 220, VRed: 240}
	if err := client.SetBrightness(ctx, 0, BroadcastPortAddr, BroadcastScannerAddr, wantBright); err != nil {
		t.Fatalf("SetBrightness failed: %v", err)
	}
	if err := client.SetGamma(ctx, 0, BroadcastPortAddr, BroadcastScannerAddr, 2.2); err != nil {
		t.Fatalf("SetGamma failed: %v", err)
	}

	// Screen Control (Blackout, Freeze, Normal) & Test Pattern
	if err := client.SetControlMode(ctx, 0, BroadcastPortAddr, BroadcastScannerAddr, ControlBlackout); err != nil {
		t.Fatalf("SetControlMode Blackout failed: %v", err)
	}
	if err := client.SetTestMode(ctx, 0, BroadcastPortAddr, BroadcastScannerAddr, TestModeRed); err != nil {
		t.Fatalf("SetTestMode Red failed: %v", err)
	}

	sc0, err := client.ProbeScanner(ctx, 0, 0, 0)
	if err != nil {
		t.Fatalf("ProbeScanner readback failed: %v", err)
	}
	if sc0.Brightness != wantBright {
		t.Fatalf("brightness mismatch: want %+v, got %+v", wantBright, sc0.Brightness)
	}
	if sc0.Gamma < 2.19 || sc0.Gamma > 2.21 {
		t.Fatalf("gamma mismatch: got %.2f", sc0.Gamma)
	}
	if sc0.ControlMode != ControlBlackout {
		t.Fatalf("expected Blackout, got %v", sc0.ControlMode)
	}
	if sc0.TestMode != TestModeRed {
		t.Fatalf("expected TestModeRed, got %v", sc0.TestMode)
	}
	if !sc0.Monitor.Valid || sc0.Monitor.TemperatureC < 20 || sc0.Monitor.VoltageV < 4.0 {
		t.Fatalf("unexpected monitor data: %+v", sc0.Monitor)
	}

	// Save to Flash
	if err := client.SaveSenderParams(ctx, 0); err != nil {
		t.Fatalf("SaveSenderParams failed: %v", err)
	}
	if err := client.SaveScannerParams(ctx, 0, BroadcastPortAddr, BroadcastScannerAddr); err != nil {
		t.Fatalf("SaveScannerParams failed: %v", err)
	}
	if !sim.SavedSender {
		t.Fatalf("expected simulator SavedSender=true")
	}
}
