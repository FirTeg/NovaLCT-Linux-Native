package mars

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/smtp"
	"strings"
	"sync"
	"time"
)

// ScannerDiagnostics holds full extended telemetry for a receiving card:
// temperature, humidity, main + 9-channel voltages, fans, smoke, cabinet door,
// BER detection/count, and 16-module flat-cable / row-line diagnostics.
type ScannerDiagnostics struct {
	SenderAddr      byte       `json:"sender_addr"`
	PortAddr        byte       `json:"port_addr"`
	ScanBoardAddr   uint16     `json:"scan_board_addr"`
	ModelName       string     `json:"model_name,omitempty"`
	Valid           bool       `json:"valid"`
	TempValid       bool       `json:"temp_valid"`
	TemperatureC    float64    `json:"temperature_c"`
	HumidityValid   bool       `json:"humidity_valid"`
	HumidityPct     float64    `json:"humidity_pct"`
	VoltageValid    bool       `json:"voltage_valid"`
	VoltageV        float64    `json:"voltage_v"`
	MonitorCard     bool       `json:"monitor_card"`
	MonTempValid    bool       `json:"mon_temp_valid"`
	MonTempC        float64    `json:"mon_temp_c"`
	MonHumiValid    bool       `json:"mon_humi_valid"`
	MonHumidityPct  float64    `json:"mon_humidity_pct"`
	SmokeValid      bool       `json:"smoke_valid"`
	SmokeAlarm      bool       `json:"smoke_alarm"`
	FanSpeeds       [4]byte    `json:"fan_speeds"`
	Voltages9       [9]float64 `json:"voltages_9"`
	CabinetDoorOpen bool       `json:"cabinet_door_open"`
	GeneralStatus   byte       `json:"general_status"`
	ModuleStatus    [16]byte   `json:"module_status"`
	RowLineStatus   [16]byte   `json:"row_line_status"`
	FaultyModules   []int      `json:"faulty_modules"`
	FlatCableOK     bool       `json:"flat_cable_ok"`
	BEREnabled      bool       `json:"ber_enabled"`
	BERCount        uint16     `json:"ber_count"`
}

// SetBERDetection enables (0x05) or disables (0x00) communication bit-error-rate counting (0x0200014A).
func (c *Client) SetBERDetection(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, enable bool) error {
	val := byte(0x00)
	if enable {
		val = 0x05
	}
	return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerBEREnable, []byte{val})
}

// ClearBERCount resets the receiving card's BER packet error counter via BitErrorRateClearAddr (0x01000076).
func (c *Client) ClearBERCount(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16) error {
	return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerBERClear, []byte{0x05})
}

// ReadBERCount reads the BER enabled flag (0x0200014A) and 16-bit error count (0x0200014B).
func (c *Client) ReadBERCount(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16) (enabled bool, count uint16, err error) {
	raw, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerBEREnable, 3)
	if err != nil {
		return false, 0, err
	}
	if len(raw) < 3 {
		return false, 0, fmt.Errorf("short BER response: %d bytes", len(raw))
	}
	return raw[0] == 0x05, binary.LittleEndian.Uint16(raw[1:3]), nil
}

