package mars

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
)

// CIEPrimary defines one CIE 1931 chromaticity coordinate (x, y) and optional luminance Y.
type CIEPrimary struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	LumY float64 `json:"lum_y,omitempty"`
}

// GamutPrimaries defines an RGB color space via its CIE 1931 Red/Green/Blue primaries and White point.
type GamutPrimaries struct {
	Name  string     `json:"name"`
	Red   CIEPrimary `json:"red"`
	Green CIEPrimary `json:"green"`
	Blue  CIEPrimary `json:"blue"`
	White CIEPrimary `json:"white"`
}

// StandardGamuts provides industry-standard broadcast/cinema & NovaStar LED reference gamuts.
var StandardGamuts = map[string]GamutPrimaries{
	"srgb": {
		Name:  "sRGB / Rec.709 (D65)",
		Red:   CIEPrimary{X: 0.6400, Y: 0.3300},
		Green: CIEPrimary{X: 0.3000, Y: 0.6000},
		Blue:  CIEPrimary{X: 0.1500, Y: 0.0600},
		White: CIEPrimary{X: 0.3127, Y: 0.3290},
	},
	"p3": {
		Name:  "DCI-P3 (D65)",
		Red:   CIEPrimary{X: 0.6800, Y: 0.3200},
		Green: CIEPrimary{X: 0.2650, Y: 0.6900},
		Blue:  CIEPrimary{X: 0.1500, Y: 0.0600},
		White: CIEPrimary{X: 0.3127, Y: 0.3290},
	},
	"rec2020": {
		Name:  "Rec.2020 (D65)",
		Red:   CIEPrimary{X: 0.7080, Y: 0.2920},
		Green: CIEPrimary{X: 0.1700, Y: 0.7970},
		Blue:  CIEPrimary{X: 0.1310, Y: 0.0460},
		White: CIEPrimary{X: 0.3127, Y: 0.3290},
	},
	"adobe": {
		Name:  "Adobe RGB (D65)",
		Red:   CIEPrimary{X: 0.6400, Y: 0.3300},
		Green: CIEPrimary{X: 0.2100, Y: 0.7100},
		Blue:  CIEPrimary{X: 0.1500, Y: 0.0600},
		White: CIEPrimary{X: 0.3127, Y: 0.3290},
	},
	"native": {
		Name:  "NovaStar Native LED (ColorData.txt)",
		Red:   CIEPrimary{X: 0.6900, Y: 0.3000, LumY: 809.05},
		Green: CIEPrimary{X: 0.1700, Y: 0.7300, LumY: 1796.57},
		Blue:  CIEPrimary{X: 0.1300, Y: 0.0800, LumY: 291.38},
		White: CIEPrimary{X: 0.3127, Y: 0.3290},
	},
}

// ParseNovaColorDataXML parses NovaStar's `Bin/CommonData/ColorData.txt` XML file.
func ParseNovaColorDataXML(path string) (*GamutPrimaries, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cd struct {
		RedCx, RedCy, RedY       float64
		GreenCx, GreenCy, GreenY float64
		BlueCx, BlueCy, BlueY    float64
	}
	if err := xml.Unmarshal(raw, &cd); err != nil {
		return nil, fmt.Errorf("parse ColorData XML: %w", err)
	}
	if cd.RedCx <= 0 || cd.GreenCy <= 0 || cd.BlueCy <= 0 {
		return nil, fmt.Errorf("invalid CIE coordinates in %s", path)
	}
	return &GamutPrimaries{
		Name:  "NovaStar ColorData XML",
		Red:   CIEPrimary{X: cd.RedCx, Y: cd.RedCy, LumY: cd.RedY},
		Green: CIEPrimary{X: cd.GreenCx, Y: cd.GreenCy, LumY: cd.GreenY},
		Blue:  CIEPrimary{X: cd.BlueCx, Y: cd.BlueCy, LumY: cd.BlueY},
		White: CIEPrimary{X: 0.3127, Y: 0.3290},
	}, nil
}

