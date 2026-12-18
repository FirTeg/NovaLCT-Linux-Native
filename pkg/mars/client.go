package mars

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// TraceEvent records raw TX/RX frames for live debugging in GUI and CLI.
type TraceEvent struct {
	Timestamp time.Time
	Direction string // "TX" or "RX"
	Raw       []byte
	Packet    *Packet
}

// SenderInfo summarizes a probed NovaStar sending card (e.g. MSD300).
type SenderInfo struct {
	SenderAddr     byte
	CompanyID      uint16
	ModelID        uint16
	ModelName      string
	ProtocolVer    uint16
	JumboSupported bool
	MaxPayload     uint16
	SerialNumber   string
	BootMode       bool
	PortCount      int
	TempValid      bool
	TemperatureC   float64
	HumidityValid  bool
	HumidityPct    float64
	RTC            string
	DVISignal      bool
	DVIWidth       uint16
	DVIHeight      uint16
	DVIFieldRateHz float64
	PortLinkMask   byte
}

// ScannerInfo summarizes a probed receiving/scanning card attached to a sender port.
type ScannerInfo struct {
	SenderAddr    byte
	PortAddr      byte
	ScanBoardAddr uint16
	ModelID       uint16
	ModelName     string
	FPGAGoldenVer string
	Width         uint16
	Height        uint16
	ModuleWidth   byte
	ModuleHeight  byte
	ScanRatio     byte
	Gamma         float64
	Brightness    BrightnessInfo
	ControlMode   ControlMode
	TestMode      TestMode
	Monitor       ScannerMonitorData
}

// BrightnessInfo holds global and per-channel RGBVR brightness (0..255).
type BrightnessInfo struct {
	Global byte
	Red    byte
	Green  byte
	Blue   byte
	VRed   byte
}

// ScannerMonitorData holds parsed telemetry from RegScannerAllMonitorData (0x0A000000).
type ScannerMonitorData struct {
	Valid            bool
	TempValid        bool
	TemperatureC     float64
	HumidityValid    bool
	HumidityPct      float64
	VoltageValid     bool
	VoltageV         float64
	MonitorCardFound bool
	SmokeValid       bool
	SmokeAlarm       bool
	FanSpeeds        [4]byte
	BERCount         uint16
}

// Client is a thread-safe Mars 3rd-Generation protocol client over any byte-stream transport.
type Client struct {
	rwc        io.ReadWriteCloser
	mu         sync.Mutex // serializes request/reply transactions
	timeout    time.Duration
	retries    int
	maxPayload uint16
	seq        uint32
	parser     *StreamParser

	traceMu sync.RWMutex
	onTrace func(TraceEvent)

	readCh   chan []byte
	readErr  chan error
	stopOnce sync.Once
	stopCh   chan struct{}
}

// ClientOption configures a Mars Client.
type ClientOption func(*Client)

func WithTimeout(d time.Duration) ClientOption {
	return func(c *Client) { c.timeout = d }
}

func WithRetries(n int) ClientOption {
	return func(c *Client) { c.retries = n }
}

func WithTrace(fn func(TraceEvent)) ClientOption {
	return func(c *Client) { c.onTrace = fn }
}

// NewClient wraps an open transport stream into a Mars 3G client.
func NewClient(rwc io.ReadWriteCloser, opts ...ClientOption) *Client {
	c := &Client{
		rwc:        rwc,
		timeout:    1200 * time.Millisecond,
		retries:    2,
		maxPayload: DefaultMaxPayload,
		parser:     NewReplyStreamParser(),
		readCh:     make(chan []byte, 64),
		readErr:    make(chan error, 1),
		stopCh:     make(chan struct{}),
	}
	for _, opt := range opts {
		opt(c)
	}
	go c.readLoop()
	return c
}

// SetTrace installs or clears the live TX/RX trace hook.
func (c *Client) SetTrace(fn func(TraceEvent)) {
	c.traceMu.Lock()
	c.onTrace = fn
	c.traceMu.Unlock()
}

func (c *Client) emitTrace(dir string, raw []byte, pkt *Packet) {
	c.traceMu.RLock()
	fn := c.onTrace
	c.traceMu.RUnlock()
	if fn != nil {
		cp := make([]byte, len(raw))
		copy(cp, raw)
		fn(TraceEvent{
			Timestamp: time.Now(),
			Direction: dir,
			Raw:       cp,
			Packet:    pkt,
		})
	}
}

func (c *Client) readLoop() {
	buf := make([]byte, 4096)
	for {
		n, err := c.rwc.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			select {
			case c.readCh <- chunk:
			case <-c.stopCh:
				return
			}
		}
		if err != nil {
			select {
			case c.readErr <- err:
			default:
			}
			return
		}
	}
}

