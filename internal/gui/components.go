package gui

import (
	"fmt"
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
)

// insetLayout applies explicit per-side padding (on the 4px grid) to a single child object.
type insetLayout struct {
	top, right, bottom, left float32
}

func (l insetLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	pos := fyne.NewPos(l.left, l.top)
	inner := fyne.NewSize(
		maxf(0, size.Width-l.left-l.right),
		maxf(0, size.Height-l.top-l.bottom),
	)
	for _, o := range objs {
		o.Move(pos)
		o.Resize(inner)
	}
}

func (l insetLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var w, h float32
	for _, o := range objs {
		ms := o.MinSize()
		if ms.Width > w {
			w = ms.Width
		}
		if ms.Height > h {
			h = ms.Height
		}
	}
	return fyne.NewSize(w+l.left+l.right, h+l.top+l.bottom)
}

func padded(top, right, bottom, left float32, obj fyne.CanvasObject) fyne.CanvasObject {
	return container.New(insetLayout{top: top, right: right, bottom: bottom, left: left}, obj)
}

// minWidthLayout enforces a minimum width while preserving natural height.
type minWidthLayout struct {
	width float32
}

func (l minWidthLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	for _, o := range objs {
		o.Move(fyne.NewPos(0, 0))
		o.Resize(size)
	}
}

func (l minWidthLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var w, h float32
	for _, o := range objs {
		ms := o.MinSize()
		if ms.Width > w {
			w = ms.Width
		}
		if ms.Height > h {
			h = ms.Height
		}
	}
	if w < l.width {
		w = l.width
	}
	return fyne.NewSize(w, h)
}

func withMinWidth(w float32, obj fyne.CanvasObject) fyne.CanvasObject {
	return container.New(minWidthLayout{width: w}, obj)
}

// gapVBoxLayout stacks visible items vertically with an explicit 4px-scale gap.
type gapVBoxLayout struct {
	gap float32
}

func (l gapVBoxLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	y := float32(0)
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		h := o.MinSize().Height
		o.Move(fyne.NewPos(0, y))
		o.Resize(fyne.NewSize(size.Width, h))
		y += h + l.gap
	}
}

func (l gapVBoxLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var w, h float32
	visible := 0
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		ms := o.MinSize()
		if ms.Width > w {
			w = ms.Width
		}
		h += ms.Height
		visible++
	}
	if visible > 1 {
		h += float32(visible-1) * l.gap
	}
	return fyne.NewSize(w, h)
}

func vstack(gap float32, objs ...fyne.CanvasObject) *fyne.Container {
	return container.New(gapVBoxLayout{gap: gap}, objs...)
}

// gapHBoxLayout arranges visible items horizontally with an explicit 4px-scale gap.
type gapHBoxLayout struct {
	gap float32
}

func (l gapHBoxLayout) Layout(objs []fyne.CanvasObject, size fyne.Size) {
	x := float32(0)
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		w := o.MinSize().Width
		o.Move(fyne.NewPos(x, 0))
		o.Resize(fyne.NewSize(w, size.Height))
		x += w + l.gap
	}
}

func (l gapHBoxLayout) MinSize(objs []fyne.CanvasObject) fyne.Size {
	var w, h float32
	visible := 0
	for _, o := range objs {
		if !o.Visible() {
			continue
		}
		ms := o.MinSize()
		w += ms.Width
		if ms.Height > h {
			h = ms.Height
		}
		visible++
	}
	if visible > 1 {
		w += float32(visible-1) * l.gap
	}
	return fyne.NewSize(w, h)
}

func hstack(gap float32, objs ...fyne.CanvasObject) *fyne.Container {
	return container.New(gapHBoxLayout{gap: gap}, objs...)
}

func hairlineH() fyne.CanvasObject {
	r := canvas.NewRectangle(colBorder)
	r.SetMinSize(fyne.NewSize(1, 1))
	return r
}

func hairlineV() fyne.CanvasObject {
	r := canvas.NewRectangle(colBorder)
	r.SetMinSize(fyne.NewSize(1, 1))
	return r
}

