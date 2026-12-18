package mars

import (
	"context"
	"encoding/binary"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

// CalibrationMode maps RegScannerCorrectionOn (0x02000051) bit flags.
type CalibrationMode byte

const (
	CalibOff          CalibrationMode = 0x00
	CalibLuminance    CalibrationMode = 0x01
	CalibChromaticity CalibrationMode = 0x02
	CalibFull         CalibrationMode = 0x03 // Luminance + Chromaticity
	CalibSeamOnly     CalibrationMode = 0x04 // Bright/Dark Line edge correction only
)

func (m CalibrationMode) String() string {
	switch m {
	case CalibOff:
		return "Off"
	case CalibLuminance:
		return "Luminance"
	case CalibChromaticity:
		return "Chromaticity"
	case CalibFull:
		return "Full (Luma + Chroma)"
	case CalibSeamOnly:
		return "Seam / Edge Correction"
	default:
		return fmt.Sprintf("Mode(0x%02X)", byte(m))
	}
}

// ParseCalibrationMode parses CLI/API calibration mode strings.
func ParseCalibrationMode(s string) (CalibrationMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "off", "none", "0":
		return CalibOff, nil
	case "luma", "luminance", "brightness", "1":
		return CalibLuminance, nil
	case "chroma", "chromaticity", "color", "2":
		return CalibChromaticity, nil
	case "full", "both", "3":
		return CalibFull, nil
	case "seam", "edge", "brightdark", "4":
		return CalibSeamOnly, nil
	default:
		return CalibOff, fmt.Errorf("unknown calibration mode %q (valid: off, luma, chroma, full, seam)", s)
	}
}

// PixelCoef stores per-pixel calibration gains (either 3-channel luminance RR/GG/BB
// or full 3x3 chromaticity matrix RR..BB in normalized [0.0..2.0] floating-point units).
type PixelCoef struct {
	RR, RG, RB float64
	GR, GG, GB float64
	BR, BG, BB float64
}

// UnityPixelCoef returns an identity (1.0 diagonal) calibration pixel.
func UnityPixelCoef() PixelCoef {
	return PixelCoef{RR: 1.0, GG: 1.0, BB: 1.0}
}

// CalibrationMap holds a 2D per-pixel calibration grid for one cabinet/receiving card.
type CalibrationMap struct {
	Width  int             `json:"width"`
	Height int             `json:"height"`
	Mode   CalibrationMode `json:"mode"`
	Pixels []PixelCoef     `json:"-"`
}

// NewUniformCalibrationMap allocates a Width x Height map initialized to unity (1.0) gains.
func NewUniformCalibrationMap(w, h int, mode CalibrationMode) *CalibrationMap {
	if w <= 0 {
		w = 256
	}
	if h <= 0 {
		h = 256
	}
	px := make([]PixelCoef, w*h)
	u := UnityPixelCoef()
	for i := range px {
		px[i] = u
	}
	return &CalibrationMap{Width: w, Height: h, Mode: mode, Pixels: px}
}

// ScalePixel multiplies a pixel's RGB rows by (rMul, gMul, bMul), clamping safely to [0.0..2.0].
func (cm *CalibrationMap) ScalePixel(x, y int, rMul, gMul, bMul float64) {
	if x < 0 || x >= cm.Width || y < 0 || y >= cm.Height {
		return
	}
	p := &cm.Pixels[y*cm.Width+x]
	p.RR = clampCoef(p.RR * rMul)
	p.RG = clampCoef(p.RG * rMul)
	p.RB = clampCoef(p.RB * rMul)
	p.GR = clampCoef(p.GR * gMul)
	p.GG = clampCoef(p.GG * gMul)
	p.GB = clampCoef(p.GB * gMul)
	p.BR = clampCoef(p.BR * bMul)
	p.BG = clampCoef(p.BG * bMul)
	p.BB = clampCoef(p.BB * bMul)
}

func clampCoef(v float64) float64 {
	return min(max(v, 0.0), 1.9995)
}