// ColorMatrix3x3 is a row-major 3x3 linear RGB->RGB color management transform matrix.
type ColorMatrix3x3 [3][3]float64

// IdentityColorMatrix returns the 3x3 identity matrix.
func IdentityColorMatrix() ColorMatrix3x3 {
	return ColorMatrix3x3{
		{1, 0, 0},
		{0, 1, 0},
		{0, 0, 1},
	}
}

// Mul multiplies a * b.
func (a ColorMatrix3x3) Mul(b ColorMatrix3x3) ColorMatrix3x3 {
	var out ColorMatrix3x3
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			out[r][c] = a[r][0]*b[0][c] + a[r][1]*b[1][c] + a[r][2]*b[2][c]
		}
	}
	return out
}

// Apply transforms an RGB triple.
func (a ColorMatrix3x3) Apply(r, g, b float64) (float64, float64, float64) {
	return a[0][0]*r + a[0][1]*g + a[0][2]*b,
		a[1][0]*r + a[1][1]*g + a[1][2]*b,
		a[2][0]*r + a[2][1]*g + a[2][2]*b
}

// Invert returns the inverse of a 3x3 matrix.
func (a ColorMatrix3x3) Invert() (ColorMatrix3x3, error) {
	c00 := a[1][1]*a[2][2] - a[1][2]*a[2][1]
	c01 := -(a[1][0]*a[2][2] - a[1][2]*a[2][0])
	c02 := a[1][0]*a[2][1] - a[1][1]*a[2][0]

	c10 := -(a[0][1]*a[2][2] - a[0][2]*a[2][1])
	c11 := a[0][0]*a[2][2] - a[0][2]*a[2][0]
	c12 := -(a[0][0]*a[2][1] - a[0][1]*a[2][0])

	c20 := a[0][1]*a[1][2] - a[0][2]*a[1][1]
	c21 := -(a[0][0]*a[1][2] - a[0][2]*a[1][0])
	c22 := a[0][0]*a[1][1] - a[0][1]*a[1][0]

	det := a[0][0]*c00 + a[0][1]*c01 + a[0][2]*c02
	if math.Abs(det) < 1e-12 {
		return IdentityColorMatrix(), fmt.Errorf("singular 3x3 color matrix")
	}
	invDet := 1.0 / det
	return ColorMatrix3x3{
		{c00 * invDet, c10 * invDet, c20 * invDet},
		{c01 * invDet, c11 * invDet, c21 * invDet},
		{c02 * invDet, c12 * invDet, c22 * invDet},
	}, nil
}

func xyToXYZ(p CIEPrimary) [3]float64 {
	if p.Y <= 1e-9 {
		return [3]float64{0, 0, 0}
	}
	return [3]float64{p.X / p.Y, 1.0, (1.0 - p.X - p.Y) / p.Y}
}

// rgbToXYZMatrix builds the standard 3x3 RGB -> CIE XYZ matrix from gamut primaries & white point.
func rgbToXYZMatrix(g GamutPrimaries) (ColorMatrix3x3, error) {
	r := xyToXYZ(g.Red)
	gr := xyToXYZ(g.Green)
	b := xyToXYZ(g.Blue)
	w := xyToXYZ(g.White)
	if g.White.X == 0 || g.White.Y == 0 {
		w = xyToXYZ(CIEPrimary{X: 0.3127, Y: 0.3290})
	}

	m := ColorMatrix3x3{
		{r[0], gr[0], b[0]},
		{r[1], gr[1], b[1]},
		{r[2], gr[2], b[2]},
	}
	inv, err := m.Invert()
	if err != nil {
		return IdentityColorMatrix(), err
	}
	sr, sg, sb := inv.Apply(w[0], w[1], w[2])
	return ColorMatrix3x3{
		{m[0][0] * sr, m[0][1] * sg, m[0][2] * sb},
		{m[1][0] * sr, m[1][1] * sg, m[1][2] * sb},
		{m[2][0] * sr, m[2][1] * sg, m[2][2] * sb},
	}, nil
}