// ReadScannerDiagnostics reads the complete 82-byte monitoring snapshot (0x0A000000..0x0A000051,
// falling back to 10-byte scan-card snapshot if needed) including 9 voltage rails, flat-cable/module
// status bytes, row/line status, and BER status/count.
func (c *Client) ReadScannerDiagnostics(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16) (*ScannerDiagnostics, error) {
	raw, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerAllMonitorData, 0x52)
	if err != nil {
		raw, err = c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerAllMonitorData, 10)
		if err != nil {
			return nil, err
		}
	}
	if len(raw) < 4 {
		return nil, fmt.Errorf("short diagnostics snapshot: %d bytes", len(raw))
	}

	tempC, tempOK := decodeTemp(raw[0:2])
	humPct, humOK := decodeHumidity(raw[2])
	voltV, voltOK := decodeVoltage(raw[3])
	d := &ScannerDiagnostics{
		SenderAddr:    senderAddr,
		PortAddr:      portAddr,
		ScanBoardAddr: scanAddr,
		Valid:         true,
		TempValid:     tempOK,
		TemperatureC:  tempC,
		HumidityValid: humOK,
		HumidityPct:   humPct,
		VoltageValid:  voltOK,
		VoltageV:      voltV,
		FlatCableOK:   true,
	}
	if len(raw) >= 0x52 {
		monTempC, monTempOK := decodeTemp(raw[0x27:0x29])
		monHumPct, monHumOK := decodeHumidity(raw[0x29])
		smokeAlarm, smokeOK := decodeSmoke(raw[0x2A])
		d.MonitorCard = raw[0x20] == 0xFF
		d.MonTempValid = monTempOK
		d.MonTempC = monTempC
		d.MonHumiValid = monHumOK
		d.MonHumidityPct = monHumPct
		d.SmokeValid = smokeOK
		d.SmokeAlarm = smokeAlarm
		d.GeneralStatus = raw[0x41]
		d.CabinetDoorOpen = (raw[0x41] & 0x01) != 0
		copy(d.RowLineStatus[:], raw[0x0B:0x1B])
		for i := 0; i < 4; i++ {
			if spd, ok := decodeFan(raw[0x2B+i]); ok {
				d.FanSpeeds[i] = spd
			}
		}
		for i := 0; i < 9; i++ {
			if v, ok := decodeVoltage(raw[0x2F+i]); ok {
				d.Voltages9[i] = v
			}
		}
		copy(d.ModuleStatus[:], raw[0x42:0x52])

		// Bit 0..7 non-zero in ModuleStatus[i] indicates flat-cable / RGB signal / power fault on module i
		for i, b := range d.ModuleStatus {
			if b != 0 {
				d.FaultyModules = append(d.FaultyModules, i)
				d.FlatCableOK = false
			}
		}
	}

	if en, cnt, err := c.ReadBERCount(ctx, senderAddr, portAddr, scanAddr); err == nil {
		d.BEREnabled = en
		d.BERCount = cnt
	}
	return d, nil
}

// AlertSeverity classifies alert urgency.
type AlertSeverity string

const (
	AlertInfo     AlertSeverity = "info"
	AlertWarning  AlertSeverity = "warning"
	AlertCritical AlertSeverity = "critical"
)

// AlertConfig defines monitoring thresholds and notification sinks (Webhook / SMTP).
type AlertConfig struct {
	Enabled          bool    `json:"enabled"`
	MaxTempC         float64 `json:"max_temp_c"`
	MinVoltV         float64 `json:"min_volt_v"`
	MaxVoltV         float64 `json:"max_volt_v"`
	MaxBER           uint16  `json:"max_ber"`
	AlertOnSmoke     bool    `json:"alert_on_smoke"`
	AlertOnDVILoss   bool    `json:"alert_on_dvi_loss"`
	AlertOnFlatCable bool    `json:"alert_on_flat_cable"`
	AlertOnDoorOpen  bool    `json:"alert_on_door_open"`
	CooldownSec      int     `json:"cooldown_sec"`
	WebhookURL       string  `json:"webhook_url,omitempty"`
	SMTPAddr         string  `json:"smtp_addr,omitempty"` // host:port
	SMTPFrom         string  `json:"smtp_from,omitempty"`
	SMTPTo           string  `json:"smtp_to,omitempty"`
	SMTPUser         string  `json:"smtp_user,omitempty"`
	SMTPPass         string  `json:"smtp_pass,omitempty"`
}

// DefaultAlertConfig returns conservative production LED wall monitoring thresholds.
func DefaultAlertConfig() AlertConfig {
	return AlertConfig{
		Enabled:          true,
		MaxTempC:         65.0,
		MinVoltV:         4.2,
		MaxVoltV:         5.5,
		MaxBER:           10,
		AlertOnSmoke:     true,
		AlertOnDVILoss:   true,
		AlertOnFlatCable: true,
		AlertOnDoorOpen:  false,
		CooldownSec:      60,
	}
}

// AlertEvent is a single triggered diagnostic alarm.
type AlertEvent struct {
	Key       string        `json:"key"`
	Timestamp time.Time     `json:"timestamp"`
	Severity  AlertSeverity `json:"severity"`
	Source    string        `json:"source"`
	Code      string        `json:"code"`
	Message   string        `json:"message"`
	Value     float64       `json:"value,omitempty"`
	Threshold float64       `json:"threshold,omitempty"`
}

// AlertManager evaluates hardware snapshots against AlertConfig, deduplicates alerts
// by key with cooldown, stores recent history, and dispatches webhook/SMTP notifications.
type AlertManager struct {
	mu       sync.RWMutex
	cfg      AlertConfig
	active   map[string]AlertEvent
	lastSent map[string]time.Time
	history  []AlertEvent
	onAlert  func(AlertEvent)
	httpCli  *http.Client
}

