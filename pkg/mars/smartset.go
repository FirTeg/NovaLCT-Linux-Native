package mars

import (
	"context"
	"encoding/binary"
	"fmt"
	"strings"
)

// SmartSettingConfig describes LED module geometry, polarity, scan ratio, and routing.
type SmartSettingConfig struct {
	ChipType          byte     `json:"chip_type"`
	ChipName          string   `json:"chip_name"`
	ModuleWidth       byte     `json:"module_width"`
	ModuleHeight      byte     `json:"module_height"`
	CabinetCols       byte     `json:"cabinet_cols"`
	CabinetRows       byte     `json:"cabinet_rows"`
	ModuleGroups      byte     `json:"module_groups"`
	DecodeType        byte     `json:"decode_type"`    // 0=Static, 1=138, 2=595, 3=5958
	DataDirection     byte     `json:"data_direction"` // 0=Horizontal, 1=Vertical
	CascadeDir        byte     `json:"cascade_dir"`    // 0=R->L, 1=L->R, 2=B->T, 3=T->B
	OEPolarity        byte     `json:"oe_polarity"`    // 0=HighEnable, 1=LowEnable
	DataPolarity      byte     `json:"data_polarity"`  // 0=HighEnable, 1=LowEnable
	RGBOrder          string   `json:"rgb_order"`      // RGB, RBG, GRB, GBR, BRG, BGR
	LitRows           int      `json:"lit_rows"`       // Simultaneously lit rows during scan probe
	ScanRatio         byte     `json:"scan_ratio"`     // 1/N scan ratio
	SerpentineRouting bool     `json:"serpentine_routing"`
	CustomTraceCoords [][2]int `json:"custom_trace_coords,omitempty"`
	GrayDepth         byte     `json:"gray_depth"`
	RefNumPerVs       uint16   `json:"ref_num_vs"`
	Gamma             float64  `json:"gamma"`
	MinOEWidth        uint16   `json:"min_oe_width"`
}

// DefaultSmartSettingConfig returns a standard P2.5 / P3.91 256x256 (4x4 modules of 64x64, 1/16 scan) wizard state.
func DefaultSmartSettingConfig() SmartSettingConfig {
	return SmartSettingConfig{
		ChipType:          0x22,
		ChipName:          "ICND2153P",
		ModuleWidth:       64,
		ModuleHeight:      64,
		CabinetCols:       4,
		CabinetRows:       4,
		ModuleGroups:      2,
		DecodeType:        1, // 138 decode
		OEPolarity:        0,
		DataPolarity:      0,
		RGBOrder:          "RGB",
		LitRows:           4,
		ScanRatio:         16,
		SerpentineRouting: true,
		GrayDepth:         14,
		RefNumPerVs:       64,
		Gamma:             2.8,
		MinOEWidth:        24,
	}
}

// DeriveScanRatio computes 1/N scan ratio from module height, data groups, and observed lit rows.
func DeriveScanRatio(moduleHeight, moduleGroups, litRows int) byte {
	if litRows <= 0 {
		litRows = 1
	}
	if moduleGroups <= 0 {
		moduleGroups = 1
	}
	rowsPerGroup := moduleHeight / moduleGroups
	if rowsPerGroup <= 0 {
		rowsPerGroup = moduleHeight
	}
	scan := rowsPerGroup / litRows
	if scan < 1 {
		scan = 1
	}
	if scan > 128 {
		scan = 128
	}
	return byte(scan)
}

// EnterSmartSetMode switches the receiving card into Smart Setting visual probe mode (0x02000104 = 0x01).
func (c *Client) EnterSmartSetMode(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16) error {
	return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerSmartSetMode, []byte{0x01})
}

// ExitSmartSetMode returns the receiving card from Smart Setting mode to normal display (0x02000104 = 0x00).
func (c *Client) ExitSmartSetMode(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16) error {
	return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerSmartSetMode, []byte{0x00})
}

// SmartSetShowState displays a visual verification color/line state during Smart Setting Steps 2 & 3.
func (c *Client) SmartSetShowState(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, mode TestMode) error {
	return c.SetTestMode(ctx, senderAddr, portAddr, scanAddr, mode)
}