// bradfordAdapt computes the CIE Bradford chromatic adaptation matrix from srcWhite to dstWhite.
func bradfordAdapt(srcW, dstW CIEPrimary) ColorMatrix3x3 {
	if math.Abs(srcW.X-dstW.X) < 1e-4 && math.Abs(srcW.Y-dstW.Y) < 1e-4 {
		return IdentityColorMatrix()
	}
	bradford := ColorMatrix3x3{
		{0.8951, 0.2664, -0.1614},
		{-0.7502, 1.7135, 0.0367},
		{0.0389, -0.0685, 1.0296},
	}
	invBrad, _ := bradford.Invert()
	sw := xyToXYZ(srcW)
	dw := xyToXYZ(dstW)
	sr, sg, sb := bradford.Apply(sw[0], sw[1], sw[2])
	dr, dg, db := bradford.Apply(dw[0], dw[1], dw[2])
	scale := ColorMatrix3x3{
		{dr / sr, 0, 0},
		{0, dg / sg, 0},
		{0, 0, db / sb},
	}
	return invBrad.Mul(scale).Mul(bradford)
}

// ComputeGamutMatrix calculates the exact 3x3 linear LED color gamut conversion matrix
// mapping source color space (e.g. sRGB/DCI-P3/ICC) to the LED wall's native CIE primaries.
func ComputeGamutMatrix(source, targetLED GamutPrimaries) (ColorMatrix3x3, error) {
	mSrc, err := rgbToXYZMatrix(source)
	if err != nil {
		return IdentityColorMatrix(), err
	}
	mDst, err := rgbToXYZMatrix(targetLED)
	if err != nil {
		return IdentityColorMatrix(), err
	}
	invDst, err := mDst.Invert()
	if err != nil {
		return IdentityColorMatrix(), err
	}
	adapt := bradfordAdapt(source.White, targetLED.White)
	return invDst.Mul(adapt).Mul(mSrc), nil
}

// ApplySaturationAndTemp applies perceptual Rec.709 saturation and Kelvin white-point balance to a 3x3 matrix.
func ApplySaturationAndTemp(m ColorMatrix3x3, saturation, kelvin float64) ColorMatrix3x3 {
	if saturation <= 0 {
		saturation = 1.0
	}
	const lr, lg, lb = 0.2126, 0.7152, 0.0722
	s := saturation
	satMat := ColorMatrix3x3{
		{lr*(1-s) + s, lg * (1 - s), lb * (1 - s)},
		{lr * (1 - s), lg*(1-s) + s, lb * (1 - s)},
		{lr * (1 - s), lg * (1 - s), lb*(1-s) + s},
	}
	out := satMat.Mul(m)

	if kelvin >= 2500 && kelvin <= 12000 && math.Abs(kelvin-6500) > 50 {
		rW, gW, bW := kelvinToRGBGain(kelvin)
		wp := ColorMatrix3x3{
			{rW, 0, 0},
			{0, gW, 0},
			{0, 0, bW},
		}
		out = wp.Mul(out)
	}
	return out
}

// kelvinToRGBGain computes normalized RGB white-point multipliers relative to 6500K.
func kelvinToRGBGain(k float64) (float64, float64, float64) {
	t := k / 100.0
	var r, g, b float64
	if t <= 66 {
		r = 255
		g = 99.4708025861*math.Log(t) - 161.1195681661
		if t <= 19 {
			b = 0
		} else {
			b = 138.5177312231*math.Log(t-10) - 305.0447927307
		}
	} else {
		r = 329.698727446 * math.Pow(t-60, -0.1332047592)
		g = 288.1221695283 * math.Pow(t-60, -0.0755148492)
		b = 255
	}
	clamp := func(v float64) float64 {
		if v < 10 {
			return 10
		}
		if v > 255 {
			return 255
		}
		return v
	}
	r, g, b = clamp(r), clamp(g), clamp(b)
	mx := math.Max(r, math.Max(g, b))
	return r / mx, g / mx, b / mx
}

