package mars

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
)

// DVIConfig represents Sending Card video input & output settings (0x02000023..0x0200003B).
type DVIConfig struct {
	DVISignal     bool    `json:"dvi_signal"`
	VideoSource   byte    `json:"video_source"`   // 0x02000023 (0=DVI, 1=HDMI, 2=DP/SDI depending on model)
	Width         uint16  `json:"width"`          // 0x02000024
	Height        uint16  `json:"height"`         // 0x02000026
	OffsetX       uint16  `json:"offset_x"`       // 0x02000028
	OffsetY       uint16  `json:"offset_y"`       // 0x0200002A
	RealWidth     uint16  `json:"real_width"`     // 0x0200002C
	FieldRateHz   float64 `json:"field_rate_hz"`  // 0x0200001C
	VirtualMap    byte    `json:"virtual_map"`    // 0x02000038
	MirrorDisplay byte    `json:"mirror_display"` // 0x0200003A (0=Normal, 1=90, 2=180, 3=270 / Flip)
	Enable18Bit   bool    `json:"enable_18bit"`   // 0x0200003B
}

// ReadDVIConfig reads the sending card's DVI input resolution, offset, video source, and display flags.
func (c *Client) ReadDVIConfig(ctx context.Context, senderAddr byte) (*DVIConfig, error) {
	// Read 0x02000017..0x0200003C (37 bytes)
	raw, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderDVISignal, 37)
	if err != nil {
		return nil, err
	}
	if len(raw) < 37 {
		return nil, fmt.Errorf("short DVI register block: %d bytes", len(raw))
	}
	fr := binary.LittleEndian.Uint16(raw[0x1C-0x17 : 0x1E-0x17])
	fps := float64(fr)
	if fr > 1000 {
		fps = float64(fr) / 100.0
	}
	return &DVIConfig{
		DVISignal:     raw[0] == 0x01,
		FieldRateHz:   fps,
		VideoSource:   raw[0x23-0x17],
		Width:         binary.LittleEndian.Uint16(raw[0x24-0x17 : 0x26-0x17]),
		Height:        binary.LittleEndian.Uint16(raw[0x26-0x17 : 0x28-0x17]),
		OffsetX:       binary.LittleEndian.Uint16(raw[0x28-0x17 : 0x2A-0x17]),
		OffsetY:       binary.LittleEndian.Uint16(raw[0x2A-0x17 : 0x2C-0x17]),
		RealWidth:     binary.LittleEndian.Uint16(raw[0x2C-0x17 : 0x2E-0x17]),
		VirtualMap:    raw[0x38-0x17],
		MirrorDisplay: raw[0x3A-0x17],
		Enable18Bit:   raw[0x3B-0x17] != 0,
	}, nil
}

// WriteDVIConfig writes DVI active width/height/offset, source, mirror, virtual map, and 18-bit gamma flag.
func (c *Client) WriteDVIConfig(ctx context.Context, senderAddr byte, cfg DVIConfig, saveToFlash bool) error {
	// Write VideoSource (0x02000023) + Width/Height/OffsetX/OffsetY/RealWidth (0x02000024..0x0200002D)
	var dvi [11]byte
	dvi[0] = cfg.VideoSource
	binary.LittleEndian.PutUint16(dvi[1:3], cfg.Width)
	binary.LittleEndian.PutUint16(dvi[3:5], cfg.Height)
	binary.LittleEndian.PutUint16(dvi[5:7], cfg.OffsetX)
	binary.LittleEndian.PutUint16(dvi[7:9], cfg.OffsetY)
	rw := cfg.RealWidth
	if rw == 0 {
		rw = cfg.Width
	}
	binary.LittleEndian.PutUint16(dvi[9:11], rw)
	if err := c.WriteReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderVideoSource, dvi[:]); err != nil {
		return fmt.Errorf("write DVI geometry: %w", err)
	}

	if err := c.WriteReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderVirtualMap, []byte{cfg.VirtualMap}); err != nil {
		return err
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderMirrorDisplay, []byte{cfg.MirrorDisplay}); err != nil {
		return err
	}
	var en18 byte
	if cfg.Enable18Bit {
		en18 = 0x01
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceSender, 0, 0, RegSender18BitGammaEn, []byte{en18}); err != nil {
		return err
	}

	if saveToFlash {
		return c.SaveSenderParams(ctx, senderAddr)
	}
	return nil
}