// NewAlertManager creates an AlertManager with the given configuration.
func NewAlertManager(cfg AlertConfig) *AlertManager {
	return &AlertManager{
		cfg:      cfg,
		active:   make(map[string]AlertEvent),
		lastSent: make(map[string]time.Time),
		httpCli:  &http.Client{Timeout: 5 * time.Second},
	}
}

func (am *AlertManager) Config() AlertConfig {
	am.mu.RLock()
	defer am.mu.RUnlock()
	return am.cfg
}

func (am *AlertManager) UpdateConfig(cfg AlertConfig) {
	am.mu.Lock()
	am.cfg = cfg
	am.mu.Unlock()
}

func (am *AlertManager) SetOnAlert(fn func(AlertEvent)) {
	am.mu.Lock()
	am.onAlert = fn
	am.mu.Unlock()
}

func (am *AlertManager) ActiveAlerts() []AlertEvent {
	am.mu.RLock()
	defer am.mu.RUnlock()
	out := make([]AlertEvent, 0, len(am.active))
	for _, ev := range am.active {
		out = append(out, ev)
	}
	return out
}

func (am *AlertManager) History() []AlertEvent {
	am.mu.RLock()
	defer am.mu.RUnlock()
	out := make([]AlertEvent, len(am.history))
	copy(out, am.history)
	return out
}

func (am *AlertManager) ClearHistory() {
	am.mu.Lock()
	am.history = nil
	am.active = make(map[string]AlertEvent)
	am.lastSent = make(map[string]time.Time)
	am.mu.Unlock()
}