// ICCProfile represents a parsed ICC v2/v4 binary color profile (.icc / .icm).
type ICCProfile struct {
	FilePath    string         `json:"file_path,omitempty"`
	Version     string         `json:"version"`
	DeviceClass string         `json:"device_class"`
	ColorSpace  string         `json:"color_space"`
	PCS         string         `json:"pcs"`
	Description string         `json:"description"`
	Primaries   GamutPrimaries `json:"primaries"`
	HasXYZTags  bool           `json:"has_xyz_tags"`
}

// LoadICCProfile reads and parses an ICC v2/v4 binary profile from disk.
func LoadICCProfile(path string) (*ICCProfile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	prof, err := ParseICCProfile(raw)
	if err != nil {
		return nil, err
	}
	prof.FilePath = path
	return prof, nil
}

// ParseICCProfile parses a standard ICC v2/v4 binary profile (128-byte header + tag directory) in pure Go.
func ParseICCProfile(raw []byte) (*ICCProfile, error) {
	if len(raw) < 132 {
		return nil, fmt.Errorf("ICC profile too short (%d bytes)", len(raw))
	}
	if string(raw[36:40]) != "acsp" {
		return nil, fmt.Errorf("invalid ICC signature %q (expected 'acsp')", string(raw[36:40]))
	}
	prof := &ICCProfile{
		Version:     fmt.Sprintf("%d.%d.%d", raw[8], raw[9]>>4, raw[9]&0x0F),
		DeviceClass: strings.TrimSpace(string(raw[12:16])),
		ColorSpace:  strings.TrimSpace(string(raw[16:20])),
		PCS:         strings.TrimSpace(string(raw[20:24])),
		Primaries:   StandardGamuts["srgb"],
	}

	tagCount := int(binary.BigEndian.Uint32(raw[128:132]))
	readS15Fixed16 := func(b []byte) float64 {
		v := int32(binary.BigEndian.Uint32(b))
		return float64(v) / 65536.0
	}
	readXYZTag := func(off, sz uint32) (CIEPrimary, bool) {
		if int(off+20) > len(raw) || sz < 20 || string(raw[off:off+4]) != "XYZ " {
			return CIEPrimary{}, false
		}
		X := readS15Fixed16(raw[off+8 : off+12])
		Y := readS15Fixed16(raw[off+12 : off+16])
		Z := readS15Fixed16(raw[off+16 : off+20])
		sum := X + Y + Z
		if sum <= 1e-6 {
			return CIEPrimary{}, false
		}
		return CIEPrimary{X: X / sum, Y: Y / sum, LumY: Y}, true
	}

	var gotR, gotG, gotB bool
	for i := 0; i < tagCount; i++ {
		base := 132 + i*12
		if base+12 > len(raw) {
			break
		}
		sig := string(raw[base : base+4])
		off := binary.BigEndian.Uint32(raw[base+4 : base+8])
		sz := binary.BigEndian.Uint32(raw[base+8 : base+12])

		switch sig {
		case "rXYZ":
			if p, ok := readXYZTag(off, sz); ok {
				prof.Primaries.Red = p
				gotR = true
			}
		case "gXYZ":
			if p, ok := readXYZTag(off, sz); ok {
				prof.Primaries.Green = p
				gotG = true
			}
		case "bXYZ":
			if p, ok := readXYZTag(off, sz); ok {
				prof.Primaries.Blue = p
				gotB = true
			}
		case "wtpt":
			if p, ok := readXYZTag(off, sz); ok {
				prof.Primaries.White = p
			}
		case "desc":
			if int(off+12) < len(raw) && sz >= 12 {
				tagType := string(raw[off : off+4])
				if tagType == "desc" {
					strLen := int(binary.BigEndian.Uint32(raw[off+8 : off+12]))
					if strLen > 0 && int(off+12)+strLen <= len(raw) {
						prof.Description = strings.TrimRight(string(raw[off+12:int(off+12)+strLen]), "\x00 ")
					}
				}
			}
		}
	}
	prof.HasXYZTags = gotR && gotG && gotB
	if prof.Description != "" {
		prof.Primaries.Name = prof.Description
	}
	return prof, nil
}

