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

var portPalette = []color.NRGBA{
	{R: 43, G: 138, B: 226, A: 220},  // Port 0: Cobalt
	{R: 46, G: 189, B: 118, A: 220},  // Port 1: Emerald
	{R: 229, G: 161, B: 36, A: 220},  // Port 2: Amber
	{R: 156, G: 112, B: 245, A: 220}, // Port 3: Violet
	{R: 224, G: 79, B: 95, A: 220},   // Port 4: Crimson
	{R: 45, G: 196, B: 190, A: 220},  // Port 5: Teal
	{R: 238, G: 122, B: 52, A: 220},  // Port 6: Tangerine
	{R: 108, G: 140, B: 245, A: 220}, // Port 7: Periwinkle
}

func portColor(port byte) color.NRGBA {
	return portPalette[int(port)%len(portPalette)]
}

// TopologyCanvas is an interactive vector LED wall canvas widget displaying cabinets,
// Ethernet port colors, daisy-chain signal arrows, and click-to-select hit testing.
type TopologyCanvas struct {
	widget.BaseWidget
	topo        *mars.ScreenTopology
	selectedIdx int
	onSelect    func(idx int)

	scale   float32
	offsetX float32
	offsetY float32
}

// NewTopologyCanvas constructs a new interactive LED wall canvas.
func NewTopologyCanvas(onSelect func(idx int)) *TopologyCanvas {
	tc := &TopologyCanvas{
		selectedIdx: -1,
		onSelect:    onSelect,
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

// MinSize ensures the canvas always claims comfortable drawing area.
func (tc *TopologyCanvas) MinSize() fyne.Size {
	return fyne.NewSize(460, 360)
}

// Tapped performs cabinet hit-testing in wall pixel coordinates.
func (tc *TopologyCanvas) Tapped(ev *fyne.PointEvent) {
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
		w, h = 460, 360
	}

	objs := make([]fyne.CanvasObject, 0, 64)

	bg := canvas.NewRectangle(colWell)
	bg.CornerRadius = 8
	bg.StrokeColor = colBorder
	bg.StrokeWidth = 1
	bg.Resize(fyne.NewSize(w, h))
	bg.Move(fyne.NewPos(0, 0))
	objs = append(objs, bg)

	topo := r.tc.topo
	if topo == nil || len(topo.Cabinets) == 0 {
		empty := canvas.NewText(i18n.T("screen.canvas_empty"), colTextSecondary)
		empty.TextSize = 13.5
		empty.Alignment = fyne.TextAlignCenter
		empty.Move(fyne.NewPos(w/2, h/2-10))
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

	const pad float32 = 28
	availW := w - pad*2
	availH := h - pad*2 - 24
	if availW < 40 {
		availW = 40
	}
	if availH < 40 {
		availH = 40
	}

	scaleX := availW / float32(wallW)
	scaleY := availH / float32(wallH)
	scale := scaleX
	if scaleY < scale {
		scale = scaleY
	}
	offX := (w - float32(wallW)*scale) / 2
	offY := pad + (availH-float32(wallH)*scale)/2

	r.tc.scale = scale
	r.tc.offsetX = offX
	r.tc.offsetY = offY

	wallFrame := canvas.NewRectangle(colChrome)
	wallFrame.StrokeColor = colBorder
	wallFrame.StrokeWidth = 1.5
	wallFrame.Move(fyne.NewPos(offX, offY))
	wallFrame.Resize(fyne.NewSize(float32(wallW)*scale, float32(wallH)*scale))
	objs = append(objs, wallFrame)

	byPort := make(map[byte][]mars.CabinetNode)
	for idx, c := range topo.Cabinets {
		byPort[c.PortAddr] = append(byPort[c.PortAddr], c)

		cx := offX + float32(c.X)*scale
		cy := offY + float32(c.Y)*scale
		cw := float32(c.Width) * scale
		ch := float32(c.Height) * scale

		fill := portColor(c.PortAddr)
		fill.A = 65
		stroke := portColor(c.PortAddr)
		strokeW := float32(1.8)
		if idx == r.tc.selectedIdx {
			fill.A = 120
			stroke = colTextPrimary
			strokeW = 2.6
		}

		rect := canvas.NewRectangle(fill)
		rect.CornerRadius = 3
		rect.StrokeColor = stroke
		rect.StrokeWidth = strokeW
		rect.Move(fyne.NewPos(cx+1.5, cy+1.5))
		rect.Resize(fyne.NewSize(maxf(cw-3, 4), maxf(ch-3, 4)))
		objs = append(objs, rect)

		if cw >= 52 && ch >= 36 {
			title := canvas.NewText(fmt.Sprintf("P%d-C%d", c.PortAddr, c.ScanBoardAddr), colTextPrimary)
			title.TextStyle = fyne.TextStyle{Bold: true}
			title.TextSize = 12
			title.Move(fyne.NewPos(cx+7, cy+6))
			objs = append(objs, title)

			if ch >= 58 {
				sub := canvas.NewText(fmt.Sprintf("(%d,%d) %dx%d", c.X, c.Y, c.Width, c.Height), colTextSecondary)
				sub.TextSize = 10.5
				sub.Move(fyne.NewPos(cx+7, cy+23))
				objs = append(objs, sub)
			}
		}
	}

	for port, cabs := range byPort {
		sort.Slice(cabs, func(i, j int) bool { return cabs[i].ScanBoardAddr < cabs[j].ScanBoardAddr })
		col := portColor(port)
		col.A = 255

		for i := 0; i < len(cabs); i++ {
			c := cabs[i]
			x1 := offX + (float32(c.X)+float32(c.Width)/2)*scale
			y1 := offY + (float32(c.Y)+float32(c.Height)/2)*scale

			if i == 0 {
				dot := canvas.NewCircle(col)
				dot.Move(fyne.NewPos(x1-5.5, y1-5.5))
				dot.Resize(fyne.NewSize(11, 11))
				objs = append(objs, dot)
			}
			if i+1 < len(cabs) {
				next := cabs[i+1]
				x2 := offX + (float32(next.X)+float32(next.Width)/2)*scale
				y2 := offY + (float32(next.Y)+float32(next.Height)/2)*scale

				ln := canvas.NewLine(col)
				ln.StrokeWidth = 2.2
				ln.Position1 = fyne.NewPos(x1, y1)
				ln.Position2 = fyne.NewPos(x2, y2)
				objs = append(objs, ln)

				mx := (x1 + x2) / 2
				my := (y1 + y2) / 2
				ang := math.Atan2(float64(y2-y1), float64(x2-x1))
				const headLen = 8.5
				a1 := ang + math.Pi*0.80
				a2 := ang - math.Pi*0.80

				h1 := canvas.NewLine(col)
				h1.StrokeWidth = 2.2
				h1.Position1 = fyne.NewPos(mx, my)
				h1.Position2 = fyne.NewPos(mx+float32(headLen*math.Cos(a1)), my+float32(headLen*math.Sin(a1)))
				objs = append(objs, h1)

				h2 := canvas.NewLine(col)
				h2.StrokeWidth = 2.2
				h2.Position1 = fyne.NewPos(mx, my)
				h2.Position2 = fyne.NewPos(mx+float32(headLen*math.Cos(a2)), my+float32(headLen*math.Sin(a2)))
				objs = append(objs, h2)
			}
		}
	}

	capTxt := i18n.Tf("screen.canvas_footer", wallW, wallH, len(topo.Cabinets))
	footer := canvas.NewText(capTxt, colTextSecondary)
	footer.TextSize = 11.5
	footer.Move(fyne.NewPos(12, h-22))
	objs = append(objs, footer)

	r.objects = objs
}

func maxf(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
