package mars

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"
	"time"
)

// PowerCtrlMode matches MFN300 FuncCard_PowerCtrlModeAddr (0x05000060).
type PowerCtrlMode byte

const (
	PowerModeManual PowerCtrlMode = 0x00
	PowerModeAuto   PowerCtrlMode = 0x01
)

func (m PowerCtrlMode) String() string {
	switch m {
	case PowerModeManual:
		return "Manual"
	case PowerModeAuto:
		return "Auto (Scheduled)"
	default:
		return fmt.Sprintf("Unknown(0x%02X)", byte(m))
	}
}

// RelaySchedule defines an open/close daily time pair for one MFN300 power relay channel (6 bytes on wire).
type RelaySchedule struct {
	Channel     int  `json:"channel"`
	OpenHour    byte `json:"open_hour"`
	OpenMinute  byte `json:"open_minute"`
	OpenSecond  byte `json:"open_second"`
	CloseHour   byte `json:"close_hour"`
	CloseMinute byte `json:"close_minute"`
	CloseSecond byte `json:"close_second"`
}

// String formats a relay schedule as "HH:MM:SS - HH:MM:SS".
func (r RelaySchedule) String() string {
	return fmt.Sprintf("%02d:%02d:%02d - %02d:%02d:%02d",
		r.OpenHour, r.OpenMinute, r.OpenSecond,
		r.CloseHour, r.CloseMinute, r.CloseSecond)
}

// FunctionCardInfo represents a probed NovaStar Multifunction Card (e.g. MFN300, DeviceFunctionCard = 0x02).
type FunctionCardInfo struct {
	SenderAddr       byte             `json:"sender_addr"`
	PortAddr         byte             `json:"port_addr"`
	CardAddr         uint16           `json:"card_addr"`
	CompanyID        uint16           `json:"company_id"`
	ModelID          uint16           `json:"model_id"`
	ModelName        string           `json:"model_name"`
	GoldenFPGA       string           `json:"golden_fpga"`
	MonitorCardExist bool             `json:"monitor_card_exist"`
	TempValid        bool             `json:"temp_valid"`
	TemperatureC     float64          `json:"temperature_c"`
	HumidityValid    bool             `json:"humidity_valid"`
	HumidityPct      float64          `json:"humidity_pct"`
	VoltageValid     bool             `json:"voltage_valid"`
	VoltageV         float64          `json:"voltage_v"`
	MonLinkOK        bool             `json:"mon_link_ok"`
	MonTempValid     bool             `json:"mon_temp_valid"`
	MonTempC         float64          `json:"mon_temp_c"`
	MonHumiValid     bool             `json:"mon_humi_valid"`
	MonHumidityPct   float64          `json:"mon_humidity_pct"`
	MonSmokeValid    bool             `json:"mon_smoke_valid"`
	MonSmokeAlarm    bool             `json:"mon_smoke_alarm"`
	MonFanSpeeds     [4]byte          `json:"mon_fan_speeds"`
	MonVoltages      [5]float64       `json:"mon_voltages"`
	Relays           [8]bool          `json:"relays"`
	PowerMode        PowerCtrlMode    `json:"power_mode"`
	PowerModeName    string           `json:"power_mode_name"`
	StepDelaySec     byte             `json:"step_delay_sec"`
	Schedules        [8]RelaySchedule `json:"schedules"`
	RTCTime          string           `json:"rtc_time"`
	ExtLux           uint16           `json:"ext_lux"`
	AudioFreq        byte             `json:"audio_freq"`
}