// BuildMinimalICCProfile constructs a valid ICC v2.4 binary profile from GamutPrimaries (useful for export & testing).
func BuildMinimalICCProfile(g GamutPrimaries) []byte {
	m, _ := rgbToXYZMatrix(g)
	// Extract XYZ columns for rXYZ, gXYZ, bXYZ and white point wtpt
	rXYZ := [3]float64{m[0][0], m[1][0], m[2][0]}
	gXYZ := [3]float64{m[0][1], m[1][1], m[2][1]}
	bXYZ := [3]float64{m[0][2], m[1][2], m[2][2]}
	wXYZ := xyToXYZ(g.White)

	makeXYZ := func(v [3]float64) []byte {
		b := make([]byte, 20)
		copy(b[0:4], "XYZ ")
		binary.BigEndian.PutUint32(b[8:12], uint32(int32(math.Round(v[0]*65536.0))))
		binary.BigEndian.PutUint32(b[12:16], uint32(int32(math.Round(v[1]*65536.0))))
		binary.BigEndian.PutUint32(b[16:20], uint32(int32(math.Round(v[2]*65536.0))))
		return b
	}
	descStr := g.Name + "\x00"
	descTag := make([]byte, 12+len(descStr))
	copy(descTag[0:4], "desc")
	binary.BigEndian.PutUint32(descTag[8:12], uint32(len(descStr)))
	copy(descTag[12:], descStr)

	tags := []struct {
		sig  string
		data []byte
	}{
		{"desc", descTag},
		{"rXYZ", makeXYZ(rXYZ)},
		{"gXYZ", makeXYZ(gXYZ)},
		{"bXYZ", makeXYZ(bXYZ)},
		{"wtpt", makeXYZ(wXYZ)},
	}

	headerAndTable := 128 + 4 + len(tags)*12
	totalSize := headerAndTable
	for _, t := range tags {
		totalSize += (len(t.data) + 3) &^ 3
	}

	buf := make([]byte, totalSize)
	binary.BigEndian.PutUint32(buf[0:4], uint32(totalSize))
	buf[8] = 2
	buf[9] = 0x40
	copy(buf[12:16], "mntr")
	copy(buf[16:20], "RGB ")
	copy(buf[20:24], "XYZ ")
	copy(buf[36:40], "acsp")
	binary.BigEndian.PutUint32(buf[128:132], uint32(len(tags)))

	cur := headerAndTable
	for i, t := range tags {
		base := 132 + i*12
		copy(buf[base:base+4], t.sig)
		binary.BigEndian.PutUint32(buf[base+4:base+8], uint32(cur))
		binary.BigEndian.PutUint32(buf[base+8:base+12], uint32(len(t.data)))
		copy(buf[cur:], t.data)
		cur += (len(t.data) + 3) &^ 3
	}
	return buf
}

// CubeLUT represents a parsed Adobe/DaVinci Resolve `.cube` 1D or 3D LUT.
type CubeLUT struct {
	Title     string       `json:"title"`
	Size1D    int          `json:"size_1d"`
	Size3D    int          `json:"size_3d"`
	DomainMin [3]float64   `json:"domain_min"`
	DomainMax [3]float64   `json:"domain_max"`
	Table     [][3]float64 `json:"-"`
}

// LoadCubeLUT parses a `.cube` LUT file from disk.
func LoadCubeLUT(path string) (*CubeLUT, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ParseCubeLUT(f)
}

