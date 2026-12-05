package mars

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// RcfgxEntry describes one file inside an .rcfgx archive.
type RcfgxEntry struct {
	Name string `json:"name"`
	Size uint64 `json:"size"`
}

// RcfgxSummary holds key parsed properties from a NovaStar .rcfgx or legacy .rcfg XML file.
type RcfgxSummary struct {
	FilePath    string            `json:"file_path"`
	IsZip       bool              `json:"is_zip"`
	Entries     []RcfgxEntry      `json:"entries"`
	Properties  map[string]string `json:"properties"`
	XMLFiles    []string          `json:"xml_files"`
	BinaryFiles []string          `json:"binary_files"`
}

// ReceivingCardConfig holds the structured Mars 3G receiving card configuration
// mapped onto the 512-byte register block at 0x02000000 plus optional LUT/runline tables.
type ReceivingCardConfig struct {
	ModelID          uint16  `json:"model_id"`
	ModelName        string  `json:"model_name"`
	CabinetWidth     uint16  `json:"cabinet_width"`     // 0x02000017 (2B LE)
	CabinetHeight    uint16  `json:"cabinet_height"`    // 0x02000019 (2B LE)
	ModuleWidth      byte    `json:"module_width"`      // 0x0200000A
	ModuleHeight     byte    `json:"module_height"`     // 0x0200000B
	CabinetCols      byte    `json:"cabinet_cols"`      // 0x02000015
	CabinetRows      byte    `json:"cabinet_rows"`      // 0x02000016
	ChipType         byte    `json:"chip_type"`         // 0x0200000C
	ScanType         byte    `json:"scan_type"`         // 0x0200000D (1/N scan)
	OEPolarity       byte    `json:"oe_polarity"`       // 0x0200000E (0=HighEnable, 1=LowEnable)
	DecodeType       byte    `json:"decode_type"`       // 0x0200000F
	DataDirection    byte    `json:"data_direction"`    // 0x02000009 (0=Horiz, 1=Vert)
	ModuleGroups     byte    `json:"module_groups"`     // 0x02000010
	PhysDataGroups   byte    `json:"phys_data_groups"`  // 0x0200001B
	LogicDataGroups  byte    `json:"logic_data_groups"` // 0x02000022
	CascadeDir       byte    `json:"cascade_dir"`       // 0x0200001C
	GrayDepth        byte    `json:"gray_depth"`        // 0x02000025
	GrayMode         byte    `json:"gray_mode"`         // 0x02000026
	RefNumPerVs      uint16  `json:"ref_num_per_vs"`    // 0x02000027 (2B LE)
	Gamma            float64 `json:"gamma"`             // 0x02000000 (gamma * 10)
	GlobalBrightness byte    `json:"global_brightness"` // 0x02000001
	RedBrightness    byte    `json:"red_brightness"`    // 0x02000002
	GreenBrightness  byte    `json:"green_brightness"`  // 0x02000003
	BlueBrightness   byte    `json:"blue_brightness"`   // 0x02000004
	VRedBrightness   byte    `json:"vred_brightness"`   // 0x02000005

	// Raw binary tables read from or destined for receiving card register spaces
	ParamBlock512 []byte `json:"-"` // 0x02000000 (512B)
	GammaTable    []byte `json:"-"` // 0x05000000 (1536B: R+G+B 16-bit LUTs)
	OETable       []byte `json:"-"` // 0x06000000 (optional)
	ModuleRunLine []byte `json:"-"` // 0x03000000 (optional)
	BoardRunLine  []byte `json:"-"` // 0x04000000 (optional)
}

// ParseParamBlock512 populates structured fields from the 512-byte parameter block at 0x02000000.
func ParseParamBlock512(block []byte) *ReceivingCardConfig {
	buf := make([]byte, 512)
	copy(buf, block)
	cfg := &ReceivingCardConfig{
		Gamma:            float64(buf[0x00]) / 10.0,
		GlobalBrightness: buf[0x01],
		RedBrightness:    buf[0x02],
		GreenBrightness:  buf[0x03],
		BlueBrightness:   buf[0x04],
		VRedBrightness:   buf[0x05],
		DataDirection:    buf[0x09],
		ModuleWidth:      buf[0x0A],
		ModuleHeight:     buf[0x0B],
		ChipType:         buf[0x0C],
		ScanType:         buf[0x0D],
		OEPolarity:       buf[0x0E],
		DecodeType:       buf[0x0F],
		ModuleGroups:     buf[0x10],
		CabinetCols:      buf[0x15],
		CabinetRows:      buf[0x16],
		CabinetWidth:     binary.LittleEndian.Uint16(buf[0x17:0x19]),
		CabinetHeight:    binary.LittleEndian.Uint16(buf[0x19:0x1B]),
		PhysDataGroups:   buf[0x1B],
		CascadeDir:       buf[0x1C],
		LogicDataGroups:  buf[0x22],
		GrayDepth:        buf[0x25],
		GrayMode:         buf[0x26],
		RefNumPerVs:      binary.LittleEndian.Uint16(buf[0x27:0x29]),
		ParamBlock512:    buf,
	}
	return cfg
}