// Close closes the underlying transport and stops the reader goroutine.
func (c *Client) Close() error {
	var err error
	c.stopOnce.Do(func() {
		close(c.stopCh)
		err = c.rwc.Close()
	})
	return err
}

func (c *Client) nextSeq() byte {
	return byte(atomic.AddUint32(&c.seq, 1) & 0xFF)
}

// Exchange sends a single Mars 3G request packet and waits for the matching reply.
func (c *Client) Exchange(ctx context.Context, req *Packet) (*Packet, error) {
	return c.exchangeWith(ctx, req, c.timeout, c.retries)
}

func (c *Client) exchangeWith(ctx context.Context, req *Packet, timeout time.Duration, retries int) (*Packet, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if req.SrcAddr == 0 {
		req.SrcAddr = SourcePCAddr
	}
	req.IsReply = false
	if timeout <= 0 {
		timeout = c.timeout
	}
	if retries < 0 {
		retries = 0
	}

	attempts := retries + 1
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		req.SerialNum = c.nextSeq()
		raw, err := req.Encode()
		if err != nil {
			return nil, err
		}

		// Drain stale buffered input before writing
		c.drainInput()
		c.parser.Reset()

		c.emitTrace("TX", raw, req)
		if _, err := c.rwc.Write(raw); err != nil {
			return nil, fmt.Errorf("mars write: %w", err)
		}

		rep, err := c.waitReply(ctx, req, timeout)
		if err == nil {
			if rep.Ack != AckOK {
				return rep, fmt.Errorf("mars device ack error: %s", rep.Ack)
			}
			return rep, nil
		}
		lastErr = err
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
	}
	return nil, lastErr
}

func (c *Client) drainInput() {
	for {
		select {
		case <-c.readCh:
		default:
			return
		}
	}
}

func (c *Client) waitReply(ctx context.Context, req *Packet, timeout time.Duration) (*Packet, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-c.stopCh:
			return nil, io.ErrClosedPipe
		case err := <-c.readErr:
			return nil, fmt.Errorf("mars read: %w", err)
		case <-timer.C:
			return nil, fmt.Errorf("mars timeout waiting for reply (dev=%s reg=0x%08X)", req.DeviceType, req.RegAddr)
		case chunk := <-c.readCh:
			pkts := c.parser.Feed(chunk)
			for _, pkt := range pkts {
				raw, _ := pkt.Encode()
				c.emitTrace("RX", raw, pkt)
				if pkt.IsReply && pkt.SerialNum == req.SerialNum {
					return pkt, nil
				}
			}
		}
	}
}

// ReadReg reads `length` bytes from a target device register, automatically chunking if length > maxPayload.
func (c *Client) ReadReg(ctx context.Context, senderAddr byte, dev DeviceType, portAddr byte, scanAddr uint16, regAddr uint32, length uint32) ([]byte, error) {
	chunkSize := uint32(c.maxPayload)
	if chunkSize == 0 {
		chunkSize = DefaultMaxPayload
	}
	out := make([]byte, 0, length)
	for offset := uint32(0); offset < length; offset += chunkSize {
		n := length - offset
		if n > chunkSize {
			n = chunkSize
		}
		rep, err := c.Exchange(ctx, &Packet{
			SrcAddr:       SourcePCAddr,
			DstAddr:       senderAddr,
			DeviceType:    dev,
			PortAddr:      portAddr,
			ScanBoardAddr: scanAddr,
			Op:            OpRead,
			RegAddr:       regAddr + offset,
			ReadLen:       uint16(n),
		})
		if err != nil {
			return nil, err
		}
		out = append(out, rep.Data...)
	}
	return out, nil
}