// EncodeWireBytes packs the CalibrationMap into compact Mars 3G Q11 fixed-point hardware format
// (2048 = 1.0 -> range [0.0 .. 1.9995] in 12 bits):
//   - Luminance / Seam mode: 6 bytes per pixel (RR, GG, BB as 3 x uint16 LE)
//   - Chromaticity / Full mode: 18 bytes per pixel (9 x uint16 LE 3x3 matrix)
func (cm *CalibrationMap) EncodeWireBytes() []byte {
	q11 := func(v float64) uint16 {
		n := math.Round(clampCoef(v) * 2048.0)
		if n < 0 {
			return 0
		}
		if n > 4095 {
			return 4095
		}
		return uint16(n)
	}

	if cm.Mode == CalibChromaticity || cm.Mode == CalibFull {
		out := make([]byte, len(cm.Pixels)*18)
		for i, p := range cm.Pixels {
			off := i * 18
			vals := [9]float64{p.RR, p.RG, p.RB, p.GR, p.GG, p.GB, p.BR, p.BG, p.BB}
			for j, v := range vals {
				binary.LittleEndian.PutUint16(out[off+j*2:], q11(v))
			}
		}
		return out
	}

	out := make([]byte, len(cm.Pixels)*6)
	for i, p := range cm.Pixels {
		off := i * 6
		binary.LittleEndian.PutUint16(out[off+0:], q11(p.RR))
		binary.LittleEndian.PutUint16(out[off+2:], q11(p.GG))
		binary.LittleEndian.PutUint16(out[off+4:], q11(p.BB))
	}
	return out
}

// DecodeCalibrationWireBytes decodes Q11 hardware bytes back into a CalibrationMap.
func DecodeCalibrationWireBytes(w, h int, mode CalibrationMode, raw []byte) (*CalibrationMap, error) {
	cm := NewUniformCalibrationMap(w, h, mode)
	stride := 6
	if mode == CalibChromaticity || mode == CalibFull {
		stride = 18
	}
	if len(raw) < w*h*stride {
		return nil, fmt.Errorf("short calibration buffer: got %d bytes, need %d", len(raw), w*h*stride)
	}
	for i := 0; i < w*h; i++ {
		off := i * stride
		if stride == 18 {
			cm.Pixels[i] = PixelCoef{
				RR: float64(binary.LittleEndian.Uint16(raw[off+0:])) / 2048.0,
				RG: float64(binary.LittleEndian.Uint16(raw[off+2:])) / 2048.0,
				RB: float64(binary.LittleEndian.Uint16(raw[off+4:])) / 2048.0,
				GR: float64(binary.LittleEndian.Uint16(raw[off+6:])) / 2048.0,
				GG: float64(binary.LittleEndian.Uint16(raw[off+8:])) / 2048.0,
				GB: float64(binary.LittleEndian.Uint16(raw[off+10:])) / 2048.0,
				BR: float64(binary.LittleEndian.Uint16(raw[off+12:])) / 2048.0,
				BG: float64(binary.LittleEndian.Uint16(raw[off+14:])) / 2048.0,
				BB: float64(binary.LittleEndian.Uint16(raw[off+16:])) / 2048.0,
			}
		} else {
			cm.Pixels[i] = PixelCoef{
				RR: float64(binary.LittleEndian.Uint16(raw[off+0:])) / 2048.0,
				GG: float64(binary.LittleEndian.Uint16(raw[off+2:])) / 2048.0,
				BB: float64(binary.LittleEndian.Uint16(raw[off+4:])) / 2048.0,
			}
		}
	}
	return cm, nil
}

// SaveCalibrationCSV exports a CalibrationMap as portable CSV (`x,y,rr,rg,rb,gr,gg,gb,br,bg,bb`).
func (cm *CalibrationMap) SaveCalibrationCSV(path string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	_ = w.Write([]string{"x", "y", "rr", "rg", "rb", "gr", "gg", "gb", "br", "bg", "bb"})
	for y := 0; y < cm.Height; y++ {
		for x := 0; x < cm.Width; x++ {
			p := cm.Pixels[y*cm.Width+x]
			_ = w.Write([]string{
				strconv.Itoa(x), strconv.Itoa(y),
				fmt.Sprintf("%.5f", p.RR), fmt.Sprintf("%.5f", p.RG), fmt.Sprintf("%.5f", p.RB),
				fmt.Sprintf("%.5f", p.GR), fmt.Sprintf("%.5f", p.GG), fmt.Sprintf("%.5f", p.GB),
				fmt.Sprintf("%.5f", p.BR), fmt.Sprintf("%.5f", p.BG), fmt.Sprintf("%.5f", p.BB),
			})
		}
	}
	w.Flush()
	return w.Error()
}