// ProbeFunctionCard queries an MFN300 multifunction card on (senderAddr, portAddr, cardAddr).
// On serial/direct-connected MFN300 or port-cascaded MFN300, pass portAddr=0, cardAddr=0 (or actual daisy-chain index).
func (c *Client) ProbeFunctionCard(ctx context.Context, senderAddr, portAddr byte, cardAddr uint16) (*FunctionCardInfo, error) {
	hdr, err := c.ReadReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardCompanyID, 9)
	if err != nil {
		return nil, err
	}
	if len(hdr) < 9 {
		return nil, fmt.Errorf("short function card header: %d bytes", len(hdr))
	}

	mid := binary.LittleEndian.Uint16(hdr[2:4])
	fc := &FunctionCardInfo{
		SenderAddr:       senderAddr,
		PortAddr:         portAddr,
		CardAddr:         cardAddr,
		CompanyID:        binary.LittleEndian.Uint16(hdr[0:2]),
		ModelID:          mid,
		ModelName:        ModelName(mid),
		GoldenFPGA:       fmt.Sprintf("V%d.%d.%d.%d", hdr[4], hdr[5], hdr[6], hdr[7]),
		MonitorCardExist: hdr[8] == 0x01,
	}

	// Read card own status: 0x04000000 (4B: Temp 2B, Humi 1B, Volt 1B)
	if st, err := c.ReadReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardAllStatus, 4); err == nil && len(st) >= 4 {
		fc.TemperatureC, fc.TempValid = decodeTemp(st[0:2])
		fc.HumidityPct, fc.HumidityValid = decodeHumidity(st[2])
		fc.VoltageV, fc.VoltageValid = decodeVoltage(st[3])
	}

	// Read attached monitor card status on function card: 0x0400000F (14B)
	if mon, err := c.ReadReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardMonitorData, 14); err == nil && len(mon) >= 14 {
		fc.MonLinkOK = mon[0] == 0x00
		fc.MonTempC, fc.MonTempValid = decodeTemp(mon[1:3])
		fc.MonHumidityPct, fc.MonHumiValid = decodeHumidity(mon[3])
		fc.MonSmokeAlarm, fc.MonSmokeValid = decodeSmoke(mon[4])
		for i := 0; i < 4; i++ {
			if spd, ok := decodeFan(mon[5+i]); ok {
				fc.MonFanSpeeds[i] = spd
			}
		}
		for i := 0; i < 5; i++ {
			if v, ok := decodeVoltage(mon[9+i]); ok {
				fc.MonVoltages[i] = v
			}
		}
	}

	// Read RTC (0x05000000, 7B: Year-2000, Month, Day, Weekday, Hour, Min, Sec)
	if rtc, err := c.ReadReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardTime, 7); err == nil && len(rtc) >= 7 {
		yr := 2000 + int(rtc[0])
		fc.RTCTime = fmt.Sprintf("%04d-%02d-%02d %02d:%02d:%02d", yr, rtc[1], rtc[2], rtc[4], rtc[5], rtc[6])
	}

	// Read 8 power relay channels (0x05000010, 8B)
	if rel, err := c.ReadReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardPowerRelays, 8); err == nil && len(rel) >= 8 {
		for i := 0; i < 8; i++ {
			fc.Relays[i] = rel[i] != 0
		}
	}

	// Read power mode + step delay (0x05000060..0x05000061)
	if pm, err := c.ReadReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardPowerMode, 2); err == nil && len(pm) >= 2 {
		fc.PowerMode = PowerCtrlMode(pm[0])
		fc.PowerModeName = fc.PowerMode.String()
		fc.StepDelaySec = pm[1]
	}

	// Read 8 relay schedules (0x05000020, 48B)
	if sched, err := c.ReadPowerSchedules(ctx, senderAddr, portAddr, cardAddr); err == nil {
		fc.Schedules = sched
	}

	// Read external light sensor (0x06000000, 5B)
	if lux, err := c.ReadFunctionCardLux(ctx, senderAddr, portAddr, cardAddr); err == nil {
		fc.ExtLux = lux
	}

	// Read audio frequency (0x07000000, 1B)
	if aud, err := c.ReadReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardAudio, 1); err == nil && len(aud) == 1 {
		fc.AudioFreq = aud[0]
	}

	return fc, nil
}