// EDIDInfo contains parsed metadata from a 128-byte or 256-byte VESA EDID block.
type EDIDInfo struct {
	Manufacturer    string  `json:"manufacturer"`
	ProductCode     uint16  `json:"product_code"`
	EDIDVersion     string  `json:"edid_version"`
	MonitorName     string  `json:"monitor_name"`
	PreferredWidth  int     `json:"preferred_width"`
	PreferredHeight int     `json:"preferred_height"`
	PixelClockKHz   int     `json:"pixel_clock_khz"`
	HBlank          int     `json:"h_blank"`
	VBlank          int     `json:"v_blank"`
	RefreshHz       float64 `json:"refresh_hz"`
	Extensions      int     `json:"extensions"`
	BaseChecksumOK  bool    `json:"base_checksum_ok"`
	ExtChecksumOK   bool    `json:"ext_checksum_ok"`
	RawLength       int     `json:"raw_length"`
}

var edidMagic = []byte{0x00, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0x00}

// ParseEDID decodes a standard 128-byte or 256-byte VESA EDID payload.
func ParseEDID(raw []byte) (*EDIDInfo, error) {
	if len(raw) < 128 {
		return nil, fmt.Errorf("edid too short: %d bytes (need >= 128)", len(raw))
	}
	for i := 0; i < 8; i++ {
		if raw[i] != edidMagic[i] {
			return nil, errors.New("invalid VESA EDID header magic")
		}
	}

	// Decode 3-letter PNP manufacturer ID (big-endian 5-bit letters at bytes 8..9)
	mfgWord := binary.BigEndian.Uint16(raw[8:10])
	c1 := byte(((mfgWord >> 10) & 0x1F) + 'A' - 1)
	c2 := byte(((mfgWord >> 5) & 0x1F) + 'A' - 1)
	c3 := byte((mfgWord & 0x1F) + 'A' - 1)

	info := &EDIDInfo{
		Manufacturer:   string([]byte{c1, c2, c3}),
		ProductCode:    binary.LittleEndian.Uint16(raw[10:12]),
		EDIDVersion:    fmt.Sprintf("%d.%d", raw[18], raw[19]),
		Extensions:     int(raw[126]),
		BaseChecksumOK: edidBlockChecksum(raw[:128]) == 0,
		RawLength:      len(raw),
	}
	if len(raw) >= 256 {
		info.ExtChecksumOK = edidBlockChecksum(raw[128:256]) == 0
	}

	// Parse Preferred Detailed Timing Descriptor (DTD 0 at bytes 54..71)
	pclk10 := int(binary.LittleEndian.Uint16(raw[54:56]))
	if pclk10 > 0 {
		hActive := int(raw[56]) | (int(raw[58]&0xF0) << 4)
		hBlank := int(raw[57]) | (int(raw[58]&0x0F) << 8)
		vActive := int(raw[59]) | (int(raw[61]&0xF0) << 4)
		vBlank := int(raw[60]) | (int(raw[61]&0x0F) << 8)
		info.PreferredWidth = hActive
		info.PreferredHeight = vActive
		info.HBlank = hBlank
		info.VBlank = vBlank
		info.PixelClockKHz = pclk10 * 10
		totalPixels := (hActive + hBlank) * (vActive + vBlank)
		if totalPixels > 0 {
			info.RefreshHz = math.Round((float64(info.PixelClockKHz)*1000.0/float64(totalPixels))*100) / 100
		}
	}

	// Scan descriptor slots (54, 72, 90, 108) for Monitor Name (tag 0xFC)
	for off := 54; off <= 108; off += 18 {
		if raw[off] == 0x00 && raw[off+1] == 0x00 && raw[off+3] == 0xFC {
			name := strings.TrimRight(string(raw[off+5:off+18]), "\n\r\x00 ")
			info.MonitorName = name
			break
		}
	}

	return info, nil
}