// BuildParamBlock512 merges the structured fields back into ParamBlock512 (preserving any unknown/chip-specific bytes).
func (cfg *ReceivingCardConfig) BuildParamBlock512() []byte {
	buf := make([]byte, 512)
	if len(cfg.ParamBlock512) > 0 {
		copy(buf, cfg.ParamBlock512)
	}
	if cfg.Gamma >= 1.0 && cfg.Gamma <= 4.0 {
		buf[0x00] = byte(cfg.Gamma*10.0 + 0.5)
	}
	buf[0x01] = cfg.GlobalBrightness
	buf[0x02] = cfg.RedBrightness
	buf[0x03] = cfg.GreenBrightness
	buf[0x04] = cfg.BlueBrightness
	buf[0x05] = cfg.VRedBrightness
	buf[0x09] = cfg.DataDirection
	buf[0x0A] = cfg.ModuleWidth
	buf[0x0B] = cfg.ModuleHeight
	buf[0x0C] = cfg.ChipType
	buf[0x0D] = cfg.ScanType
	buf[0x0E] = cfg.OEPolarity
	buf[0x0F] = cfg.DecodeType
	buf[0x10] = cfg.ModuleGroups
	buf[0x15] = cfg.CabinetCols
	buf[0x16] = cfg.CabinetRows
	binary.LittleEndian.PutUint16(buf[0x17:0x19], cfg.CabinetWidth)
	binary.LittleEndian.PutUint16(buf[0x19:0x1B], cfg.CabinetHeight)
	buf[0x1B] = cfg.PhysDataGroups
	buf[0x1C] = cfg.CascadeDir
	buf[0x22] = cfg.LogicDataGroups
	buf[0x25] = cfg.GrayDepth
	buf[0x26] = cfg.GrayMode
	binary.LittleEndian.PutUint16(buf[0x27:0x29], cfg.RefNumPerVs)
	cfg.ParamBlock512 = buf
	return buf
}

// ReadReceivingCardConfig reads back the complete 512B parameter block (0x02000000) and 1536B Gamma LUT (0x05000000)
// from a live receiving card so it can be edited or exported as an .rcfgx archive.
func (c *Client) ReadReceivingCardConfig(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16) (*ReceivingCardConfig, error) {
	hdr, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerModelID, 2)
	if err != nil {
		return nil, fmt.Errorf("read scanner model: %w", err)
	}
	modelID := binary.LittleEndian.Uint16(hdr)

	block, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGamma, 512)
	if err != nil {
		return nil, fmt.Errorf("read 512B param block (0x02000000): %w", err)
	}
	cfg := ParseParamBlock512(block)
	cfg.ModelID = modelID
	cfg.ModelName = ModelName(modelID)

	// Read 16-bit R/G/B Gamma LUTs (0x05000000, 1536B)
	if gammaLUT, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGammaTable, 1536); err == nil && len(gammaLUT) == 1536 {
		cfg.GammaTable = gammaLUT
	}
	return cfg, nil
}