// SetRelayChannel switches a single MFN300 power relay channel (ch 0..7) ON or OFF.
func (c *Client) SetRelayChannel(ctx context.Context, senderAddr, portAddr byte, cardAddr uint16, ch int, on bool) error {
	if ch < 0 || ch >= 8 {
		return fmt.Errorf("invalid relay channel %d (valid 0..7)", ch)
	}
	val := byte(0x00)
	if on {
		val = 0x01
	}
	return c.WriteReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardPowerRelays+uint32(ch), []byte{val})
}

// SetAllRelays switches all 8 MFN300 relays ON or OFF via RegFuncCardPowerAll (0x05000062).
func (c *Client) SetAllRelays(ctx context.Context, senderAddr, portAddr byte, cardAddr uint16, on bool) error {
	val := byte(0x00)
	if on {
		val = 0x01
	}
	return c.WriteReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardPowerAll, []byte{val})
}

// SetPowerModeAndDelay configures Manual vs Auto (Scheduled) power mode and sequential step delay (seconds).
func (c *Client) SetPowerModeAndDelay(ctx context.Context, senderAddr, portAddr byte, cardAddr uint16, mode PowerCtrlMode, delaySec byte) error {
	return c.WriteReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardPowerMode, []byte{byte(mode), delaySec})
}

// ReadPowerSchedules reads all 8 relay schedules (48 bytes at 0x05000020).
func (c *Client) ReadPowerSchedules(ctx context.Context, senderAddr, portAddr byte, cardAddr uint16) ([8]RelaySchedule, error) {
	var out [8]RelaySchedule
	raw, err := c.ReadReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardPowerSchedule, 48)
	if err != nil {
		return out, err
	}
	if len(raw) < 48 {
		return out, fmt.Errorf("short relay schedule: %d bytes", len(raw))
	}
	for i := 0; i < 8; i++ {
		off := i * 6
		out[i] = RelaySchedule{
			Channel:     i,
			OpenHour:    raw[off+0],
			OpenMinute:  raw[off+1],
			OpenSecond:  raw[off+2],
			CloseHour:   raw[off+3],
			CloseMinute: raw[off+4],
			CloseSecond: raw[off+5],
		}
	}
	return out, nil
}

// WritePowerSchedules writes all 8 relay schedules (48 bytes at 0x05000020).
func (c *Client) WritePowerSchedules(ctx context.Context, senderAddr, portAddr byte, cardAddr uint16, sched [8]RelaySchedule) error {
	buf := make([]byte, 48)
	for i := 0; i < 8; i++ {
		off := i * 6
		buf[off+0] = sched[i].OpenHour
		buf[off+1] = sched[i].OpenMinute
		buf[off+2] = sched[i].OpenSecond
		buf[off+3] = sched[i].CloseHour
		buf[off+4] = sched[i].CloseMinute
		buf[off+5] = sched[i].CloseSecond
	}
	return c.WriteReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardPowerSchedule, buf)
}

// SyncFunctionCardTime writes the host clock (Y, M, D, Weekday, H, Min, Sec) to MFN300 RTC (0x05000000).
func (c *Client) SyncFunctionCardTime(ctx context.Context, senderAddr, portAddr byte, cardAddr uint16, t time.Time) error {
	yr := t.Year() - 2000
	if yr < 0 {
		yr = 0
	}
	wd := byte(t.Weekday())
	if wd == 0 {
		wd = 7 // NovaStar weekday: 1=Mon..7=Sun
	}
	payload := []byte{
		byte(yr),
		byte(t.Month()),
		byte(t.Day()),
		wd,
		byte(t.Hour()),
		byte(t.Minute()),
		byte(t.Second()),
	}
	return c.WriteReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardTime, payload)
}

// ReadFunctionCardLux reads the external light sensor attached to MFN300 (0x06000000, 5 bytes).
func (c *Client) ReadFunctionCardLux(ctx context.Context, senderAddr, portAddr byte, cardAddr uint16) (uint16, error) {
	raw, err := c.ReadReg(ctx, senderAddr, DeviceFunctionCard, portAddr, cardAddr, RegFuncCardOutDevice, 5)
	if err != nil {
		return 0, err
	}
	if len(raw) < 2 {
		return 0, fmt.Errorf("short out-device payload: %d bytes", len(raw))
	}
	// Bytes 0..1 LE encode ambient light reading in Lux (0..65535); byte 2 validity flag
	return binary.LittleEndian.Uint16(raw[0:2]), nil
}