// GenerateEDID builds a standards-compliant 256-byte VESA EDID 1.3 + CEA-861 v3 block
// using CVT Reduced Blanking timing suitable for NovaStar MSD300 / MCTRL / VX DVI/HDMI inputs.
func GenerateEDID(width, height int, refreshHz float64, monitorName string) ([]byte, error) {
	if width < 64 || width > 4095 || height < 64 || height > 4095 {
		return nil, fmt.Errorf("EDID resolution %dx%d out of 12-bit DTD range (64..4095)", width, height)
	}
	if refreshHz < 24 || refreshHz > 240 {
		return nil, fmt.Errorf("EDID refresh rate %.2f Hz out of range (24..240)", refreshHz)
	}
	if monitorName == "" {
		monitorName = "NOVASTAR LED"
	}

	edid := make([]byte, 256)
	copy(edid[0:8], edidMagic)

	// Manufacturer "NVS" (NovaStar): 5-bit packed ASCII (N=14, V=22, S=19)
	mfg := uint16((14 << 10) | (22 << 5) | 19)
	binary.BigEndian.PutUint16(edid[8:10], mfg)
	binary.LittleEndian.PutUint16(edid[10:12], 0x0300) // Product code (MSD300/LED)
	binary.LittleEndian.PutUint32(edid[12:16], 1)      // Serial
	edid[16] = 1                                       // Week 1
	edid[17] = 36                                      // Year 2026 (1990+36)
	edid[18] = 1                                       // EDID 1.3
	edid[19] = 3

	// Digital input (bit 7), 8-bit RGB, 120x68 cm
	edid[20] = 0x80
	edid[21] = 120
	edid[22] = 68
	edid[23] = 120  // Gamma 2.2 (2.2*100 - 100)
	edid[24] = 0x0A // RGB color + Preferred timing mode in DTD0

	// Standard sRGB chromaticity coordinates (bytes 25..34)
	copy(edid[25:35], []byte{0xEE, 0x91, 0xA3, 0x54, 0x4C, 0x99, 0x26, 0x0F, 0x50, 0x54})

	// Established timings: 640x480@60, 800x600@60, 1024x768@60
	edid[35] = 0x21
	edid[36] = 0x08
	edid[37] = 0x00

	// Standard timings unused (0x01 0x01)
	for i := 38; i < 54; i += 2 {
		edid[i] = 0x01
		edid[i+1] = 0x01
	}

	// DTD 0 (bytes 54..71): CVT Reduced Blanking timing
	hBlank := 160
	hSyncOff := 48
	hSyncW := 32
	vBlank := int(math.Max(23, math.Ceil(float64(height)*0.032)))
	vSyncOff := 3
	vSyncW := 5
	pclkHz := float64(width+hBlank) * float64(height+vBlank) * refreshHz
	pclk10k := min(int(math.Round(pclkHz/10000.0)), 0xFFFF)

	binary.LittleEndian.PutUint16(edid[54:56], uint16(pclk10k))
	edid[56] = byte(width & 0xFF)
	edid[57] = byte(hBlank & 0xFF)
	edid[58] = byte(((width >> 4) & 0xF0) | ((hBlank >> 8) & 0x0F))
	edid[59] = byte(height & 0xFF)
	edid[60] = byte(vBlank & 0xFF)
	edid[61] = byte(((height >> 4) & 0xF0) | ((vBlank >> 8) & 0x0F))
	edid[62] = byte(hSyncOff & 0xFF)
	edid[63] = byte(hSyncW & 0xFF)
	edid[64] = byte(((vSyncOff & 0x0F) << 4) | (vSyncW & 0x0F))
	edid[65] = byte(((hSyncOff >> 2) & 0xC0) | ((hSyncW >> 4) & 0x30) | ((vSyncOff >> 2) & 0x0C) | ((vSyncW >> 4) & 0x03))
	edid[66] = byte(1200 & 0xFF)
	edid[67] = byte(680 & 0xFF)
	edid[68] = byte(((1200 >> 4) & 0xF0) | ((680 >> 8) & 0x0F))
	edid[69] = 0x00
	edid[70] = 0x00
	edid[71] = 0x1E // Non-interlaced, digital separate +HSync +VSync

	// Descriptor 1 (72..89): Monitor Range Limits (tag 0xFD)
	edid[75] = 0xFD
	edid[77] = 24  // Min V rate Hz
	edid[78] = 144 // Max V rate Hz
	edid[79] = 15  // Min H rate kHz
	edid[80] = 160 // Max H rate kHz
	edid[81] = 60  // Max pixel clock 600 MHz (60 * 10 MHz)
	edid[82] = 0x00
	edid[83] = 0x0A
	for i := 84; i < 90; i++ {
		edid[i] = 0x20
	}

	// Descriptor 2 (90..107): Monitor Name (tag 0xFC)
	edid[93] = 0xFC
	nameBytes := []byte(strings.ToUpper(monitorName))
	if len(nameBytes) > 13 {
		nameBytes = nameBytes[:13]
	}
	copy(edid[95:95+len(nameBytes)], nameBytes)
	if len(nameBytes) < 13 {
		edid[95+len(nameBytes)] = 0x0A
		for i := 95 + len(nameBytes) + 1; i < 108; i++ {
			edid[i] = 0x20
		}
	}

	// Descriptor 3 (108..125): Dummy descriptor (tag 0x10)
	edid[111] = 0x10

	edid[126] = 0x01
	edid[127] = computeEDIDChecksum(edid[:127])

	// CEA-861 v3 Extension Block (bytes 128..255) with HDMI VSDB + copy of DTD0
	ext := edid[128:256]
	ext[0] = 0x02 // CEA Extension tag
	ext[1] = 0x03 // Revision 3
	ext[2] = 0x12 // DTD start offset (18)
	ext[3] = 0x71 // Underscan + Basic Audio + YCbCr 4:4:4 + YCbCr 4:2:2 + 1 native DTD

	// Video Data Block (4 bytes: VIC 16=1080p60, VIC 4=720p60, VIC 31=1080p50)
	ext[4] = 0x43 // Tag 2 (Video), len 3
	ext[5] = 0x90 // VIC 16 native
	ext[6] = 0x04 // VIC 4
	ext[7] = 0x1F // VIC 31

	// Vendor-Specific Data Block (HDMI 1.4 IEEE OUI 00-0C-03)
	ext[8] = 0x67 // Tag 3 (VSDB), len 7
	ext[9] = 0x03
	ext[10] = 0x0C
	ext[11] = 0x00
	ext[12] = 0x10 // Source physical addr 1.0.0.0
	ext[13] = 0x00
	ext[14] = 0x38 // Deep color 30/36-bit
	ext[15] = 0x3C // Max TMDS clock 300 MHz (60 * 5 MHz)

	// Duplicate preferred DTD inside CEA extension at offset 18
	copy(ext[18:36], edid[54:72])
	ext[127] = computeEDIDChecksum(ext[:127])

	return edid, nil
}