// SendReceivingCardConfig writes the receiving card parameter block (0x02000000) plus any Gamma/OE/RunLine tables,
// triggers parameter recalculation (0x01000012), and optionally solidifies to SPI flash (0x01000011).
func (c *Client) SendReceivingCardConfig(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, cfg *ReceivingCardConfig, saveToFlash bool) error {
	block := cfg.BuildParamBlock512()

	// Write core parameters 0x02000000..0x020000FF (avoiding overwriting volatile 0x02000100 Kill/Lock/Test unless set)
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGamma, block[:0x100]); err != nil {
		return fmt.Errorf("write scanner param block 0x02000000: %w", err)
	}
	if len(cfg.GammaTable) > 0 {
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerGammaTable, cfg.GammaTable); err != nil {
			return fmt.Errorf("write scanner gamma table 0x05000000: %w", err)
		}
	}
	if len(cfg.OETable) > 0 {
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerOETable, cfg.OETable); err != nil {
			return fmt.Errorf("write scanner OE table 0x06000000: %w", err)
		}
	}
	if len(cfg.ModuleRunLine) > 0 {
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerModuleRunLine, cfg.ModuleRunLine); err != nil {
			return fmt.Errorf("write module runline 0x03000000: %w", err)
		}
	}
	if len(cfg.BoardRunLine) > 0 {
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerBoardRunLine, cfg.BoardRunLine); err != nil {
			return fmt.Errorf("write scanboard runline 0x04000000: %w", err)
		}
	}

	// Trigger hardware parameter recalculation (0x01000012)
	_ = c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerRecalcParams, []byte{0x05})

	if saveToFlash {
		if err := c.SaveScannerParams(ctx, senderAddr, portAddr, scanAddr); err != nil {
			return fmt.Errorf("save scanner to SPI flash: %w", err)
		}
	}
	return nil
}

// ExportRcfgx writes a NovaStar-compatible ZIP .rcfgx archive containing Config.xml + binary tables.
func ExportRcfgx(path string, cfg *ReceivingCardConfig) error {
	block := cfg.BuildParamBlock512()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	type xmlScanBoard struct {
		XMLName                   xml.Name `xml:"ScanBoardProperty"`
		Model                     string   `xml:"Model"`
		ModelID                   uint16   `xml:"ModelID"`
		Width                     uint16   `xml:"Width"`
		Height                    uint16   `xml:"Height"`
		ModuleWidth               byte     `xml:"ModuleWidth"`
		ModuleHeight              byte     `xml:"ModuleHeight"`
		CabinetCols               byte     `xml:"CabinetCols"`
		CabinetRows               byte     `xml:"CabinetRows"`
		DriverChipType            byte     `xml:"DriverChipType"`
		ScanType                  byte     `xml:"ScanType"`
		OEPolarity                byte     `xml:"OEPolarity"`
		DecodeType                byte     `xml:"DecodeType"`
		DataDirection             byte     `xml:"DataDirection"`
		PhysicalTotalDataGroupNum byte     `xml:"PhysicalTotalDataGroupNum"`
		TotalDataGroupNum         byte     `xml:"TotalDataGroupNum"`
		GrayDepth                 byte     `xml:"GrayDepth"`
		RefNumPerVs               uint16   `xml:"RefNumPerVs"`
		Gamma                     string   `xml:"Gamma"`
		GlobalBrightness          byte     `xml:"GlobalBrightness"`
	}

	xmlObj := xmlScanBoard{
		Model:                     cfg.ModelName,
		ModelID:                   cfg.ModelID,
		Width:                     cfg.CabinetWidth,
		Height:                    cfg.CabinetHeight,
		ModuleWidth:               cfg.ModuleWidth,
		ModuleHeight:              cfg.ModuleHeight,
		CabinetCols:               cfg.CabinetCols,
		CabinetRows:               cfg.CabinetRows,
		DriverChipType:            cfg.ChipType,
		ScanType:                  cfg.ScanType,
		OEPolarity:                cfg.OEPolarity,
		DecodeType:                cfg.DecodeType,
		DataDirection:             cfg.DataDirection,
		PhysicalTotalDataGroupNum: cfg.PhysDataGroups,
		TotalDataGroupNum:         cfg.LogicDataGroups,
		GrayDepth:                 cfg.GrayDepth,
		RefNumPerVs:               cfg.RefNumPerVs,
		Gamma:                     fmt.Sprintf("%.1f", cfg.Gamma),
		GlobalBrightness:          cfg.GlobalBrightness,
	}

	xmlBytes, err := xml.MarshalIndent(xmlObj, "", "  ")
	if err != nil {
		return err
	}
	xmlDoc := append([]byte(xml.Header), xmlBytes...)

	writeEntry := func(name string, content []byte) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(content)
		return err
	}

	if err := writeEntry("Config.xml", xmlDoc); err != nil {
		return err
	}
	if err := writeEntry("ParamBlock.bin", block); err != nil {
		return err
	}
	if len(cfg.GammaTable) > 0 {
		if err := writeEntry("GammaTable.bin", cfg.GammaTable); err != nil {
			return err
		}
	}
	if len(cfg.OETable) > 0 {
		if err := writeEntry("OETable.bin", cfg.OETable); err != nil {
			return err
		}
	}
	if len(cfg.ModuleRunLine) > 0 {
		if err := writeEntry("ModuleRunLine.bin", cfg.ModuleRunLine); err != nil {
			return err
		}
	}
	if len(cfg.BoardRunLine) > 0 {
		if err := writeEntry("BoardRunLine.bin", cfg.BoardRunLine); err != nil {
			return err
		}
	}

	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0644)
}

