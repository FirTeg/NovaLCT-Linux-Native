package gui

import (
	"fmt"
	"image/color"
	"math"
	"sort"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/widget"

	"github.com/novalct-linux/novalct/internal/i18n"
	"github.com/novalct-linux/novalct/pkg/mars"
)

// Calibrated Ethernet port signal palette tuned for dark matte graphite control rooms.
var portPalette = []color.NRGBA{
	{R: 59, G: 130, B: 246, A: 255},  // Port 0: Cobalt (brand accent)
	{R: 76, G: 195, B: 138, A: 255},  // Port 1: Signal Green
	{R: 229, G: 161, B: 36, A: 255},  // Port 2: Amber
	{R: 229, G: 72, B: 77, A: 255},   // Port 3: Crimson
	{R: 45, G: 196, B: 190, A: 255},  // Port 4: Teal
	{R: 238, G: 122, B: 52, A: 255},  // Port 5: Ember
	{R: 139, G: 140, B: 246, A: 255}, // Port 6: Periwinkle
	{R: 168, G: 180, B: 196, A: 255}, // Port 7: Steel
}

func portColor(port byte) color.NRGBA {
	return portPalette[int(port)%len(portPalette)]
}

// TopologyCanvas is an interactive vector LED wall canvas widget displaying cabinets,
// calibrated Ethernet port routes, pixel-dimension scale ticks, and click-to-select hit testing.
type TopologyCanvas struct {
	widget.BaseWidget
	topo        *mars.ScreenTopology
	selectedIdx int
	onSelect    func(idx int)
	compact     bool

	scale   float32
	offsetX float32
	offsetY float32
}

// NewTopologyCanvas constructs a full interactive LED wall topology editor canvas.
func NewTopologyCanvas(onSelect func(idx int)) *TopologyCanvas {
	tc := &TopologyCanvas{
		selectedIdx: -1,
		onSelect:    onSelect,
	}
	tc.ExtendBaseWidget(tc)
	return tc
}

// NewCompactTopologyPreview constructs a compact live wall preview for the Overview screen.
func NewCompactTopologyPreview(onTap func()) *TopologyCanvas {
	tc := &TopologyCanvas{
		selectedIdx: -1,
		compact:     true,
		onSelect: func(_ int) {
			if onTap != nil {
				onTap()
			}
		},
	}
	tc.ExtendBaseWidget(tc)
	return tc
}

// SetTopology updates the displayed ScreenTopology and repaints the canvas.
func (tc *TopologyCanvas) SetTopology(topo *mars.ScreenTopology, selectedIdx int) {
	tc.topo = topo
	tc.selectedIdx = selectedIdx
	tc.Refresh()
}

// SelectedIndex returns the currently selected cabinet index (-1 if none).
func (tc *TopologyCanvas) SelectedIndex() int {
	return tc.selectedIdx
}

// MinSize ensures the canvas always claims comfortable drawing area on the 4px grid.
func (tc *TopologyCanvas) MinSize() fyne.Size {
	if tc.compact {
		return fyne.NewSize(200, 220)
	}
	return fyne.NewSize(460, 360)
}

// Tapped performs cabinet hit-testing in wall pixel coordinates.
func (tc *TopologyCanvas) Tapped(ev *fyne.PointEvent) {
	if tc.compact {
		if tc.onSelect != nil {
			tc.onSelect(0)
		}
		return
	}
	if tc.topo == nil || tc.scale <= 0 {
		return
	}
	wx := (ev.Position.X - tc.offsetX) / tc.scale
	wy := (ev.Position.Y - tc.offsetY) / tc.scale

	hit := -1
	for i, c := range tc.topo.Cabinets {
		if wx >= float32(c.X) && wx <= float32(c.X+c.Width) &&
			wy >= float32(c.Y) && wy <= float32(c.Y+c.Height) {
			hit = i
			break
		}
	}
	if hit != -1 {
		tc.selectedIdx = hit
		tc.Refresh()
		if tc.onSelect != nil {
			tc.onSelect(hit)
		}
	}
}

func (tc *TopologyCanvas) CreateRenderer() fyne.WidgetRenderer {
	return &topologyCanvasRenderer{tc: tc}
}

type topologyCanvasRenderer struct {
	tc      *TopologyCanvas
	objects []fyne.CanvasObject
	size    fyne.Size
}

func (r *topologyCanvasRenderer) MinSize() fyne.Size {
	return r.tc.MinSize()
}

func (r *topologyCanvasRenderer) Objects() []fyne.CanvasObject {
	return r.objects
}