func surfacePanel(bg, border color.Color, radius float32, padV, padH float32, content fyne.CanvasObject) fyne.CanvasObject {
	rect := canvas.NewRectangle(bg)
	rect.CornerRadius = radius
	if border != nil {
		rect.StrokeColor = border
		rect.StrokeWidth = 1
	}
	return container.NewStack(rect, padded(padV, padH, padV, padH, content))
}

// sectionPanel renders a single elevated graphite panel (12px radius, 16/20px padding) with quiet hairline divider.
func sectionPanel(title string, body fyne.CanvasObject) fyne.CanvasObject {
	hdr := canvas.NewText(title, colTextPrimary)
	hdr.TextSize = 14
	hdr.TextStyle = fyne.TextStyle{Bold: true}

	inner := container.NewBorder(
		vstack(12, hdr, hairlineH()),
		nil, nil, nil,
		padded(12, 0, 0, 0, body),
	)
	return surfacePanel(colSurface, colBorder, 12, 16, 20, inner)
}

// sectionPanelFill renders an expanding graphite panel whose body fills remaining vertical height.
func sectionPanelFill(title string, actions fyne.CanvasObject, body fyne.CanvasObject) fyne.CanvasObject {
	hdr := canvas.NewText(title, colTextPrimary)
	hdr.TextSize = 14
	hdr.TextStyle = fyne.TextStyle{Bold: true}

	var topRow fyne.CanvasObject = hdr
	if actions != nil {
		topRow = container.NewBorder(nil, nil, hdr, actions)
	}
	inner := container.NewBorder(
		vstack(12, topRow, hairlineH()),
		nil, nil, nil,
		padded(12, 0, 0, 0, body),
	)
	return surfacePanel(colSurface, colBorder, 12, 16, 20, inner)
}

// pageShell frames a workspace view on a strict 4px grid (24px horizontal, 20px vertical margins).
func pageShell(title, subtitle string, actions fyne.CanvasObject, body fyne.CanvasObject) fyne.CanvasObject {
	h := canvas.NewText(title, colTextPrimary)
	h.TextSize = 22
	h.TextStyle = fyne.TextStyle{Bold: true}

	sub := widget.NewLabel(subtitle)
	sub.Wrapping = fyne.TextWrapWord
	sub.Importance = widget.LowImportance

	titleBlock := vstack(0, padded(0, 0, 0, 4, h), sub)
	var headerRow fyne.CanvasObject = titleBlock
	if actions != nil {
		headerRow = container.NewBorder(nil, nil, nil, padded(0, 0, 0, 16, container.NewCenter(actions)), titleBlock)
	}

	header := vstack(12, headerRow, hairlineH())
	return padded(20, 24, 20, 24, container.NewBorder(header, nil, nil, nil, padded(16, 0, 0, 0, body)))
}

// labeledField places a 12px muted label 4px above its input control.
func labeledField(label string, ctrl fyne.CanvasObject) fyne.CanvasObject {
	lbl := canvas.NewText(label, colTextSecondary)
	lbl.TextSize = 12
	return vstack(4, lbl, ctrl)
}

// captionText creates 12px secondary helper text.
func captionText(text string) *canvas.Text {
	t := canvas.NewText(text, colTextSecondary)
	t.TextSize = 12
	return t
}

// statCardState holds dynamic canvas elements for a direct-on-canvas telemetry stat card.
type statCardState struct {
	card  fyne.CanvasObject
	value *canvas.Text
	meta  *canvas.Text
	dot   *canvas.Circle
}

func newStatCard(label string, monoValue bool, withDot bool) *statCardState {
	lbl := canvas.NewText(label, colTextMuted)
	lbl.TextSize = 12

	val := canvas.NewText("—", colTextPrimary)
	val.TextSize = 20
	val.TextStyle = fyne.TextStyle{Bold: true, Monospace: monoValue}

	meta := canvas.NewText("—", colTextSecondary)
	meta.TextSize = 12
	meta.TextStyle = fyne.TextStyle{Monospace: true}

	var dot *canvas.Circle
	var metaRow fyne.CanvasObject = meta
	if withDot {
		dot = canvas.NewCircle(colTextMuted)
		dotBox := container.NewGridWrap(fyne.NewSize(6, 6), dot)
		metaRow = hstack(8, container.NewCenter(dotBox), meta)
	}

	card := surfacePanel(colSurface, colBorder, 12, 16, 16, vstack(4, lbl, padded(4, 0, 4, 0, val), metaRow))
	return &statCardState{
		card:  card,
		value: val,
		meta:  meta,
		dot:   dot,
	}
}