// BuildModuleRunLineTable constructs a 1664-byte (0x680) ModuleRunLineTable for RegScannerModuleRunLine (0x03000000).
// Each 2-byte LE entry maps logical shift-register tap index -> (row << 8 | col) within one scan group.
func BuildModuleRunLineTable(cfg SmartSettingConfig) []byte {
	const tableBytes = 1664
	out := make([]byte, tableBytes)

	w := int(cfg.ModuleWidth)
	h := int(cfg.ModuleHeight)
	groups := int(cfg.ModuleGroups)
	scan := int(cfg.ScanRatio)
	if w <= 0 {
		w = 64
	}
	if h <= 0 {
		h = 64
	}
	if groups <= 0 {
		groups = 1
	}
	if scan <= 0 {
		scan = 16
	}

	// If user recorded manual trace points in Step 4, encode them directly
	if len(cfg.CustomTraceCoords) > 0 {
		for i, pt := range cfg.CustomTraceCoords {
			if i*2+1 >= tableBytes {
				break
			}
			val := (uint16(pt[1]&0xFF) << 8) | uint16(pt[0]&0xFF)
			binary.LittleEndian.PutUint16(out[i*2:], val)
		}
		return out
	}

	// Compute rows folded per shift register (e.g. 64px / 2 groups / 16 scan = 2 folded rows per scan)
	rowsPerGroup := h / groups
	if rowsPerGroup < 1 {
		rowsPerGroup = 1
	}
	foldRows := rowsPerGroup / scan
	if foldRows < 1 {
		foldRows = 1
	}

	idx := 0
	for fr := 0; fr < foldRows; fr++ {
		for x := 0; x < w; x++ {
			if idx*2+1 >= tableBytes {
				break
			}
			px := x
			if cfg.SerpentineRouting && fr%2 == 1 {
				px = w - 1 - x
			}
			val := (uint16(fr&0xFF) << 8) | uint16(px&0xFF)
			binary.LittleEndian.PutUint16(out[idx*2:], val)
			idx++
		}
	}
	return out
}

// BuildScanBoardRunLineTable constructs a 2048-byte (0x800) ScanBoardRunLineTable for 0x04000000
// defining the HUB75 data-group row mapping across the cabinet.
func BuildScanBoardRunLineTable(cfg SmartSettingConfig) []byte {
	const tableBytes = 2048
	out := make([]byte, tableBytes)

	cabH := int(cfg.ModuleHeight) * int(cfg.CabinetRows)
	if cabH <= 0 {
		cabH = 256
	}
	totalGroups := int(cfg.ModuleGroups) * int(cfg.CabinetRows)
	if totalGroups <= 0 {
		totalGroups = 16
	}
	rowsPerGroup := cabH / totalGroups
	if rowsPerGroup < 1 {
		rowsPerGroup = 1
	}

	for g := 0; g < totalGroups && g < 128; g++ {
		startRow := g * rowsPerGroup
		if cfg.CascadeDir == 2 { // Bottom -> Top
			startRow = cabH - (g+1)*rowsPerGroup
			if startRow < 0 {
				startRow = 0
			}
		}
		if g*2+1 < tableBytes {
			binary.LittleEndian.PutUint16(out[g*2:], uint16(startRow))
		}
	}
	return out
}

