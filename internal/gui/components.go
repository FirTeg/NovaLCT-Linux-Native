package gui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// insetLayout applies explicit per-side padding to a single child object.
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

// minWidthLayout enforces a minimum width while respecting the child's natural height.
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

// tightVBox stacks items with an explicit small vertical gap.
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

// sectionPanel renders a single elevated surface panel with a clear heading and generous padding.
func sectionPanel(title string, body fyne.CanvasObject) fyne.CanvasObject {
	hdr := canvas.NewText(title, colTextPrimary)
	hdr.TextSize = 14.5
	hdr.TextStyle = fyne.TextStyle{Bold: true}

	inner := container.NewBorder(
		vstack(8, hdr, hairlineH()),
		nil, nil, nil,
		padded(8, 0, 0, 0, body),
	)
	return surfacePanel(colSurface, colBorder, 8, 12, 14, inner)
}

// sectionPanelScrolling renders a fixed-height/expandable section panel whose body fills remaining vertical space.
func sectionPanelFill(title string, actions fyne.CanvasObject, body fyne.CanvasObject) fyne.CanvasObject {
	hdr := canvas.NewText(title, colTextPrimary)
	hdr.TextSize = 14.5
	hdr.TextStyle = fyne.TextStyle{Bold: true}

	var topRow fyne.CanvasObject = hdr
	if actions != nil {
		topRow = container.NewBorder(nil, nil, hdr, actions)
	}
	inner := container.NewBorder(
		vstack(8, topRow, hairlineH()),
		nil, nil, nil,
		padded(8, 0, 0, 0, body),
	)
	return surfacePanel(colSurface, colBorder, 8, 12, 14, inner)
}

// pageShell frames a workspace view with a clean heading, subtitle, optional action bar, and padded body.
func pageShell(title, subtitle string, actions fyne.CanvasObject, body fyne.CanvasObject) fyne.CanvasObject {
	h := canvas.NewText(title, colTextPrimary)
	h.TextSize = 19
	h.TextStyle = fyne.TextStyle{Bold: true}

	sub := widget.NewLabel(subtitle)
	sub.Wrapping = fyne.TextWrapWord
	sub.Importance = widget.LowImportance

	titleBlock := vstack(0, padded(0, 0, 0, 4, h), sub)
	var headerRow fyne.CanvasObject = titleBlock
	if actions != nil {
		headerRow = container.NewBorder(nil, nil, nil, padded(0, 0, 0, 12, container.NewCenter(actions)), titleBlock)
	}

	header := vstack(8, headerRow, hairlineH())
	return padded(14, 18, 14, 18, container.NewBorder(header, nil, nil, nil, padded(12, 0, 0, 0, body)))
}

// labeledField places a compact muted label directly above a control so localized labels never crowd inputs.
func labeledField(label string, ctrl fyne.CanvasObject) fyne.CanvasObject {
	lbl := canvas.NewText(label, colTextSecondary)
	lbl.TextSize = 11.5
	return vstack(3, lbl, ctrl)
}

// captionText creates muted secondary helper text.
func captionText(text string) *canvas.Text {
	t := canvas.NewText(text, colTextSecondary)
	t.TextSize = 11.5
	return t
}

// metricCell renders a crisp broadcast-desk key/value telemetry cell.
func metricCell(label string, val *widget.Label) fyne.CanvasObject {
	lbl := canvas.NewText(label, colTextSecondary)
	lbl.TextSize = 11
	val.TextStyle = fyne.TextStyle{Bold: true}
	val.Wrapping = fyne.TextWrapWord
	return surfacePanel(colWell, colBorder, 6, 8, 10, vstack(2, lbl, val))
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
	dot.Resize(fyne.NewSize(9, 9))
	box := container.NewGridWrap(fyne.NewSize(9, 9), dot)
	return dot, container.NewCenter(box)
}

func navGroupHeader(title string) fyne.CanvasObject {
	t := canvas.NewText(title, colTextMuted)
	t.TextSize = 10.5
	t.TextStyle = fyne.TextStyle{Bold: true}
	return padded(12, 8, 4, 10, t)
}