// WriteReg writes `data` to a target device register, automatically chunking if len(data) > maxPayload.
func (c *Client) WriteReg(ctx context.Context, senderAddr byte, dev DeviceType, portAddr byte, scanAddr uint16, regAddr uint32, data []byte) error {
	chunkSize := int(c.maxPayload)
	if chunkSize == 0 {
		chunkSize = DefaultMaxPayload
	}
	for offset := 0; offset < len(data); offset += chunkSize {
		end := offset + chunkSize
		if end > len(data) {
			end = len(data)
		}
		_, err := c.Exchange(ctx, &Packet{
			SrcAddr:       SourcePCAddr,
			DstAddr:       senderAddr,
			DeviceType:    dev,
			PortAddr:      portAddr,
			ScanBoardAddr: scanAddr,
			Op:            OpWrite,
			RegAddr:       regAddr + uint32(offset),
			Data:          data[offset:end],
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// ProbeSender queries a sending card (default senderAddr=0x00) for its identity, capabilities, and DVI/thermal telemetry.
func (c *Client) ProbeSender(ctx context.Context, senderAddr byte) (*SenderInfo, error) {
	// Read common info header 0x00000000..0x00000020 (32 bytes)
	hdr, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderCompanyID, 32)
	if err != nil {
		return nil, err
	}
	if len(hdr) < 8 {
		return nil, fmt.Errorf("short sender header: %d bytes", len(hdr))
	}

	info := &SenderInfo{
		SenderAddr:  senderAddr,
		CompanyID:   binary.LittleEndian.Uint16(hdr[0:2]),
		ModelID:     binary.LittleEndian.Uint16(hdr[2:4]),
		ProtocolVer: binary.LittleEndian.Uint16(hdr[4:6]),
		MaxPayload:  DefaultMaxPayload,
	}
	info.ModelName = ModelName(info.ModelID)
	info.PortCount = ModelPorts(info.ModelID)

	if hdr[6] == 0xA8 && len(hdr) >= 9 {
		info.JumboSupported = true
		if ml := binary.LittleEndian.Uint16(hdr[7:9]); ml >= 256 && ml <= 4096 {
			info.MaxPayload = ml
			c.maxPayload = ml
		}
	}
	if len(hdr) >= 30 {
		snBytes := hdr[0x16:0x1E]
		info.SerialNumber = fmt.Sprintf("%X", snBytes)
	}
	if len(hdr) >= 31 {
		info.BootMode = hdr[0x1E] == 0x55
	}

	// Best-effort read of sender status/DVI block (0x02000000..0x0200002E = 46 bytes)
	if st, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderPhysicalAddr, 46); err == nil && len(st) >= 40 {
		if temp, ok := decodeTemp(st[2:4]); ok {
			info.TempValid = true
			info.TemperatureC = temp
		}
		if hum, ok := decodeHumidity(st[4]); ok {
			info.HumidityValid = true
			info.HumidityPct = hum
		}
		// Decode 6-byte BCD RTC at 0x02000011..0x02000016 (verified on real MSD300: 26 12 04 10 48 32)
		rtc := st[0x11:0x17]
		if isValidBCD(rtc[0]) && isValidBCD(rtc[1]) && isValidBCD(rtc[2]) && rtc[1] >= 1 && rtc[1] <= 0x12 && rtc[2] >= 1 && rtc[2] <= 0x31 {
			info.RTC = fmt.Sprintf("20%02X-%02X-%02X %02X:%02X:%02X", rtc[0], rtc[1], rtc[2], rtc[3], rtc[4], rtc[5])
		}
		info.DVISignal = st[0x17] == 0x01
		fr := binary.LittleEndian.Uint16(st[0x1C:0x1E])
		if fr > 1000 {
			info.DVIFieldRateHz = float64(fr) / 100.0
		} else {
			info.DVIFieldRateHz = float64(fr)
		}
		info.PortLinkMask = st[0x1F]
		info.DVIWidth = binary.LittleEndian.Uint16(st[0x24:0x26])
		info.DVIHeight = binary.LittleEndian.Uint16(st[0x26:0x28])
	}

	return info, nil
}

func isValidBCD(b byte) bool {
	return (b>>4) <= 9 && (b&0x0F) <= 9
}

// ProbeScanner queries a specific receiving card at (senderAddr, portAddr, scanAddr).
func (c *Client) ProbeScanner(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16) (*ScannerInfo, error) {
	hdr, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerModelID, 13)
	if err != nil {
		return nil, err
	}
	if len(hdr) < 6 {
		return nil, fmt.Errorf("short scanner header: %d bytes", len(hdr))
	}

	mid := binary.LittleEndian.Uint16(hdr[0:2])
	sc := &ScannerInfo{
		SenderAddr:    senderAddr,
		PortAddr:      portAddr,
		ScanBoardAddr: scanAddr,
		ModelID:       mid,
		ModelName:     ModelName(mid),
		FPGAGoldenVer: fmt.Sprintf("V%d.%d.%d.%d", hdr[2], hdr[3], hdr[4], hdr[5]),
	}

	// Read core parameters 0x02000000..0x0200001B (27 bytes)
	if prm, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGamma, 27); err == nil && len(prm) >= 27 {
		sc.Gamma = float64(prm[0]) / 10.0
		sc.Brightness = BrightnessInfo{
			Global: prm[1],
			Red:    prm[2],
			Green:  prm[3],
			Blue:   prm[4],
			VRed:   prm[5],
		}
		sc.ModuleWidth = prm[0x0A]
		sc.ModuleHeight = prm[0x0B]
		sc.ScanRatio = prm[0x0D]
		sc.Width = binary.LittleEndian.Uint16(prm[0x17:0x19])
		sc.Height = binary.LittleEndian.Uint16(prm[0x19:0x1B])
	}

	// Read control mode & self-test (0x02000100..0x02000103)
	if ctl, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerKillMode, 3); err == nil && len(ctl) >= 3 {
		switch {
		case ctl[0] == 0xFF:
			sc.ControlMode = ControlBlackout
		case ctl[2] == 0xFF:
			sc.ControlMode = ControlFreeze
		default:
			sc.ControlMode = ControlNormal
		}
		sc.TestMode = TestMode(ctl[1])
	}

	// Read monitoring block (0x0A000000)
	if mon, err := c.ReadScannerMonitor(ctx, senderAddr, portAddr, scanAddr); err == nil {
		sc.Monitor = *mon
	}

	return sc, nil
}