// ReadSenderEnvLux reads the sending card onboard light sensor port (RegSenderEnvLux = 0x0200000F, 2 bytes LE).
func (c *Client) ReadSenderEnvLux(ctx context.Context, senderAddr byte) (uint16, error) {
	raw, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderEnvLux, 2)
	if err != nil {
		return 0, err
	}
	if len(raw) < 2 {
		return 0, fmt.Errorf("short env lux payload: %d bytes", len(raw))
	}
	return binary.LittleEndian.Uint16(raw[0:2]), nil
}

// BrightAdjustMode matches RegSenderBrightMode (0x0A000000).
type BrightAdjustMode byte

const (
	BrightModeManual   BrightAdjustMode = 0x00
	BrightModeSchedule BrightAdjustMode = 0x01
	BrightModeAutoLux  BrightAdjustMode = 0x02
	BrightModeSmart    BrightAdjustMode = 0x03
)

func (m BrightAdjustMode) String() string {
	switch m {
	case BrightModeManual:
		return "Manual"
	case BrightModeSchedule:
		return "Schedule (Timed)"
	case BrightModeAutoLux:
		return "Auto (Light Sensor)"
	case BrightModeSmart:
		return "Smart (Schedule + Lux)"
	default:
		return fmt.Sprintf("Unknown(0x%02X)", byte(m))
	}
}

// ParseBrightAdjustMode parses a CLI/API brightness mode string.
func ParseBrightAdjustMode(s string) (BrightAdjustMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "manual", "0":
		return BrightModeManual, nil
	case "schedule", "timed", "1":
		return BrightModeSchedule, nil
	case "auto", "autolux", "lux", "2":
		return BrightModeAutoLux, nil
	case "smart", "3":
		return BrightModeSmart, nil
	default:
		return BrightModeManual, fmt.Errorf("unknown brightness mode %q (valid: manual, schedule, auto, smart)", s)
	}
}

// MaxBrightScheduleEntries matches Sender_BrightSegemntMaxCnt = 32.
const MaxBrightScheduleEntries = 32

// BrightnessScheduleEntry represents one timed hardware brightness point stored inside the sending card.
type BrightnessScheduleEntry struct {
	Hour   byte `json:"hour"`
	Minute byte `json:"minute"`
	Global byte `json:"global"` // 0..255
	Red    byte `json:"red"`    // 0..255
	Green  byte `json:"green"`  // 0..255
	Blue   byte `json:"blue"`   // 0..255
	VRed   byte `json:"vred"`   // 0..255
}

// BrightnessSchedule represents the sending card's autonomous hardware brightness table (0x0A000000..0x0A00013F).
type BrightnessSchedule struct {
	Mode        BrightAdjustMode          `json:"mode"`
	ModeName    string                    `json:"mode_name"`
	EnableGamma bool                      `json:"enable_gamma"`
	EnableGain  bool                      `json:"enable_gain"`
	EnvLux      uint16                    `json:"env_lux"`
	Entries     []BrightnessScheduleEntry `json:"entries"`
}