// ParseCubeLUT parses an Adobe `.cube` 1D or 3D LUT stream.
func ParseCubeLUT(r io.Reader) (*CubeLUT, error) {
	lut := &CubeLUT{
		DomainMin: [3]float64{0, 0, 0},
		DomainMax: [3]float64{1, 1, 1},
	}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch strings.ToUpper(fields[0]) {
		case "TITLE":
			lut.Title = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, fields[0])), `"`)
		case "LUT_1D_SIZE":
			if len(fields) >= 2 {
				lut.Size1D, _ = strconv.Atoi(fields[1])
			}
		case "LUT_3D_SIZE":
			if len(fields) >= 2 {
				lut.Size3D, _ = strconv.Atoi(fields[1])
			}
		case "DOMAIN_MIN":
			if len(fields) >= 4 {
				lut.DomainMin[0], _ = strconv.ParseFloat(fields[1], 64)
				lut.DomainMin[1], _ = strconv.ParseFloat(fields[2], 64)
				lut.DomainMin[2], _ = strconv.ParseFloat(fields[3], 64)
			}
		case "DOMAIN_MAX":
			if len(fields) >= 4 {
				lut.DomainMax[0], _ = strconv.ParseFloat(fields[1], 64)
				lut.DomainMax[1], _ = strconv.ParseFloat(fields[2], 64)
				lut.DomainMax[2], _ = strconv.ParseFloat(fields[3], 64)
			}
		default:
			if len(fields) >= 3 {
				rv, err1 := strconv.ParseFloat(fields[0], 64)
				gv, err2 := strconv.ParseFloat(fields[1], 64)
				bv, err3 := strconv.ParseFloat(fields[2], 64)
				if err1 == nil && err2 == nil && err3 == nil {
					lut.Table = append(lut.Table, [3]float64{rv, gv, bv})
				}
			}
		}
	}
	if len(lut.Table) == 0 {
		return nil, fmt.Errorf("empty .cube LUT (no RGB triplets)")
	}
	return lut, nil
}

// Sample evaluates a 1D or 3D `.cube` LUT using linear / trilinear interpolation for normalized RGB in [0..1].
func (l *CubeLUT) Sample(r, g, b float64) (float64, float64, float64) {
	clamp01 := func(v float64) float64 {
		if v < 0 {
			return 0
		}
		if v > 1 {
			return 1
		}
		return v
	}
	r, g, b = clamp01(r), clamp01(g), clamp01(b)

	if l.Size3D > 1 && len(l.Table) >= l.Size3D*l.Size3D*l.Size3D {
		n := l.Size3D
		rf, gf, bf := r*float64(n-1), g*float64(n-1), b*float64(n-1)
		r0, g0, b0 := int(math.Floor(rf)), int(math.Floor(gf)), int(math.Floor(bf))
		r1, g1, b1 := min(r0+1, n-1), min(g0+1, n-1), min(b0+1, n-1)
		dr, dg, db := rf-float64(r0), gf-float64(g0), bf-float64(b0)

		at := func(ri, gi, bi int) [3]float64 {
			// Standard Adobe .cube ordering: Red changes fastest, then Green, then Blue
			return l.Table[(bi*n+gi)*n+ri]
		}
		c000 := at(r0, g0, b0)
		c100 := at(r1, g0, b0)
		c010 := at(r0, g1, b0)
		c110 := at(r1, g1, b0)
		c001 := at(r0, g0, b1)
		c101 := at(r1, g0, b1)
		c011 := at(r0, g1, b1)
		c111 := at(r1, g1, b1)

		var out [3]float64
		for ch := 0; ch < 3; ch++ {
			c00 := c000[ch]*(1-dr) + c100[ch]*dr
			c10 := c010[ch]*(1-dr) + c110[ch]*dr
			c01 := c001[ch]*(1-dr) + c101[ch]*dr
			c11 := c011[ch]*(1-dr) + c111[ch]*dr
			c0 := c00*(1-dg) + c10*dg
			c1 := c01*(1-dg) + c11*dg
			out[ch] = c0*(1-db) + c1*db
		}
		return out[0], out[1], out[2]
	}

	// 1D LUT fallback
	n := len(l.Table)
	sampleCh := func(v float64, ch int) float64 {
		f := v * float64(n-1)
		i0 := int(math.Floor(f))
		i1 := min(i0+1, n-1)
		d := f - float64(i0)
		return l.Table[i0][ch]*(1-d) + l.Table[i1][ch]*d
	}
	return sampleCh(r, 0), sampleCh(g, 1), sampleCh(b, 2)
}