// LoadCalibrationCSV imports a CSV calibration table (supports 5-col `x,y,r,g,b` luminance or 11-col `x,y,rr..bb` chroma).
func LoadCalibrationCSV(path string) (*CalibrationMap, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	type rec struct {
		x, y int
		p    PixelCoef
	}
	var rows []rec
	maxX, maxY := 0, 0
	isChroma := false

	for {
		line, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse calibration csv: %w", err)
		}
		if len(line) < 5 {
			continue
		}
		x, err1 := strconv.Atoi(strings.TrimSpace(line[0]))
		y, err2 := strconv.Atoi(strings.TrimSpace(line[1]))
		if err1 != nil || err2 != nil {
			continue // skip header row
		}
		pf := func(idx int) float64 {
			if idx >= len(line) {
				return 0
			}
			v, _ := strconv.ParseFloat(strings.TrimSpace(line[idx]), 64)
			return v
		}
		var p PixelCoef
		if len(line) >= 11 {
			p = PixelCoef{
				RR: pf(2), RG: pf(3), RB: pf(4),
				GR: pf(5), GG: pf(6), GB: pf(7),
				BR: pf(8), BG: pf(9), BB: pf(10),
			}
			if p.RG != 0 || p.RB != 0 || p.GR != 0 || p.GB != 0 || p.BR != 0 || p.BG != 0 {
				isChroma = true
			}
		} else {
			p = PixelCoef{RR: pf(2), GG: pf(3), BB: pf(4)}
		}
		if x > maxX {
			maxX = x
		}
		if y > maxY {
			maxY = y
		}
		rows = append(rows, rec{x: x, y: y, p: p})
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("no pixel rows found in %s", path)
	}
	mode := CalibLuminance
	if isChroma {
		mode = CalibChromaticity
	}
	cm := NewUniformCalibrationMap(maxX+1, maxY+1, mode)
	for _, item := range rows {
		if item.x >= 0 && item.x < cm.Width && item.y >= 0 && item.y < cm.Height {
			cm.Pixels[item.y*cm.Width+item.x] = item.p
		}
	}
	return cm, nil
}

// SeamLine represents an arbitrary bright/dark seam line inside a cabinet.
type SeamLine struct {
	Axis  string  `json:"axis"` // "h" (horizontal row) or "v" (vertical col)
	Index int     `json:"index"`
	Width int     `json:"width"` // 1..4 px
	GainR float64 `json:"gain_r"`
	GainG float64 `json:"gain_g"`
	GainB float64 `json:"gain_b"`
}

// SeamConfig configures Bright & Dark Line (Edge / Seam) correction for cabinet borders and module boundaries.
type SeamConfig struct {
	CabinetWidth  int        `json:"cabinet_width"`
	CabinetHeight int        `json:"cabinet_height"`
	ModuleWidth   int        `json:"module_width"`
	ModuleHeight  int        `json:"module_height"`
	EdgeWidthPx   int        `json:"edge_width_px"`  // 1..4 pixels (default 1)
	TopGain       float64    `json:"top_gain"`       // e.g. 0.50..1.50 (1.0 = neutral)
	BottomGain    float64    `json:"bottom_gain"`    // e.g. 0.50..1.50
	LeftGain      float64    `json:"left_gain"`      // e.g. 0.50..1.50
	RightGain     float64    `json:"right_gain"`     // e.g. 0.50..1.50
	ModHorizGain  float64    `json:"mod_horiz_gain"` // internal horizontal module seam gain
	ModVertGain   float64    `json:"mod_vert_gain"`  // internal vertical module seam gain
	FeatherEdges  bool       `json:"feather_edges"`  // linear falloff across EdgeWidthPx > 1
	CustomLines   []SeamLine `json:"custom_lines,omitempty"`
}