func (s *statCardState) set(value, meta string, dotColor color.Color) {
	s.value.Text = value
	s.value.Refresh()
	s.meta.Text = meta
	s.meta.Refresh()
	if s.dot != nil && dotColor != nil {
		s.dot.FillColor = dotColor
		s.dot.Refresh()
	}
}

func monoEntry(minRows int, placeholder string) *widget.Entry {
	e := widget.NewMultiLineEntry()
	e.TextStyle = fyne.TextStyle{Monospace: true}
	if minRows > 0 {
		e.SetMinRowsVisible(minRows)
	}
	if placeholder != "" {
		e.SetPlaceHolder(placeholder)
	}
	return e
}

func newStatusIndicator() (*canvas.Circle, fyne.CanvasObject) {
	dot := canvas.NewCircle(colTextMuted)
	dot.Resize(fyne.NewSize(8, 8))
	box := container.NewGridWrap(fyne.NewSize(8, 8), dot)
	return dot, container.NewCenter(box)
}

// navGroupHeader renders a quiet sentence-case sidebar section label with proper visual grouping.
func navGroupHeader(title string, first bool) fyne.CanvasObject {
	t := canvas.NewText(title, colTextMuted)
	t.TextSize = 12
	top := float32(20)
	if first {
		top = 8
	}
	return padded(top, 8, 8, 12, t)
}

// navRow is a quiet 32px sidebar navigation item with a fixed 16px icon column,
// aligned label start, raised graphite active step, and 2px cobalt signal rail.
type navRow struct {
	widget.BaseWidget
	label   string
	icon    lineIcon
	active  bool
	hovered bool
	onTap   func()
}

func newNavRow(label string, icon lineIcon, onTap func()) *navRow {
	r := &navRow{
		label: label,
		icon:  icon,
		onTap: onTap,
	}
	r.ExtendBaseWidget(r)
	return r
}

func (r *navRow) SetActive(active bool) {
	if r.active == active {
		return
	}
	r.active = active
	r.Refresh()
}

func (r *navRow) Tapped(_ *fyne.PointEvent) {
	if r.onTap != nil {
		r.onTap()
	}
}

func (r *navRow) MouseIn(_ *desktop.MouseEvent) {
	r.hovered = true
	r.Refresh()
}

func (r *navRow) MouseMoved(_ *desktop.MouseEvent) {}

func (r *navRow) MouseOut() {
	r.hovered = false
	r.Refresh()
}

func (r *navRow) CreateRenderer() fyne.WidgetRenderer {
	bg := canvas.NewRectangle(color.Transparent)
	bg.CornerRadius = 8
	bg.StrokeWidth = 1

	rail := canvas.NewRectangle(colAccent)
	rail.CornerRadius = 1

	img := canvas.NewImageFromResource(r.icon.muted())
	img.FillMode = canvas.ImageFillContain

	txt := canvas.NewText(r.label, colTextSecondary)
	txt.TextSize = 13

	rend := &navRowRenderer{
		row:  r,
		bg:   bg,
		rail: rail,
		img:  img,
		txt:  txt,
	}
	rend.Refresh()
	return rend
}

type navRowRenderer struct {
	row  *navRow
	bg   *canvas.Rectangle
	rail *canvas.Rectangle
	img  *canvas.Image
	txt  *canvas.Text
}

func (r *navRowRenderer) MinSize() fyne.Size {
	return fyne.NewSize(216, 32)
}

func (r *navRowRenderer) Layout(sz fyne.Size) {
	r.bg.Move(fyne.NewPos(0, 0))
	r.bg.Resize(sz)

	r.rail.Move(fyne.NewPos(0, (sz.Height-16)/2))
	r.rail.Resize(fyne.NewSize(2, 16))

	r.img.Move(fyne.NewPos(12, (sz.Height-16)/2))
	r.img.Resize(fyne.NewSize(16, 16))

	txtH := r.txt.MinSize().Height
	r.txt.Move(fyne.NewPos(38, (sz.Height-txtH)/2))
	r.txt.Resize(fyne.NewSize(maxf(0, sz.Width-46), txtH))
}