// BuildReceivingCardConfig converts a SmartSettingConfig into a complete sendable ReceivingCardConfig
// (512-byte parameter block + 1536-byte Gamma LUT).
func (cfg SmartSettingConfig) BuildReceivingCardConfig() *ReceivingCardConfig {
	if cfg.ModuleWidth == 0 {
		cfg.ModuleWidth = 64
	}
	if cfg.ModuleHeight == 0 {
		cfg.ModuleHeight = 64
	}
	if cfg.CabinetCols == 0 {
		cfg.CabinetCols = 4
	}
	if cfg.CabinetRows == 0 {
		cfg.CabinetRows = 4
	}
	if cfg.ModuleGroups == 0 {
		cfg.ModuleGroups = 2
	}
	if cfg.ScanRatio == 0 {
		if cfg.LitRows > 0 {
			cfg.ScanRatio = DeriveScanRatio(int(cfg.ModuleHeight), int(cfg.ModuleGroups), cfg.LitRows)
		} else {
			cfg.ScanRatio = 16
		}
	}
	if cfg.GrayDepth == 0 {
		cfg.GrayDepth = 14
	}
	if cfg.RefNumPerVs == 0 {
		cfg.RefNumPerVs = 64
	}
	if cfg.Gamma < 1.0 || cfg.Gamma > 4.0 {
		cfg.Gamma = 2.8
	}

	totalGroups := byte(int(cfg.ModuleGroups) * int(cfg.CabinetRows))
	cabW := uint16(cfg.ModuleWidth) * uint16(cfg.CabinetCols)
	cabH := uint16(cfg.ModuleHeight) * uint16(cfg.CabinetRows)

	gp := DefaultGammaCurveParams()
	gp.Gamma = cfg.Gamma
	lut, _ := GenerateGammaLUT16(gp)

	rc := &ReceivingCardConfig{
		Gamma:            cfg.Gamma,
		GlobalBrightness: 204,
		RedBrightness:    255,
		GreenBrightness:  255,
		BlueBrightness:   255,
		VRedBrightness:   255,
		DataDirection:    cfg.DataDirection,
		ModuleWidth:      cfg.ModuleWidth,
		ModuleHeight:     cfg.ModuleHeight,
		ChipType:         cfg.ChipType,
		ScanType:         cfg.ScanRatio,
		OEPolarity:       cfg.OEPolarity,
		DecodeType:       cfg.DecodeType,
		ModuleGroups:     cfg.ModuleGroups,
		CabinetCols:      cfg.CabinetCols,
		CabinetRows:      cfg.CabinetRows,
		CabinetWidth:     cabW,
		CabinetHeight:    cabH,
		PhysDataGroups:   totalGroups,
		CascadeDir:       cfg.CascadeDir,
		LogicDataGroups:  totalGroups,
		GrayDepth:        cfg.GrayDepth,
		RefNumPerVs:      cfg.RefNumPerVs,
		ParamBlock512:    make([]byte, 512),
		GammaTable:       lut,
	}
	// Encode RGB channel swap nibble into ParamBlock512[0x1D] (standard NovaStar RGB order byte)
	rc.ParamBlock512[0x1D] = encodeRGBOrder(cfg.RGBOrder)
	rc.ParamBlock512[0x1E] = cfg.DataPolarity
	rc.ParamBlock512 = rc.BuildParamBlock512()
	return rc
}

func encodeRGBOrder(order string) byte {
	switch strings.ToUpper(strings.TrimSpace(order)) {
	case "RBG":
		return 1
	case "GRB":
		return 2
	case "GBR":
		return 3
	case "BRG":
		return 4
	case "BGR":
		return 5
	default:
		return 0 // RGB
	}
}

// ApplySmartSetting writes parameter block, Module/ScanBoard RunLine tables,
// Gamma LUT, and OE table to a receiving card, then recalculates derived FPGA state.
func (c *Client) ApplySmartSetting(
	ctx context.Context,
	senderAddr, portAddr byte,
	scanAddr uint16,
	cfg SmartSettingConfig,
	save bool,
) (*ReceivingCardConfig, error) {
	rc := cfg.BuildReceivingCardConfig()
	modRun := BuildModuleRunLineTable(cfg)
	sbRun := BuildScanBoardRunLineTable(cfg)

	oeParams := DefaultOEParams()
	oeParams.GrayDepth = int(rc.GrayDepth)
	oeParams.ScanRatio = int(rc.ScanType)
	oeParams.RefNumPerVs = int(rc.RefNumPerVs)
	if cfg.MinOEWidth > 0 {
		oeParams.MinOEWidth = cfg.MinOEWidth
	}
	oeRaw, _ := GenerateOETable(oeParams)

	_ = c.ExitSmartSetMode(ctx, senderAddr, portAddr, scanAddr)
	_ = c.SetTestMode(ctx, senderAddr, portAddr, scanAddr, TestModeNormal)

	if err := c.SendReceivingCardConfig(ctx, senderAddr, portAddr, scanAddr, rc, false); err != nil {
		return nil, fmt.Errorf("send smartset parameters: %w", err)
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerModuleRunLine, modRun); err != nil {
		return nil, fmt.Errorf("write module runline table: %w", err)
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerBoardRunLine, sbRun); err != nil {
		return nil, fmt.Errorf("write scanboard runline table: %w", err)
	}
	if len(cfg.CustomTraceCoords) == 0 {
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGenLinearRunLine, []byte{0x05}); err != nil {
			return nil, fmt.Errorf("trigger linear scanboard runline: %w", err)
		}
	}
	if err := c.WriteOETable(ctx, senderAddr, portAddr, scanAddr, oeRaw, false, false); err != nil {
		return nil, fmt.Errorf("write OE table: %w", err)
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerRecalcParams, []byte{0x05}); err != nil {
		return nil, err
	}
	if save {
		if err := c.SaveScannerParams(ctx, senderAddr, portAddr, scanAddr); err != nil {
			return nil, fmt.Errorf("save smartset to flash: %w", err)
		}
	}
	return rc, nil
}