// LoadRcfgxForSend loads an .rcfgx (ZIP) or .rcfg (XML) file into a ReceivingCardConfig ready to transmit to hardware.
func LoadRcfgxForSend(path string) (*ReceivingCardConfig, *RcfgxSummary, error) {
	sum, err := InspectRcfgx(path)
	if err != nil {
		return nil, nil, err
	}

	cfg := &ReceivingCardConfig{
		Gamma:            2.8,
		GlobalBrightness: 255,
		RedBrightness:    255,
		GreenBrightness:  255,
		BlueBrightness:   255,
		VRedBrightness:   255,
	}

	// If ZIP contains ParamBlock.bin / GammaTable.bin / OETable.bin, load them first
	if sum.IsZip {
		raw, err := os.ReadFile(path)
		if err == nil {
			if zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw))); err == nil {
				for _, f := range zr.File {
					low := strings.ToLower(filepath.Base(f.Name))
					rc, err := f.Open()
					if err != nil {
						continue
					}
					b, _ := io.ReadAll(io.LimitReader(rc, 2*1024*1024))
					_ = rc.Close()
					switch {
					case low == "paramblock.bin" && len(b) >= 256:
						cfg = ParseParamBlock512(b)
					case strings.Contains(low, "gamma") && strings.HasSuffix(low, ".bin"):
						cfg.GammaTable = b
					case strings.Contains(low, "oe") && strings.HasSuffix(low, ".bin"):
						cfg.OETable = b
					case strings.Contains(low, "modulerunline") && strings.HasSuffix(low, ".bin"):
						cfg.ModuleRunLine = b
					case strings.Contains(low, "boardrunline") && strings.HasSuffix(low, ".bin"):
						cfg.BoardRunLine = b
					}
				}
			}
		}
	}

	// Overlay parsed XML properties
	if v, ok := sum.Properties["Model"]; ok {
		cfg.ModelName = v
	} else if v, ok := sum.Properties["Modle"]; ok {
		cfg.ModelName = v
	}
	if n, ok := parseUintProp(sum.Properties, "ModelID"); ok {
		cfg.ModelID = uint16(n)
	}
	if n, ok := parseUintProp(sum.Properties, "Width"); ok {
		cfg.CabinetWidth = uint16(n)
	}
	if n, ok := parseUintProp(sum.Properties, "Height"); ok {
		cfg.CabinetHeight = uint16(n)
	}
	if n, ok := parseUintProp(sum.Properties, "ModuleWidth"); ok {
		cfg.ModuleWidth = byte(n)
	}
	if n, ok := parseUintProp(sum.Properties, "ModuleHeight"); ok {
		cfg.ModuleHeight = byte(n)
	}
	if n, ok := parseUintProp(sum.Properties, "CabinetCols"); ok {
		cfg.CabinetCols = byte(n)
	}
	if n, ok := parseUintProp(sum.Properties, "CabinetRows"); ok {
		cfg.CabinetRows = byte(n)
	}
	if n, ok := parseUintProp(sum.Properties, "DriverChipType"); ok {
		cfg.ChipType = byte(n)
	}
	if n, ok := parseUintProp(sum.Properties, "ScanType"); ok {
		cfg.ScanType = byte(n)
	}
	if n, ok := parseUintProp(sum.Properties, "OEPolarity"); ok {
		cfg.OEPolarity = byte(n)
	}
	if n, ok := parseUintProp(sum.Properties, "DecodeType"); ok {
		cfg.DecodeType = byte(n)
	}
	if n, ok := parseUintProp(sum.Properties, "PhysicalTotalDataGroupNum"); ok {
		cfg.PhysDataGroups = byte(n)
	}
	if n, ok := parseUintProp(sum.Properties, "TotalDataGroupNum"); ok {
		cfg.LogicDataGroups = byte(n)
	}
	if n, ok := parseUintProp(sum.Properties, "GrayDepth"); ok {
		cfg.GrayDepth = byte(n)
	}
	if n, ok := parseUintProp(sum.Properties, "RefNumPerVs"); ok {
		cfg.RefNumPerVs = uint16(n)
	}
	if s, ok := sum.Properties["Gamma"]; ok {
		if f, err := strconv.ParseFloat(s, 64); err == nil && f >= 1.0 && f <= 4.0 {
			cfg.Gamma = f
		}
	}
	if n, ok := parseUintProp(sum.Properties, "GlobalBrightness"); ok {
		cfg.GlobalBrightness = byte(n)
	}

	cfg.BuildParamBlock512()
	return cfg, sum, nil
}