// DiscoverScanners probes receiving cards sequentially on each Ethernet port until the first non-responding card.
func (c *Client) DiscoverScanners(ctx context.Context, senderAddr byte, numPorts int, maxCardsPerPort uint16) []*ScannerInfo {
	var found []*ScannerInfo
	origRetries := c.retries
	origTimeout := c.timeout
	c.retries = 0
	c.timeout = 250 * time.Millisecond
	defer func() {
		c.retries = origRetries
		c.timeout = origTimeout
	}()

	for port := 0; port < numPorts; port++ {
		for card := uint16(0); card < maxCardsPerPort; card++ {
			if ctx.Err() != nil {
				return found
			}
			sc, err := c.ProbeScanner(ctx, senderAddr, byte(port), card)
			if err != nil {
				break // End of daisy-chain on this port
			}
			found = append(found, sc)
		}
	}
	return found
}

// SetBrightness sets Global + RGBVR brightness on a receiving card (use BroadcastPortAddr/BroadcastScannerAddr for whole screen).
func (c *Client) SetBrightness(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, b BrightnessInfo) error {
	payload := []byte{b.Global, b.Red, b.Green, b.Blue, b.VRed}
	return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGlobalBright, payload)
}

// SetGlobalBrightness sets only the Global brightness byte (0..255).
func (c *Client) SetGlobalBrightness(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, level byte) error {
	return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGlobalBright, []byte{level})
}

// SetGamma sets the Gamma register (value 1.0..4.0 encoded as byte(gamma*10)).
func (c *Client) SetGamma(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, gamma float64) error {
	if gamma < 1.0 {
		gamma = 1.0
	}
	if gamma > 4.0 {
		gamma = 4.0
	}
	val := byte(gamma*10.0 + 0.5)
	return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGamma, []byte{val})
}

// SetControlMode switches Normal / Blackout (KillMode=0xFF) / Freeze (LockMode=0xFF).
func (c *Client) SetControlMode(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, mode ControlMode) error {
	var kill, lock byte
	switch mode {
	case ControlBlackout:
		kill = 0xFF
		lock = 0x00
	case ControlFreeze:
		kill = 0x00
		lock = 0xFF
	default:
		kill = 0x00
		lock = 0x00
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerKillMode, []byte{kill}); err != nil {
		return err
	}
	return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerLockMode, []byte{lock})
}

// SetTestMode sets the receiving card hardware self-test pattern (RegScannerSelfTestMode = 0x02000101).
func (c *Client) SetTestMode(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, mode TestMode) error {
	return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerSelfTestMode, []byte{byte(mode)})
}

// SaveSenderParams solidifies sending card settings to non-volatile flash (0x01000001).
// Uses payload 0x00 and a 10s single-shot timeout matching NovaLCT SENDER_SIMPLYFILE_TIMEOUT,
// because SPI flash erase/commit on MSD300 blocks the controller for 2-5 seconds.
func (c *Client) SaveSenderParams(ctx context.Context, senderAddr byte) error {
	timeout := max(c.timeout, 10*time.Second)
	_, err := c.exchangeWith(ctx, &Packet{
		SrcAddr:    SourcePCAddr,
		DstAddr:    senderAddr,
		DeviceType: DeviceSender,
		Op:         OpWrite,
		RegAddr:    RegSenderSaveParams,
		Data:       []byte{0x00},
	}, timeout, 0)
	return err
}