// ReadBrightnessSchedule reads the sending card's autonomous brightness mode and up to 32 timed entries.
func (c *Client) ReadBrightnessSchedule(ctx context.Context, senderAddr byte) (*BrightnessSchedule, error) {
	hdr, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderBrightMode, 5)
	if err != nil {
		return nil, err
	}
	if len(hdr) < 5 {
		return nil, fmt.Errorf("short bright schedule header: %d bytes", len(hdr))
	}

	count := int(hdr[1])
	if count > MaxBrightScheduleEntries {
		count = MaxBrightScheduleEntries
	}

	bs := &BrightnessSchedule{
		Mode:        BrightAdjustMode(hdr[0]),
		ModeName:    BrightAdjustMode(hdr[0]).String(),
		EnableGamma: hdr[3] != 0,
		EnableGain:  hdr[4] != 0,
		Entries:     make([]BrightnessScheduleEntry, 0, count),
	}

	if lux, err := c.ReadSenderEnvLux(ctx, senderAddr); err == nil {
		bs.EnvLux = lux
	}

	if count == 0 {
		return bs, nil
	}

	hours, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderBrightHours, uint32(count))
	if err != nil {
		return nil, err
	}
	mins, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderBrightMinutes, uint32(count))
	if err != nil {
		return nil, err
	}
	globs, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderBrightGlobalArr, uint32(count))
	if err != nil {
		return nil, err
	}
	reds, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderBrightRedArr, uint32(count))
	if err != nil {
		return nil, err
	}
	greens, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderBrightGreenArr, uint32(count))
	if err != nil {
		return nil, err
	}
	blues, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderBrightBlueArr, uint32(count))
	if err != nil {
		return nil, err
	}
	vreds, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderBrightVRedArr, uint32(count))
	if err != nil {
		return nil, err
	}

	for i := 0; i < count; i++ {
		bs.Entries = append(bs.Entries, BrightnessScheduleEntry{
			Hour:   hours[i],
			Minute: mins[i],
			Global: globs[i],
			Red:    reds[i],
			Green:  greens[i],
			Blue:   blues[i],
			VRed:   vreds[i],
		})
	}
	return bs, nil
}

// WriteBrightnessSchedule writes the hardware brightness schedule to the sending card and optionally saves to flash.
func (c *Client) WriteBrightnessSchedule(ctx context.Context, senderAddr byte, bs *BrightnessSchedule, save bool) error {
	if bs == nil {
		return fmt.Errorf("nil brightness schedule")
	}
	if len(bs.Entries) > MaxBrightScheduleEntries {
		return fmt.Errorf("too many schedule entries: %d (max %d)", len(bs.Entries), MaxBrightScheduleEntries)
	}

	n := len(bs.Entries)
	if n > 0 {
		hours := make([]byte, n)
		mins := make([]byte, n)
		globs := make([]byte, n)
		reds := make([]byte, n)
		greens := make([]byte, n)
		blues := make([]byte, n)
		vreds := make([]byte, n)
		for i, e := range bs.Entries {
			if e.Hour > 23 || e.Minute > 59 {
				return fmt.Errorf("invalid time %02d:%02d in entry %d", e.Hour, e.Minute, i)
			}
			hours[i] = e.Hour
			mins[i] = e.Minute
			globs[i] = e.Global
			r, g, b, vr := e.Red, e.Green, e.Blue, e.VRed
			if r == 0 && g == 0 && b == 0 && vr == 0 {
				r, g, b, vr = 255, 255, 255, 255
			}
			reds[i] = r
			greens[i] = g
			blues[i] = b
			vreds[i] = vr
		}
		writes := []struct {
			addr uint32
			data []byte
		}{
			{RegSenderBrightHours, hours},
			{RegSenderBrightMinutes, mins},
			{RegSenderBrightGlobalArr, globs},
			{RegSenderBrightRedArr, reds},
			{RegSenderBrightGreenArr, greens},
			{RegSenderBrightBlueArr, blues},
			{RegSenderBrightVRedArr, vreds},
		}
		for _, w := range writes {
			if err := c.WriteReg(ctx, senderAddr, DeviceSender, 0, 0, w.addr, w.data); err != nil {
				return err
			}
		}
	}

	var enGam, enGain byte
	if bs.EnableGamma {
		enGam = 1
	}
	if bs.EnableGain {
		enGain = 1
	}
	hdr := []byte{byte(bs.Mode), byte(n), 0x00, enGam, enGain}
	if err := c.WriteReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderBrightMode, hdr); err != nil {
		return err
	}
	if save {
		return c.SaveSenderParams(ctx, senderAddr)
	}
	return nil
}