// Evaluate checks sender, receiving cards, and optional MFN300 against thresholds.
// Returns all newly triggered/notified AlertEvents in this evaluation cycle.
func (am *AlertManager) Evaluate(sender *SenderInfo, scanners []*ScannerDiagnostics, fc *FunctionCardInfo) []AlertEvent {
	am.mu.Lock()
	cfg := am.cfg
	cb := am.onAlert
	am.mu.Unlock()

	if !cfg.Enabled {
		return nil
	}

	now := time.Now()
	found := make(map[string]AlertEvent)

	add := func(key string, sev AlertSeverity, src, code, msg string, val, thr float64) {
		found[key] = AlertEvent{
			Key:       key,
			Timestamp: now,
			Severity:  sev,
			Source:    src,
			Code:      code,
			Message:   msg,
			Value:     val,
			Threshold: thr,
		}
	}

	// Sender checks
	if sender != nil {
		src := fmt.Sprintf("Sender #%d (%s)", sender.SenderAddr, sender.ModelName)
		if cfg.AlertOnDVILoss && !sender.DVISignal {
			add(fmt.Sprintf("sender:%d:dvi", sender.SenderAddr), AlertCritical, src, "DVI_NO_SIGNAL",
				"No DVI/HDMI video input signal detected", 0, 1)
		}
		if cfg.MaxTempC > 0 && sender.TempValid && sender.TemperatureC > cfg.MaxTempC {
			add(fmt.Sprintf("sender:%d:temp", sender.SenderAddr), AlertWarning, src, "HIGH_TEMP",
				fmt.Sprintf("Sender temperature %.1f C exceeds threshold %.1f C", sender.TemperatureC, cfg.MaxTempC),
				sender.TemperatureC, cfg.MaxTempC)
		}
	}

	// Scanner checks
	for _, sc := range scanners {
		if sc == nil || !sc.Valid {
			continue
		}
		src := fmt.Sprintf("Port %d Card %d", sc.PortAddr, sc.ScanBoardAddr)
		kbase := fmt.Sprintf("sc:%d:%d", sc.PortAddr, sc.ScanBoardAddr)

		if cfg.MaxTempC > 0 && sc.TempValid && sc.TemperatureC > cfg.MaxTempC {
			add(kbase+":temp", AlertWarning, src, "HIGH_TEMP",
				fmt.Sprintf("Card temperature %.1f C exceeds %.1f C", sc.TemperatureC, cfg.MaxTempC),
				sc.TemperatureC, cfg.MaxTempC)
		}
		if sc.VoltageValid && sc.VoltageV > 0 {
			if cfg.MinVoltV > 0 && sc.VoltageV < cfg.MinVoltV {
				add(kbase+":vlow", AlertCritical, src, "LOW_VOLTAGE",
					fmt.Sprintf("Card voltage %.2f V below %.2f V", sc.VoltageV, cfg.MinVoltV),
					sc.VoltageV, cfg.MinVoltV)
			}
			if cfg.MaxVoltV > 0 && sc.VoltageV > cfg.MaxVoltV {
				add(kbase+":vhigh", AlertCritical, src, "HIGH_VOLTAGE",
					fmt.Sprintf("Card voltage %.2f V exceeds %.2f V", sc.VoltageV, cfg.MaxVoltV),
					sc.VoltageV, cfg.MaxVoltV)
			}
		}
		if cfg.AlertOnSmoke && sc.SmokeAlarm {
			add(kbase+":smoke", AlertCritical, src, "SMOKE_ALARM",
				"Smoke detector triggered in cabinet!", 1, 0)
		}
		if cfg.MaxBER > 0 && sc.BERCount > cfg.MaxBER {
			add(kbase+":ber", AlertWarning, src, "HIGH_BER",
				fmt.Sprintf("Bit Error Rate packet count %d exceeds %d", sc.BERCount, cfg.MaxBER),
				float64(sc.BERCount), float64(cfg.MaxBER))
		}
		if cfg.AlertOnFlatCable && !sc.FlatCableOK {
			add(kbase+":cable", AlertWarning, src, "FLAT_CABLE_FAULT",
				fmt.Sprintf("Flat-cable / module status fault on modules %v", sc.FaultyModules),
				float64(len(sc.FaultyModules)), 0)
		}
		if cfg.AlertOnDoorOpen && sc.CabinetDoorOpen {
			add(kbase+":door", AlertInfo, src, "CABINET_DOOR_OPEN",
				"Cabinet service door is open", 1, 0)
		}
	}

	// Function Card checks
	if fc != nil {
		src := fmt.Sprintf("FuncCard (%s)", fc.ModelName)
		if cfg.AlertOnSmoke && fc.MonSmokeAlarm {
			add("fc:smoke", AlertCritical, src, "SMOKE_ALARM",
				"Function card monitor smoke alarm triggered!", 1, 0)
		}
		if cfg.MaxTempC > 0 && fc.TempValid && fc.TemperatureC > cfg.MaxTempC {
			add("fc:temp", AlertWarning, src, "HIGH_TEMP",
				fmt.Sprintf("Function card temperature %.1f C exceeds %.1f C", fc.TemperatureC, cfg.MaxTempC),
				fc.TemperatureC, cfg.MaxTempC)
		}
	}

	cooldown := time.Duration(cfg.CooldownSec) * time.Second
	if cooldown <= 0 {
		cooldown = 60 * time.Second
	}

	var triggered []AlertEvent
	am.mu.Lock()
	am.active = found
	for key, ev := range found {
		last, seen := am.lastSent[key]
		if !seen || now.Sub(last) >= cooldown {
			am.lastSent[key] = now
			am.history = append(am.history, ev)
			if len(am.history) > 200 {
				am.history = am.history[len(am.history)-200:]
			}
			triggered = append(triggered, ev)
		}
	}
	am.mu.Unlock()

	for _, ev := range triggered {
		if cb != nil {
			cb(ev)
		}
		if cfg.WebhookURL != "" {
			go am.postWebhook(cfg.WebhookURL, ev)
		}
		if cfg.SMTPAddr != "" && cfg.SMTPFrom != "" && cfg.SMTPTo != "" {
			go am.sendEmail(cfg, ev)
		}
	}

	return triggered
}

func (am *AlertManager) postWebhook(url string, ev AlertEvent) {
	body, err := json.Marshal(ev)
	if err != nil {
		return
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "novalct-linux-alert/0.3.0")
	resp, err := am.httpCli.Do(req)
	if err == nil && resp != nil {
		_ = resp.Body.Close()
	}
}

func (am *AlertManager) sendEmail(cfg AlertConfig, ev AlertEvent) {
	host := cfg.SMTPAddr
	if idx := strings.LastIndex(host, ":"); idx > 0 {
		host = host[:idx]
	}
	var auth smtp.Auth
	if cfg.SMTPUser != "" {
		auth = smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPass, host)
	}
	subject := fmt.Sprintf("[NovaLCT %s] %s - %s", strings.ToUpper(string(ev.Severity)), ev.Code, ev.Source)
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\n\r\nTime: %s\r\nSource: %s\r\nCode: %s\r\nMessage: %s\r\n",
		cfg.SMTPFrom, cfg.SMTPTo, subject, ev.Timestamp.Format(time.RFC3339), ev.Source, ev.Code, ev.Message)
	_ = smtp.SendMail(cfg.SMTPAddr, auth, cfg.SMTPFrom, strings.Split(cfg.SMTPTo, ","), []byte(msg))
}
