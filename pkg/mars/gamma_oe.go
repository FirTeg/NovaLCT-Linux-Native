package mars

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
)

// GammaCurveParams configures custom 16-bit RGB Gamma LUT synthesis (0x05000000, 1536 bytes).
type GammaCurveParams struct {
	Gamma           float64    `json:"gamma"`             // Master gamma (1.0..4.0, default 2.8)
	MaxOutput       uint16     `json:"max_output"`        // Max 16-bit PWM code (default 65535)
	LowGrayOffset   int        `json:"low_gray_offset"`   // Low-gray linear lift steps (0..16)
	PerChannelGamma [3]float64 `json:"per_channel_gamma"` // Optional R,G,B gamma overrides (0 = use master)
	PerChannelGain  [3]float64 `json:"per_channel_gain"`  // Optional R,G,B output scaling 0..1 (0 = 1.0)
	InvertPolarity  bool       `json:"invert_polarity"`   // Invert output code (maxOut - val)
}

// DefaultGammaCurveParams returns standard NovaStar 2.8 16-bit gamma parameters.
func DefaultGammaCurveParams() GammaCurveParams {
	return GammaCurveParams{
		Gamma:          2.8,
		MaxOutput:      65535,
		LowGrayOffset:  0,
		PerChannelGain: [3]float64{1.0, 1.0, 1.0},
	}
}

// GenerateGammaLUT16 synthesizes an authentic 1536-byte (3x256 uint16 LE) NovaStar Gamma LUT
// plus the decoded [3][256]uint16 curves for R, G, B.
func GenerateGammaLUT16(p GammaCurveParams) ([]byte, [3][256]uint16) {
	if p.Gamma < 1.0 {
		p.Gamma = 2.8
	}
	if p.Gamma > 4.0 {
		p.Gamma = 4.0
	}
	maxOut := p.MaxOutput
	if maxOut == 0 {
		maxOut = 65535
	}

	var curves [3][256]uint16
	lut := make([]byte, 1536)

	for ch := 0; ch < 3; ch++ {
		g := p.PerChannelGamma[ch]
		if g < 1.0 || g > 4.0 {
			g = p.Gamma
		}
		gain := p.PerChannelGain[ch]
		if gain <= 0 || gain > 1.0 {
			gain = 1.0
		}

		for i := 0; i < 256; i++ {
			var v uint16
			if i == 0 {
				v = 0
			} else {
				norm := float64(i) / 255.0
				// Optional smooth low-gray linear ramp to prevent dark-level crushing on high-gamma LED walls
				powVal := math.Pow(norm, g)
				if p.LowGrayOffset > 0 && i <= p.LowGrayOffset {
					knee := float64(p.LowGrayOffset) / 255.0
					kneeOut := math.Pow(knee, g)
					linVal := kneeOut * (float64(i) / float64(p.LowGrayOffset))
					// Blend toward minimum visible code so low steps stay strictly monotonic
					if linVal > powVal {
						powVal = linVal
					}
				}
				scaled := powVal * float64(maxOut) * gain
				if scaled < 0 {
					scaled = 0
				}
				if scaled > float64(maxOut) {
					scaled = float64(maxOut)
				}
				v = uint16(math.Round(scaled))
				if p.LowGrayOffset > 0 && v < uint16(i) && i <= p.LowGrayOffset {
					v = uint16(i)
				}
			}
			if p.InvertPolarity {
				v = maxOut - v
			}
			curves[ch][i] = v
			binary.LittleEndian.PutUint16(lut[ch*512+i*2:], v)
		}
	}
	return lut, curves
}

// ReadGammaLUT reads the 1536-byte (3x256x16-bit) RGB Gamma table from RegScannerGammaTable (0x05000000).
func (c *Client) ReadGammaLUT(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16) ([3][256]uint16, []byte, error) {
	var curves [3][256]uint16
	raw, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGammaTable, 1536)
	if err != nil {
		return curves, nil, err
	}
	if len(raw) < 1536 {
		return curves, raw, fmt.Errorf("short gamma LUT: %d bytes", len(raw))
	}
	for ch := 0; ch < 3; ch++ {
		for i := 0; i < 256; i++ {
			curves[ch][i] = binary.LittleEndian.Uint16(raw[ch*512+i*2:])
		}
	}
	return curves, raw, nil
}

// WriteGammaLUT writes a 1536-byte RGB Gamma table to RegScannerGammaTable (0x05000000) and optionally saves to flash.
func (c *Client) WriteGammaLUT(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, lut1536 []byte, save bool) error {
	if len(lut1536) != 1536 {
		return fmt.Errorf("invalid gamma LUT length: %d (expected 1536)", len(lut1536))
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGammaTable, lut1536); err != nil {
		return err
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCustomGammaCfg, []byte{0x01}); err != nil {
		return err
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerRecalcParams, []byte{0x05}); err != nil {
		return err
	}
	if save {
		return c.SaveScannerParams(ctx, senderAddr, portAddr, scanAddr)
	}
	return nil
}

