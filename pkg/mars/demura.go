package mars

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
)

// DemuraConfig controls multi-level low-grayscale Demura uniformity calibration:
//   - 3 x 2048-byte (1024 x uint16 LE) GrayScale R/G/B tables (0x21000000 / 0x22000000 / 0x23000000),
//     matching NovaStar's Bin/CommonData/Coef_R.bin, Coef_G.bin, Coef_B.bin format.
//   - 1024-byte LowGrayCodeTable (0x13000000)
//   - No-correction low-gray threshold & attenuation (0x0200009D / 0x020000A5)
//   - Low-gray compensation & enable registers (0x020000B4 / 0x02000172 / 0x01000018)
type DemuraConfig struct {
	Enabled             bool       `json:"enabled"`
	LowGrayBoost        float64    `json:"low_gray_boost"`        // 0.50..2.00 (1.0 = linear Coef_*.bin)
	ChannelTrim         [3]float64 `json:"channel_trim"`          // R/G/B low-gray color-cast trim (default 1,1,1)
	LowGrayCompensation byte       `json:"low_gray_compensation"` // 0..255 (0x020000B4)
	NoCorrThreshold     uint16     `json:"no_corr_threshold"`     // Low-gray bypass threshold (0..255)
	NoCorrAttenuation   uint16     `json:"no_corr_attenuation"`   // Low-gray transition attenuation (0..255)
}

// DefaultDemuraConfig returns neutral Demura parameters matching Coef_R/G/B.bin identity slope.
func DefaultDemuraConfig() DemuraConfig {
	return DemuraConfig{
		Enabled:             true,
		LowGrayBoost:        1.0,
		ChannelTrim:         [3]float64{1.0, 1.0, 1.0},
		LowGrayCompensation: 0,
		NoCorrThreshold:     4,
		NoCorrAttenuation:   8,
	}
}

// DemuraTables holds the 3 x 2048B RGB GrayScale coefficient LUTs + 1024B LowGrayCodeTable.
type DemuraTables struct {
	RedCoef      []byte // 2048B (1024 x uint16 LE) -> 0x21000000
	GreenCoef    []byte // 2048B (1024 x uint16 LE) -> 0x22000000
	BlueCoef     []byte // 2048B (1024 x uint16 LE) -> 0x23000000
	LowGrayCodes []byte // 1024B -> 0x13000000
}

// LoadDemuraCoefBin loads a NovaStar 2048-byte Coef_R.bin / Coef_G.bin / Coef_B.bin file.
func LoadDemuraCoefBin(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) != 2048 {
		return nil, fmt.Errorf("unexpected Demura coef bin size %d bytes in %s (expected 2048)", len(raw), path)
	}
	return raw, nil
}

// GenerateDemuraTables synthesizes 3 x 2048-byte RGB GrayScale Demura tables (matching Coef_R/G/B.bin
// step-16 layout: index i -> base code i*16 in [0..16368]) plus a 1024-byte LowGrayCodeTable.
func GenerateDemuraTables(cfg DemuraConfig) *DemuraTables {
	boost := cfg.LowGrayBoost
	if boost <= 0 {
		boost = 1.0
	}
	buildCh := func(trim float64) []byte {
		if trim <= 0 {
			trim = 1.0
		}
		buf := make([]byte, 2048)
		for i := 0; i < 1024; i++ {
			base := float64(i * 16) // Authentic Coef_R.bin linear step: 0x0000, 0x0010, ..., 0x3FF0
			// Smoothly apply low-gray boost across the lowest 256 levels, tapering to 1.0 by level 256
			factor := 1.0
			if i > 0 && i < 256 {
				w := 1.0 - float64(i)/256.0
				factor = (1.0 + (boost-1.0)*w) * (1.0 + (trim-1.0)*w)
			}
			val := math.Round(base * factor)
			if val < 0 {
				val = 0
			}
			if val > 65535 {
				val = 65535
			}
			binary.LittleEndian.PutUint16(buf[i*2:], uint16(val))
		}
		return buf
	}

	lowCodes := make([]byte, 1024)
	for i := 0; i < 512; i++ {
		v := uint16(math.Round(float64(i) * boost))
		if v > 1023 {
			v = 1023
		}
		binary.LittleEndian.PutUint16(lowCodes[i*2:], v)
	}

	return &DemuraTables{
		RedCoef:      buildCh(cfg.ChannelTrim[0]),
		GreenCoef:    buildCh(cfg.ChannelTrim[1]),
		BlueCoef:     buildCh(cfg.ChannelTrim[2]),
		LowGrayCodes: lowCodes,
	}
}

// WriteDemuraCalibration uploads GrayScale Demura R/G/B tables (0x21/22/23000000),
// LowGrayCodeTable (0x13000000), thresholds, and enables low-luminance calibration.
func (c *Client) WriteDemuraCalibration(
	ctx context.Context,
	senderAddr, portAddr byte,
	scanAddr uint16,
	cfg DemuraConfig,
	tabs *DemuraTables,
	save bool,
) error {
	if tabs == nil {
		tabs = GenerateDemuraTables(cfg)
	}
	if len(tabs.RedCoef) == 2048 {
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGrayScaleR, tabs.RedCoef); err != nil {
			return fmt.Errorf("write GrayScale R: %w", err)
		}
	}
	if len(tabs.GreenCoef) == 2048 {
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGrayScaleG, tabs.GreenCoef); err != nil {
			return fmt.Errorf("write GrayScale G: %w", err)
		}
	}
	if len(tabs.BlueCoef) == 2048 {
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGrayScaleB, tabs.BlueCoef); err != nil {
			return fmt.Errorf("write GrayScale B: %w", err)
		}
	}
	if len(tabs.LowGrayCodes) == 1024 {
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerLowGrayCodeTab, tabs.LowGrayCodes); err != nil {
			return fmt.Errorf("write LowGrayCodeTable: %w", err)
		}
	}

	var thr, att [8]byte
	for ch := 0; ch < 4; ch++ {
		binary.LittleEndian.PutUint16(thr[ch*2:], cfg.NoCorrThreshold)
		binary.LittleEndian.PutUint16(att[ch*2:], cfg.NoCorrAttenuation)
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerNoCorrThresh, thr[:]); err != nil {
		return err
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerNoCorrAtten, att[:]); err != nil {
		return err
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerLowGrayComp, []byte{cfg.LowGrayCompensation}); err != nil {
		return err
	}

	enByte := byte(0x00)
	if cfg.Enabled {
		enByte = 0x01
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGrayCoefEnable, []byte{enByte}); err != nil {
		return err
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerLowLumCorrectOn, []byte{enByte}); err != nil {
		return err
	}
	if save {
		return c.SaveScannerParams(ctx, senderAddr, portAddr, scanAddr)
	}
	return nil
}

// ReadDemuraStatus reads GrayCoefEnable (0x02000172), LowGrayComp (0x020000B4), and sample Red Demura LUT.
func (c *Client) ReadDemuraStatus(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16) (enabled bool, comp byte, sampleR []uint16, err error) {
	enB, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGrayCoefEnable, 1)
	if err != nil {
		return false, 0, nil, err
	}
	compB, _ := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerLowGrayComp, 1)
	if len(compB) == 1 {
		comp = compB[0]
	}
	rawR, rerr := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGrayScaleR, 32)
	if rerr == nil && len(rawR) >= 32 {
		sampleR = make([]uint16, 16)
		for i := 0; i < 16; i++ {
			sampleR[i] = binary.LittleEndian.Uint16(rawR[i*2:])
		}
	}
	return len(enB) == 1 && enB[0] != 0, comp, sampleR, nil
}