// SaveScannerParams solidifies receiving card settings to SPI flash (0x01000011).
func (c *Client) SaveScannerParams(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16) error {
	timeout := max(c.timeout, 6*time.Second)
	_, err := c.exchangeWith(ctx, &Packet{
		SrcAddr:       SourcePCAddr,
		DstAddr:       senderAddr,
		DeviceType:    DeviceScanner,
		PortAddr:      portAddr,
		ScanBoardAddr: scanAddr,
		Op:            OpWrite,
		RegAddr:       RegScannerSaveToFlash,
		Data:          []byte{0x00},
	}, timeout, 0)
	return err
}

// ReadScannerMonitor reads the monitoring snapshot (0x0A000000, 82B with 10B fallback) and BER counter (0x0200014B).
func (c *Client) ReadScannerMonitor(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16) (*ScannerMonitorData, error) {
	raw, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerAllMonitorData, 0x52)
	if err != nil {
		raw, err = c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerAllMonitorData, 10)
		if err != nil {
			return nil, err
		}
	}
	if len(raw) < 4 {
		return nil, fmt.Errorf("short monitor payload: %d bytes", len(raw))
	}
	tempC, tempOK := decodeTemp(raw[0:2])
	humPct, humOK := decodeHumidity(raw[2])
	voltV, voltOK := decodeVoltage(raw[3])
	m := &ScannerMonitorData{
		Valid:         true,
		TempValid:     tempOK,
		TemperatureC:  tempC,
		HumidityValid: humOK,
		HumidityPct:   humPct,
		VoltageValid:  voltOK,
		VoltageV:      voltV,
	}
	if len(raw) >= 0x30 {
		m.MonitorCardFound = raw[0x20] == 0xFF
		m.SmokeAlarm, m.SmokeValid = decodeSmoke(raw[0x2A])
		for i := 0; i < 4; i++ {
			if spd, ok := decodeFan(raw[0x2B+i]); ok {
				m.FanSpeeds[i] = spd
			}
		}
	}

	if ber, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerBERCount, 2); err == nil && len(ber) == 2 {
		m.BERCount = binary.LittleEndian.Uint16(ber)
	}
	return m, nil
}

// decodeTemp decodes a NovaStar 2-byte temperature field per NovaLCT TGProtocolParser:
//   - b[0]: bit 7 (0x80) = valid flag, bit 0 (0x01) = sign (1 = negative, 0 = positive)
//   - b[1]: unsigned magnitude in 0.5 °C increments (0..255 => 0.0..127.5 °C)
func decodeTemp(b []byte) (float64, bool) {
	if len(b) < 2 {
		return 0, false
	}
	if (b[0] == 0xFF && b[1] == 0xFF) || (b[0]&0x80) == 0 {
		return 0, false
	}
	val := float64(b[1]) * 0.5
	if (b[0] & 0x01) != 0 {
		val = -val
	}
	return val, true
}

// encodeTemp encodes a temperature in °C into NovaStar's 2-byte wire format ([valid|sign, |temp|*2]).
func encodeTemp(tempC float64) [2]byte {
	flags := byte(0x80)
	if tempC < 0 {
		flags |= 0x01
		tempC = -tempC
	}
	mag := int(math.Round(tempC * 2.0))
	if mag < 0 {
		mag = 0
	}
	if mag > 255 {
		mag = 255
	}
	return [2]byte{flags, byte(mag)}
}

// decodeHumidity decodes a NovaStar 1-byte humidity register: bit 7 (0x80) = valid, bits [6:0] = %RH (1% steps).
func decodeHumidity(b byte) (float64, bool) {
	if b == 0xFF || (b&0x80) == 0 {
		return 0, false
	}
	return float64(b & 0x7F), true
}

// decodeVoltage decodes a NovaStar 1-byte voltage register: bit 7 (0x80) = valid, bits [6:0] * 0.1 V.
func decodeVoltage(b byte) (float64, bool) {
	if b == 0xFF || (b&0x80) == 0 {
		return 0, false
	}
	return float64(b&0x7F) * 0.1, true
}

// decodeSmoke decodes a NovaStar 1-byte smoke status register: bit 7 (0x80) = valid, bit 0 (0x01) = alarm.
func decodeSmoke(b byte) (alarm bool, valid bool) {
	if b == 0xFF || (b&0x80) == 0 {
		return false, false
	}
	return (b & 0x01) != 0, true
}

// decodeFan decodes a NovaStar 1-byte fan speed register: bit 7 (0x80) = valid, bits [6:0] * 50 RPM.
func decodeFan(b byte) (byte, bool) {
	if b == 0xFF || (b&0x80) == 0 {
		return 0, false
	}
	return b & 0x7F, true
}