func parseUintProp(props map[string]string, key string) (uint64, bool) {
	s, ok := props[key]
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(strings.TrimSpace(s), 0, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

var interestingXMLKeys = map[string]bool{
	"Width":                     true,
	"Height":                    true,
	"StandardLedModuleProp":     true,
	"ModuleWidth":               true,
	"ModuleHeight":              true,
	"CabinetCols":               true,
	"CabinetRows":               true,
	"DriverChipType":            true,
	"ScanType":                  true,
	"OEPolarity":                true,
	"DecodeType":                true,
	"DataDirection":             true,
	"TotalDataGroupNum":         true,
	"PhysicalTotalDataGroupNum": true,
	"GrayDepth":                 true,
	"RefNumPerVs":               true,
	"DclkUnitCycle":             true,
	"DclkPhase":                 true,
	"Gamma":                     true,
	"GlobalBrightness":          true,
	"Modle":                     true,
	"Model":                     true,
	"ModelID":                   true,
	"Version":                   true,
	"ModuleCascadeDiretion":     true,
	"RefreshRate":               true,
	"GclkNumPerScan":            true,
}

// InspectRcfgx parses either a modern ZIP-packed .rcfgx file or a legacy plain XML .rcfg file.
func InspectRcfgx(path string) (*RcfgxSummary, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	sum := &RcfgxSummary{
		FilePath:   path,
		Properties: make(map[string]string),
	}

	// Detect ZIP magic PK\x03\x04
	if len(raw) >= 4 && raw[0] == 'P' && raw[1] == 'K' && raw[2] == 0x03 && raw[3] == 0x04 {
		sum.IsZip = true
		zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			return nil, fmt.Errorf("rcfgx zip open: %w", err)
		}
		for _, f := range zr.File {
			sum.Entries = append(sum.Entries, RcfgxEntry{
				Name: f.Name,
				Size: f.UncompressedSize64,
			})
			low := strings.ToLower(f.Name)
			if strings.HasSuffix(low, ".xml") || strings.HasSuffix(low, ".rcfg") {
				sum.XMLFiles = append(sum.XMLFiles, f.Name)
				if rc, err := f.Open(); err == nil {
					if data, err := io.ReadAll(io.LimitReader(rc, 4*1024*1024)); err == nil {
						extractXMLProperties(data, sum.Properties)
					}
					_ = rc.Close()
				}
			} else if !f.FileInfo().IsDir() {
				sum.BinaryFiles = append(sum.BinaryFiles, f.Name)
			}
		}
		return sum, nil
	}

	// Plain XML (.rcfg or Config XML)
	if bytes.Contains(raw[:min(len(raw), 256)], []byte("<")) {
		sum.XMLFiles = append(sum.XMLFiles, filepath.Base(path))
		extractXMLProperties(raw, sum.Properties)
		return sum, nil
	}

	return nil, fmt.Errorf("file %q is neither a ZIP .rcfgx nor an XML .rcfg", path)
}

func extractXMLProperties(data []byte, props map[string]string) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var currentTag string
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			currentTag = t.Name.Local
			for _, attr := range t.Attr {
				if interestingXMLKeys[attr.Name.Local] && attr.Value != "" {
					if _, exists := props[attr.Name.Local]; !exists {
						props[attr.Name.Local] = attr.Value
					}
				}
			}
		case xml.CharData:
			if currentTag != "" && interestingXMLKeys[currentTag] {
				val := strings.TrimSpace(string(t))
				if val != "" {
					if _, exists := props[currentTag]; !exists {
						props[currentTag] = val
					}
				}
			}
		case xml.EndElement:
			currentTag = ""
		}
	}
}