// DefaultSeamConfig returns neutral 1.0 seam gains for a 256x256 cabinet (64x64 modules).
func DefaultSeamConfig() SeamConfig {
	return SeamConfig{
		CabinetWidth:  256,
		CabinetHeight: 256,
		ModuleWidth:   64,
		ModuleHeight:  64,
		EdgeWidthPx:   1,
		TopGain:       1.0,
		BottomGain:    1.0,
		LeftGain:      1.0,
		RightGain:     1.0,
		ModHorizGain:  1.0,
		ModVertGain:   1.0,
		FeatherEdges:  true,
	}
}

// ApplySeamCorrection composites cabinet border and internal module-boundary seam luminance adjustments
// multiplicatively onto a CalibrationMap.
func ApplySeamCorrection(cm *CalibrationMap, sc SeamConfig) {
	if cm == nil {
		return
	}
	ew := sc.EdgeWidthPx
	if ew <= 0 {
		ew = 1
	}
	if ew > 8 {
		ew = 8
	}
	edgeGain := func(base float64, dist int) float64 {
		if base <= 0 {
			return 1.0
		}
		if !sc.FeatherEdges || ew == 1 {
			return base
		}
		t := 1.0 - float64(dist)/float64(ew)
		return 1.0 + (base-1.0)*t
	}

	// Cabinet outer borders
	for d := 0; d < ew; d++ {
		if sc.TopGain > 0 && sc.TopGain != 1.0 {
			g := edgeGain(sc.TopGain, d)
			for x := 0; x < cm.Width; x++ {
				cm.ScalePixel(x, d, g, g, g)
			}
		}
		if sc.BottomGain > 0 && sc.BottomGain != 1.0 {
			g := edgeGain(sc.BottomGain, d)
			y := cm.Height - 1 - d
			for x := 0; x < cm.Width; x++ {
				cm.ScalePixel(x, y, g, g, g)
			}
		}
		if sc.LeftGain > 0 && sc.LeftGain != 1.0 {
			g := edgeGain(sc.LeftGain, d)
			for y := 0; y < cm.Height; y++ {
				cm.ScalePixel(d, y, g, g, g)
			}
		}
		if sc.RightGain > 0 && sc.RightGain != 1.0 {
			g := edgeGain(sc.RightGain, d)
			x := cm.Width - 1 - d
			for y := 0; y < cm.Height; y++ {
				cm.ScalePixel(x, y, g, g, g)
			}
		}
	}

	// Internal module-to-module seams
	if sc.ModuleHeight > 0 && sc.ModHorizGain > 0 && sc.ModHorizGain != 1.0 {
		for seamY := sc.ModuleHeight; seamY < cm.Height; seamY += sc.ModuleHeight {
			for d := 0; d < ew; d++ {
				g := edgeGain(sc.ModHorizGain, d)
				for x := 0; x < cm.Width; x++ {
					cm.ScalePixel(x, seamY-1-d, g, g, g)
					cm.ScalePixel(x, seamY+d, g, g, g)
				}
			}
		}
	}
	if sc.ModuleWidth > 0 && sc.ModVertGain > 0 && sc.ModVertGain != 1.0 {
		for seamX := sc.ModuleWidth; seamX < cm.Width; seamX += sc.ModuleWidth {
			for d := 0; d < ew; d++ {
				g := edgeGain(sc.ModVertGain, d)
				for y := 0; y < cm.Height; y++ {
					cm.ScalePixel(seamX-1-d, y, g, g, g)
					cm.ScalePixel(seamX+d, y, g, g, g)
				}
			}
		}
	}

	// User-specified seam lines
	for _, ln := range sc.CustomLines {
		w := ln.Width
		if w <= 0 {
			w = 1
		}
		gr, gg, gb := ln.GainR, ln.GainG, ln.GainB
		if gr <= 0 {
			gr = 1.0
		}
		if gg <= 0 {
			gg = 1.0
		}
		if gb <= 0 {
			gb = 1.0
		}
		if strings.EqualFold(ln.Axis, "v") {
			for d := 0; d < w; d++ {
				for y := 0; y < cm.Height; y++ {
					cm.ScalePixel(ln.Index+d, y, gr, gg, gb)
				}
			}
		} else {
			for d := 0; d < w; d++ {
				for x := 0; x < cm.Width; x++ {
					cm.ScalePixel(x, ln.Index+d, gr, gg, gb)
				}
			}
		}
	}
}