func edidBlockChecksum(block []byte) byte {
	var sum byte
	for _, b := range block {
		sum += b
	}
	return sum
}

func computeEDIDChecksum(first127 []byte) byte {
	var sum byte
	for _, b := range first127 {
		sum += b
	}
	return byte(0 - sum)
}

// ReadEDID reads the 256-byte VESA EDID from the sending card (RegSenderEDIDSpace = 0x08000000).
func (c *Client) ReadEDID(ctx context.Context, senderAddr byte) ([]byte, *EDIDInfo, error) {
	raw, err := c.ReadReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderEDIDSpace, 256)
	if err != nil {
		return nil, nil, err
	}
	info, err := ParseEDID(raw)
	return raw, info, err
}

// WriteEDID writes a 256-byte (or 128-byte padded) VESA EDID to the sending card (0x08000000).
func (c *Client) WriteEDID(ctx context.Context, senderAddr byte, raw []byte, saveToFlash bool) error {
	if len(raw) != 128 && len(raw) != 256 {
		return fmt.Errorf("EDID must be 128 or 256 bytes, got %d", len(raw))
	}
	if _, err := ParseEDID(raw); err != nil {
		return fmt.Errorf("refusing to write invalid EDID: %w", err)
	}
	buf := make([]byte, 256)
	copy(buf, raw)
	if err := c.WriteReg(ctx, senderAddr, DeviceSender, 0, 0, RegSenderEDIDSpace, buf); err != nil {
		return fmt.Errorf("write EDID to 0x%08X: %w", RegSenderEDIDSpace, err)
	}
	if saveToFlash {
		return c.SaveSenderParams(ctx, senderAddr)
	}
	return nil
}

// SaveEDIDFile writes raw EDID bytes to disk (.edid).
func SaveEDIDFile(path string, raw []byte) error {
	return os.WriteFile(path, raw, 0644)
}

// LoadEDIDFile loads and validates an .edid binary file from disk.
func LoadEDIDFile(path string) ([]byte, *EDIDInfo, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	info, err := ParseEDID(raw)
	if err != nil {
		return nil, nil, err
	}
	return raw, info, nil
}