// BakeToHardware approximates a `.cube` LUT into a hardware 3x3 ColorMatrix + 1536-byte 16-bit Gamma LUT + 256B MagicGray LUT.
func (l *CubeLUT) BakeToHardware(gamma float64) (ColorMatrix3x3, []byte, []byte) {
	if gamma < 1.0 || gamma > 4.0 {
		gamma = 2.8
	}
	// Sample primaries to extract linear 3x3 cross-channel matrix
	rr, gr, br := l.Sample(1, 0, 0)
	rg, gg, bg := l.Sample(0, 1, 0)
	rb, gb, bb := l.Sample(0, 0, 1)
	mat := ColorMatrix3x3{
		{rr, rg, rb},
		{gr, gg, gb},
		{br, bg, bb},
	}
	// Sample neutral diagonal [0..1] for 1536B Gamma LUT + 256B MagicGray auxiliary table
	lut1536 := make([]byte, 1536)
	magic256 := make([]byte, 256)
	for i := 0; i < 256; i++ {
		t := float64(i) / 255.0
		or, og, ob := l.Sample(t, t, t)
		outs := [3]float64{or, og, ob}
		for ch := 0; ch < 3; ch++ {
			v := math.Pow(math.Max(0, math.Min(1, outs[ch])), gamma) * 65535.0
			binary.LittleEndian.PutUint16(lut1536[ch*512+i*2:], uint16(math.Round(v)))
		}
		luma := 0.2126*or + 0.7152*og + 0.0722*ob
		magic256[i] = byte(math.Round(math.Max(0, math.Min(1, luma)) * 255.0))
	}
	return mat, lut1536, magic256
}

// WriteColorMatrix writes a 3x3 ColorMatrix3x3 to RegScannerColorMatrix (0x02000063, Q12 fixed-point)
// and RegScannerColorAdjMatrix (0x02000130, enable + 8-bit matrix), optionally saving to flash.
func (c *Client) WriteColorMatrix(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16, m ColorMatrix3x3, enable, save bool) error {
	// 16-bit signed Q12 fixed-point matrix (4096 = 1.0) at 0x02000063
	buf32 := make([]byte, 32)
	idx := 0
	for r := 0; r < 3; r++ {
		for col := 0; col < 3; col++ {
			q12 := int16(math.Round(min(max(m[r][col], -4.0), 4.0) * 4096.0))
			binary.LittleEndian.PutUint16(buf32[idx*2:], uint16(q12))
			idx++
		}
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerColorMatrix, buf32); err != nil {
		return err
	}

	// Enable flag (0x02 = enabled) + compact 8-bit matrix at 0x02000130
	buf10 := make([]byte, 10)
	if enable {
		buf10[0] = 0x02
	}
	idx = 1
	for r := 0; r < 3; r++ {
		for col := 0; col < 3; col++ {
			buf10[idx] = byte(math.Round(min(max(m[r][col], 0.0), 1.0) * 255.0))
			idx++
		}
	}
	if err := c.WriteReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerColorAdjMatrix, buf10); err != nil {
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

// ReadColorMatrix reads the active 3x3 Q12 ColorMatrix from 0x02000063 and enable flag from 0x02000130.
func (c *Client) ReadColorMatrix(ctx context.Context, senderAddr, portAddr byte, scanAddr uint16) (ColorMatrix3x3, bool, error) {
	raw, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerColorMatrix, 32)
	if err != nil {
		return IdentityColorMatrix(), false, err
	}
	var m ColorMatrix3x3
	idx := 0
	for r := 0; r < 3; r++ {
		for col := 0; col < 3; col++ {
			q12 := int16(binary.LittleEndian.Uint16(raw[idx*2:]))
			m[r][col] = float64(q12) / 4096.0
			idx++
		}
	}
	enRaw, err := c.ReadReg(ctx, senderAddr, DeviceScanner, portAddr, scanAddr, RegScannerColorAdjMatrix, 1)
	enabled := err == nil && len(enRaw) == 1 && enRaw[0] != 0
	return m, enabled, nil
}