// SetCalibrationMode sets pixel/seam calibration active flags (0x02000051 + 0x01000084).
func (c *Client) SetCalibrationMode(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, mode CalibrationMode) error {
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCorrectionOn, []byte{byte(mode)}); err != nil {
		return err
	}
	return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCorrectionMode, []byte{byte(mode)})
}

// ReadCalibrationState reads current CorrectionOn mode (0x02000051) and CoefSource (0x02000052).
func (c *Client) ReadCalibrationState(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16) (CalibrationMode, byte, error) {
	raw, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCorrectionOn, 2)
	if err != nil {
		return CalibOff, 0, err
	}
	if len(raw) < 2 {
		return CalibOff, 0, fmt.Errorf("short calibration state: %d bytes", len(raw))
	}
	return CalibrationMode(raw[0]), raw[1], nil
}

// UploadCalibrationMap uploads a CalibrationMap to RegScannerCorrectionData (0x07000000),
// activates the map's CalibrationMode, and optionally solidifies coefficients to SPI or Module IIC Flash.
// saveTarget: "" (RAM only), "spi" (0x01000004), "iic" (0x01000005), or "both".
func (c *Client) UploadCalibrationMap(
	ctx context.Context,
	senderAddr, portAddr byte,
	scanAddr uint16,
	cm *CalibrationMap,
	saveTarget string,
	onProgress func(done, total int64),
) (int, error) {
	if cm == nil {
		return 0, fmt.Errorf("nil calibration map")
	}
	wire := cm.EncodeWireBytes()
	var rect [8]byte
	binary.LittleEndian.PutUint16(rect[4:6], uint16(cm.Width))
	binary.LittleEndian.PutUint16(rect[6:8], uint16(cm.Height))
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCabCorrectRect, rect[:]); err != nil {
		return 0, fmt.Errorf("write calibration rect: %w", err)
	}

	// Stream chunked calibration coefficient bytes to 0x07000000
	chunkSize := int(c.maxPayload)
	if chunkSize <= 0 {
		chunkSize = DefaultMaxPayload
	}
	total := int64(len(wire))
	for off := 0; off < len(wire); off += chunkSize {
		if ctx.Err() != nil {
			return off, ctx.Err()
		}
		end := off + chunkSize
		if end > len(wire) {
			end = len(wire)
		}
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCorrectionData+uint32(off), wire[off:end]); err != nil {
			return off, fmt.Errorf("upload calibration coef @ +0x%X: %w", off, err)
		}
		if onProgress != nil {
			onProgress(int64(end), total)
		}
	}

	// Enable calibration mode
	if cm.Mode != CalibOff {
		if err := c.SetCalibrationMode(ctx, senderAddr, portAddr, scanAddr, cm.Mode); err != nil {
			return len(wire), err
		}
	}

	// Persist to SPI and/or Module IIC Flash
	switch strings.ToLower(strings.TrimSpace(saveTarget)) {
	case "spi":
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCoefSaveSPI, []byte{0x05}); err != nil {
			return len(wire), err
		}
		_ = c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCoefSolidify, []byte{0x05})
	case "iic":
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCoefSaveIIC, []byte{0x05}); err != nil {
			return len(wire), err
		}
	case "both":
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCoefSaveSPI, []byte{0x05}); err != nil {
			return len(wire), err
		}
		if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCoefSaveIIC, []byte{0x05}); err != nil {
			return len(wire), err
		}
		_ = c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCoefSolidify, []byte{0x05})
	}
	return len(wire), nil
}

// ReloadCalibrationFlash reloads saved pixel coefficients from receiving card SPI Flash or module IIC Flash.
func (c *Client) ReloadCalibrationFlash(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, fromIIC bool) error {
	addr := RegScannerCoefReloadSPI
	if fromIIC {
		addr = RegScannerCoefReloadIIC
	}
	return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, addr, []byte{0x05})
}

// EraseCalibrationFlash erases stored calibration coefficients ("spi", "iic", or "seam").
func (c *Client) EraseCalibrationFlash(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, target string) error {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "iic":
		return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCoefEraseIIC, []byte{0x05})
	case "seam", "brightdark":
		return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerSeamEraseSPI, []byte{0x05})
	default:
		return c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerCoefEraseSPI, []byte{0x05})
	}
}