// OEParams configures synthesis of NovaStar Output Enable (OE) pulse-width tables
// (legacy 512B at 0x06000000 or extended 1024B at 0x11000000).
type OEParams struct {
	GrayDepth      int     `json:"gray_depth"`       // 10..16 bits (default 14)
	RefNumPerVs    int     `json:"ref_num_per_vs"`   // Refresh subfields per VSync (default 64)
	ScanRatio      int     `json:"scan_ratio"`       // Multiplex scan ratio 1/N (default 16)
	MinOEWidth     uint16  `json:"min_oe_width"`     // Minimum OE pulse width in GCLK ticks (default 24)
	LightTimeRatio float64 `json:"light_time_ratio"` // Active duty factor 0.1..1.0 (default 0.92)
	LowGrayBoost   float64 `json:"low_gray_boost"`   // Extra low-bit pulse compensation 0..2.0 (default 0.0)
	HighValid      bool    `json:"high_valid"`       // Active-high OE polarity
	Extended1024   bool    `json:"extended_1024"`    // Write 1024B NewOETable (0x11000000) vs 512B OETable (0x06000000)
}

// DefaultOEParams returns balanced defaults for 1/16 scan 14-bit PWM cabinets.
func DefaultOEParams() OEParams {
	return OEParams{
		GrayDepth:      14,
		RefNumPerVs:    64,
		ScanRatio:      16,
		MinOEWidth:     24,
		LightTimeRatio: 0.92,
		LowGrayBoost:   0.0,
		HighValid:      true,
		Extended1024:   false,
	}
}

// GenerateOETable builds a binary-weighted + subfield-balanced OE timing table (512B or 1024B LE uint16 entries).
func GenerateOETable(p OEParams) ([]byte, []uint16) {
	if p.GrayDepth < 8 {
		p.GrayDepth = 14
	}
	if p.GrayDepth > 16 {
		p.GrayDepth = 16
	}
	if p.RefNumPerVs <= 0 {
		p.RefNumPerVs = 64
	}
	if p.ScanRatio <= 0 {
		p.ScanRatio = 16
	}
	if p.MinOEWidth == 0 {
		p.MinOEWidth = 24
	}
	if p.LightTimeRatio <= 0 || p.LightTimeRatio > 1.0 {
		p.LightTimeRatio = 0.92
	}

	numEntries := 256 // 512 bytes
	if p.Extended1024 {
		numEntries = 512 // 1024 bytes
	}

	pulses := make([]uint16, numEntries)
	raw := make([]byte, numEntries*2)

	// Binary-weighted PWM subfield slot distribution across bit planes [0..GrayDepth-1],
	// repeated cleanly across subfield slots so refresh frequency scales with RefNumPerVs.
	planes := p.GrayDepth
	slotsPerPlane := numEntries / planes
	if slotsPerPlane < 1 {
		slotsPerPlane = 1
	}
	maxPulse := uint32(float64(uint32(p.MinOEWidth)<<uint(min(planes-6, 10))) * p.LightTimeRatio)
	if maxPulse > 65535 {
		maxPulse = 65535
	}

	for i := 0; i < numEntries; i++ {
		plane := i % planes
		var width uint32
		if plane < 4 {
			boost := 1.0 + p.LowGrayBoost*float64(4-plane)*0.15
			width = uint32(math.Round(float64(p.MinOEWidth) * math.Pow(2, float64(plane)) * boost * p.LightTimeRatio))
		} else {
			shift := min(plane-4, 10)
			width = uint32(math.Round(float64(p.MinOEWidth*16) * float64(uint32(1)<<uint(shift)) * p.LightTimeRatio / float64(max(p.RefNumPerVs/16, 1))))
		}
		width = min(max(width, uint32(p.MinOEWidth)), min(maxPulse, 65535))
		pulses[i] = uint16(width)
		binary.LittleEndian.PutUint16(raw[i*2:], pulses[i])
	}
	return raw, pulses
}

// ReadOETable reads either legacy 512B OETable (0x06000000) or 1024B NewOETable (0x11000000).
func (c *Client) ReadOETable(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, extended bool) ([]byte, []uint16, error) {
	addr := RegScannerOETable
	length := uint32(512)
	if extended {
		addr = RegScannerNewOETable
		length = 1024
	}
	raw, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, addr, length)
	if err != nil {
		return nil, nil, err
	}
	pulses := make([]uint16, len(raw)/2)
	for i := range pulses {
		pulses[i] = binary.LittleEndian.Uint16(raw[i*2:])
	}
	return raw, pulses, nil
}

// WriteOETable writes a 512B or 1024B OE table to the receiving card and optionally saves to SPI flash.
func (c *Client) WriteOETable(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, raw []byte, extended bool, save bool) error {
	addr := RegScannerOETable
	expected := 512
	if extended {
		addr = RegScannerNewOETable
		expected = 1024
	}
	if len(raw) != expected {
		return fmt.Errorf("invalid OE table size: %d bytes (expected %d)", len(raw), expected)
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, addr, raw); err != nil {
		return err
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerRecalcParams, []byte{0x05}); err != nil {
		return err
	}
	if save {
		return c.SaveScannerParams(ctx, senderAddr, portAddr, scanAddr)
	}
	return nil
}