func (r *topologyCanvasRenderer) Destroy() {}

func (r *topologyCanvasRenderer) Layout(sz fyne.Size) {
	r.size = sz
	r.rebuild()
}

func (r *topologyCanvasRenderer) Refresh() {
	r.rebuild()
	canvas.Refresh(r.tc)
}

func (r *topologyCanvasRenderer) rebuild() {
	w := r.size.Width
	h := r.size.Height
	if w < 10 || h < 10 {
		ms := r.tc.MinSize()
		w, h = ms.Width, ms.Height
	}

	objs := make([]fyne.CanvasObject, 0, 72)

	bg := canvas.NewRectangle(colWell)
	bg.CornerRadius = 8
	bg.StrokeColor = colBorder
	bg.StrokeWidth = 1
	bg.Resize(fyne.NewSize(w, h))
	bg.Move(fyne.NewPos(0, 0))
	objs = append(objs, bg)

	topo := r.tc.topo
	if topo == nil || len(topo.Cabinets) == 0 {
		empty := canvas.NewText(i18n.T("screen.canvas_empty"), colTextMuted)
		empty.TextSize = 12
		empty.Alignment = fyne.TextAlignCenter
		empty.Move(fyne.NewPos(w/2, h/2-8))
		objs = append(objs, empty)
		r.objects = objs
		return
	}

	wallW, wallH := topo.TotalBounds()
	if wallW == 0 {
		wallW = 512
	}
	if wallH == 0 {
		wallH = 512
	}

	pad := float32(28)
	footerH := float32(28)
	if r.tc.compact {
		pad = 20
		footerH = 24
	}
	availW := maxf(40, w-pad*2)
	availH := maxf(40, h-pad*2-footerH)

	scaleX := availW / float32(wallW)
	scaleY := availH / float32(wallH)
	scale := scaleX
	if scaleY < scale {
		scale = scaleY
	}
	drawW := float32(wallW) * scale
	drawH := float32(wallH) * scale
	offX := (w - drawW) / 2
	offY := pad + (availH-drawH)/2

	r.tc.scale = scale
	r.tc.offsetX = offX
	r.tc.offsetY = offY

	// Subtle stage frame behind the cabinet array.
	wallFrame := canvas.NewRectangle(colDeepest)
	wallFrame.CornerRadius = 6
	wallFrame.StrokeColor = colBorderStrong
	wallFrame.StrokeWidth = 1
	wallFrame.Move(fyne.NewPos(offX-2, offY-2))
	wallFrame.Resize(fyne.NewSize(drawW+4, drawH+4))
	objs = append(objs, wallFrame)

	// Coordinate origin & total dimension ticks along wall perimeter (full canvas).
	if !r.tc.compact {
		dimTop := canvas.NewText(fmt.Sprintf("%d × %d px", wallW, wallH), colTextMuted)
		dimTop.TextSize = 11
		dimTop.TextStyle = fyne.TextStyle{Monospace: true}
		dimTop.Move(fyne.NewPos(offX, maxf(6, offY-18)))
		objs = append(objs, dimTop)
	}

	byPort := make(map[byte][]mars.CabinetNode)
	for idx, c := range topo.Cabinets {
		byPort[c.PortAddr] = append(byPort[c.PortAddr], c)

		cx := offX + float32(c.X)*scale
		cy := offY + float32(c.Y)*scale
		cw := float32(c.Width) * scale
		ch := float32(c.Height) * scale

		baseCol := portColor(c.PortAddr)
		fill := baseCol
		fill.A = 34
		stroke := baseCol
		stroke.A = 165
		strokeW := float32(1.5)
		if !r.tc.compact && idx == r.tc.selectedIdx {
			fill.A = 76
			stroke = colTextPrimary
			strokeW = 2.0
		}

		rect := canvas.NewRectangle(fill)
		rect.CornerRadius = 4
		rect.StrokeColor = stroke
		rect.StrokeWidth = strokeW
		rect.Move(fyne.NewPos(cx+2, cy+2))
		rect.Resize(fyne.NewSize(maxf(cw-4, 4), maxf(ch-4, 4)))
		objs = append(objs, rect)

		if cw >= 48 && ch >= 32 {
			title := canvas.NewText(fmt.Sprintf("P%d·C%d", c.PortAddr, c.ScanBoardAddr), colTextPrimary)
			title.TextStyle = fyne.TextStyle{Bold: true, Monospace: true}
			title.TextSize = 11
			if !r.tc.compact {
				title.TextSize = 12
			}
			title.Move(fyne.NewPos(cx+8, cy+6))
			objs = append(objs, title)

			if !r.tc.compact && ch >= 58 {
				sub := canvas.NewText(fmt.Sprintf("(%d,%d) %d×%d", c.X, c.Y, c.Width, c.Height), colTextSecondary)
				sub.TextStyle = fyne.TextStyle{Monospace: true}
				sub.TextSize = 11
				sub.Move(fyne.NewPos(cx+8, cy+24))
				objs = append(objs, sub)
			}
		}
	}

	portKeys := make([]int, 0, len(byPort))
	for p := range byPort {
		portKeys = append(portKeys, int(p))
	}
	sort.Ints(portKeys)

	for _, pk := range portKeys {
		port := byte(pk)
		cabs := byPort[port]
		sort.Slice(cabs, func(i, j int) bool { return cabs[i].ScanBoardAddr < cabs[j].ScanBoardAddr })
		col := portColor(port)

		for i := 0; i < len(cabs); i++ {
			c := cabs[i]
			x1 := offX + (float32(c.X)+float32(c.Width)/2)*scale
			y1 := offY + (float32(c.Y)+float32(c.Height)/2)*scale

			if i == 0 {
				dotSz := float32(8)
				if r.tc.compact {
					dotSz = 6
				}
				dot := canvas.NewCircle(col)
				dot.Move(fyne.NewPos(x1-dotSz/2, y1-dotSz/2))
				dot.Resize(fyne.NewSize(dotSz, dotSz))
				objs = append(objs, dot)
			}
			if i+1 < len(cabs) {
				next := cabs[i+1]
				x2 := offX + (float32(next.X)+float32(next.Width)/2)*scale
				y2 := offY + (float32(next.Y)+float32(next.Height)/2)*scale

				ln := canvas.NewLine(col)
				ln.StrokeWidth = 2.0
				if r.tc.compact {
					ln.StrokeWidth = 1.5
				}
				ln.Position1 = fyne.NewPos(x1, y1)
				ln.Position2 = fyne.NewPos(x2, y2)
				objs = append(objs, ln)

				mx := (x1 + x2) / 2
				my := (y1 + y2) / 2
				ang := math.Atan2(float64(y2-y1), float64(x2-x1))
				headLen := 8.0
				if r.tc.compact {
					headLen = 6.0
				}
				a1 := ang + math.Pi*0.80
				a2 := ang - math.Pi*0.80

				h1 := canvas.NewLine(col)
				h1.StrokeWidth = ln.StrokeWidth
				h1.Position1 = fyne.NewPos(mx, my)
				h1.Position2 = fyne.NewPos(mx+float32(headLen*math.Cos(a1)), my+float32(headLen*math.Sin(a1)))
				objs = append(objs, h1)

				h2 := canvas.NewLine(col)
				h2.StrokeWidth = ln.StrokeWidth
				h2.Position1 = fyne.NewPos(mx, my)
				h2.Position2 = fyne.NewPos(mx+float32(headLen*math.Cos(a2)), my+float32(headLen*math.Sin(a2)))
				objs = append(objs, h2)
			}
		}
	}

	// Footer: compact port color legend + total wall geometry.
	if r.tc.compact {
		capTxt := fmt.Sprintf("%d × %d px  ·  %d", wallW, wallH, len(topo.Cabinets))
		footer := canvas.NewText(capTxt, colTextMuted)
		footer.TextSize = 11
		footer.TextStyle = fyne.TextStyle{Monospace: true}
		footer.Move(fyne.NewPos(12, h-20))
		objs = append(objs, footer)
	} else {
		lx := float32(16)
		ly := h - 22
		for _, pk := range portKeys {
			port := byte(pk)
			d := canvas.NewCircle(portColor(port))
			d.Move(fyne.NewPos(lx, ly+3))
			d.Resize(fyne.NewSize(8, 8))
			objs = append(objs, d)

			pt := canvas.NewText(fmt.Sprintf("P%d (%d)", port, len(byPort[port])), colTextSecondary)
			pt.TextSize = 11
			pt.TextStyle = fyne.TextStyle{Monospace: true}
			pt.Move(fyne.NewPos(lx+12, ly))
			objs = append(objs, pt)
			lx += pt.MinSize().Width + 24
		}

		footer := canvas.NewText(i18n.T("screen.canvas_hint"), colTextMuted)
		footer.TextSize = 11
		footer.Alignment = fyne.TextAlignTrailing
		footer.Move(fyne.NewPos(w-16, ly))
		objs = append(objs, footer)
	}

	r.objects = objs
}

func maxf(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