func (r *navRowRenderer) Refresh() {
	switch {
	case r.row.active:
		r.bg.FillColor = colRaised
		r.bg.StrokeColor = colBorderStrong
		r.rail.Show()
		r.img.Resource = r.row.icon.primary()
		r.txt.Color = colTextPrimary
		r.txt.TextStyle = fyne.TextStyle{Bold: true}
	case r.row.hovered:
		r.bg.FillColor = color.NRGBA{R: 28, G: 28, B: 31, A: 255}
		r.bg.StrokeColor = color.Transparent
		r.rail.Hide()
		r.img.Resource = r.row.icon.secondary()
		r.txt.Color = colTextPrimary
		r.txt.TextStyle = fyne.TextStyle{}
	default:
		r.bg.FillColor = color.Transparent
		r.bg.StrokeColor = color.Transparent
		r.rail.Hide()
		r.img.Resource = r.row.icon.muted()
		r.txt.Color = colTextSecondary
		r.txt.TextStyle = fyne.TextStyle{}
	}
	r.bg.Refresh()
	r.rail.Refresh()
	r.img.Refresh()
	r.txt.Refresh()
}

func (r *navRowRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.rail, r.img, r.txt}
}

func (r *navRowRenderer) Destroy() {}

// tallyCard is a broadcast-desk output state selector with a calibrated hardware tally lamp.
// Only the active output state illuminates its lamp and surface step.
type tallyCard struct {
	widget.BaseWidget
	title      string
	hint       string
	tallyColor color.NRGBA
	active     bool
	hovered    bool
	onTap      func()
}

func newTallyCard(title, hint string, tally color.NRGBA, onTap func()) *tallyCard {
	tc := &tallyCard{
		title:      title,
		hint:       hint,
		tallyColor: tally,
		onTap:      onTap,
	}
	tc.ExtendBaseWidget(tc)
	return tc
}

func (t *tallyCard) SetActive(active bool) {
	if t.active == active {
		return
	}
	t.active = active
	t.Refresh()
}

func (t *tallyCard) Tapped(_ *fyne.PointEvent) {
	if t.onTap != nil {
		t.onTap()
	}
}

func (t *tallyCard) MouseIn(_ *desktop.MouseEvent) {
	t.hovered = true
	t.Refresh()
}

func (t *tallyCard) MouseMoved(_ *desktop.MouseEvent) {}

func (t *tallyCard) MouseOut() {
	t.hovered = false
	t.Refresh()
}

func (t *tallyCard) CreateRenderer() fyne.WidgetRenderer {
	bg := canvas.NewRectangle(colWell)
	bg.CornerRadius = 8
	bg.StrokeWidth = 1

	lamp := canvas.NewCircle(colTextMuted)

	title := canvas.NewText(t.title, colTextPrimary)
	title.TextSize = 14
	title.TextStyle = fyne.TextStyle{Bold: true}

	hint := canvas.NewText(t.hint, colTextMuted)
	hint.TextSize = 12
	hint.TextStyle = fyne.TextStyle{Monospace: true}

	r := &tallyCardRenderer{
		card:  t,
		bg:    bg,
		lamp:  lamp,
		title: title,
		hint:  hint,
	}
	r.Refresh()
	return r
}

type tallyCardRenderer struct {
	card  *tallyCard
	bg    *canvas.Rectangle
	lamp  *canvas.Circle
	title *canvas.Text
	hint  *canvas.Text
}

func (r *tallyCardRenderer) MinSize() fyne.Size {
	return fyne.NewSize(160, 56)
}

func (r *tallyCardRenderer) Layout(sz fyne.Size) {
	r.bg.Move(fyne.NewPos(0, 0))
	r.bg.Resize(sz)

	r.lamp.Move(fyne.NewPos(16, 16))
	r.lamp.Resize(fyne.NewSize(8, 8))

	tH := r.title.MinSize().Height
	r.title.Move(fyne.NewPos(32, 12))
	r.title.Resize(fyne.NewSize(maxf(0, sz.Width-44), tH))

	hH := r.hint.MinSize().Height
	r.hint.Move(fyne.NewPos(32, 32))
	r.hint.Resize(fyne.NewSize(maxf(0, sz.Width-44), hH))
}

func (r *tallyCardRenderer) Refresh() {
	switch {
	case r.card.active:
		r.bg.FillColor = colRaised
		stroke := r.card.tallyColor
		stroke.A = 160
		r.bg.StrokeColor = stroke
		r.lamp.FillColor = r.card.tallyColor
		r.title.Color = colTextPrimary
		r.hint.Color = colTextSecondary
	case r.card.hovered:
		r.bg.FillColor = color.NRGBA{R: 28, G: 28, B: 31, A: 255}
		r.bg.StrokeColor = colBorderStrong
		r.lamp.FillColor = colTextSecondary
		r.title.Color = colTextPrimary
		r.hint.Color = colTextMuted
	default:
		r.bg.FillColor = colWell
		r.bg.StrokeColor = colBorder
		r.lamp.FillColor = color.NRGBA{R: 72, G: 72, B: 78, A: 255}
		r.title.Color = colTextSecondary
		r.hint.Color = colTextMuted
	}
	r.bg.Refresh()
	r.lamp.Refresh()
	r.title.Refresh()
	r.hint.Refresh()
}

func (r *tallyCardRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.lamp, r.title, r.hint}
}

func (r *tallyCardRenderer) Destroy() {}

// graphiteProgress is a quiet dark-surface progress bar with tabular monospace percentage.
type graphiteProgress struct {
	widget.BaseWidget
	value float64
}

func newGraphiteProgress() *graphiteProgress {
	p := &graphiteProgress{}
	p.ExtendBaseWidget(p)
	return p
}

func (p *graphiteProgress) SetValue(v float64) {
	if v < 0 {
		v = 0
	} else if v > 1 {
		v = 1
	}
	p.value = v
	p.Refresh()
}

func (p *graphiteProgress) CreateRenderer() fyne.WidgetRenderer {
	bg := canvas.NewRectangle(colWell)
	bg.CornerRadius = 6
	bg.StrokeColor = colBorderStrong
	bg.StrokeWidth = 1

	fill := canvas.NewRectangle(colAccent)
	fill.CornerRadius = 5

	lbl := canvas.NewText("0%", colTextSecondary)
	lbl.TextSize = 12
	lbl.TextStyle = fyne.TextStyle{Monospace: true}
	lbl.Alignment = fyne.TextAlignCenter

	r := &graphiteProgressRenderer{p: p, bg: bg, fill: fill, lbl: lbl}
	r.Refresh()
	return r
}

type graphiteProgressRenderer struct {
	p    *graphiteProgress
	bg   *canvas.Rectangle
	fill *canvas.Rectangle
	lbl  *canvas.Text
	size fyne.Size
}

func (r *graphiteProgressRenderer) MinSize() fyne.Size {
	return fyne.NewSize(120, 24)
}

func (r *graphiteProgressRenderer) Layout(sz fyne.Size) {
	r.size = sz
	r.bg.Move(fyne.NewPos(0, 0))
	r.bg.Resize(sz)
	r.layoutFill()
	th := r.lbl.MinSize().Height
	r.lbl.Move(fyne.NewPos(0, (sz.Height-th)/2))
	r.lbl.Resize(fyne.NewSize(sz.Width, th))
}

func (r *graphiteProgressRenderer) layoutFill() {
	if r.p.value <= 0 || r.size.Width <= 2 {
		r.fill.Hide()
		return
	}
	r.fill.Show()
	innerW := (r.size.Width - 2) * float32(r.p.value)
	if innerW < 4 {
		innerW = 4
	}
	r.fill.Move(fyne.NewPos(1, 1))
	r.fill.Resize(fyne.NewSize(innerW, maxf(0, r.size.Height-2)))
}

func (r *graphiteProgressRenderer) Refresh() {
	pct := int(r.p.value*100 + 0.5)
	r.lbl.Text = fmt.Sprintf("%d%%", pct)
	if r.p.value > 0 {
		r.lbl.Color = colTextPrimary
	} else {
		r.lbl.Color = colTextSecondary
	}
	r.layoutFill()
	r.bg.Refresh()
	r.fill.Refresh()
	r.lbl.Refresh()
}

func (r *graphiteProgressRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.fill, r.lbl}
}

func (r *graphiteProgressRenderer) Destroy() {}
