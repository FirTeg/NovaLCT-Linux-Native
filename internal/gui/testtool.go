package gui

import (
	"image"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/novalct-linux/novalct/internal/i18n"
)

// TestPattern identifies a pixel-accurate software LED screen test pattern.
type TestPattern string

const (
	PatGrid   TestPattern = "grid"
	PatBars   TestPattern = "bars"
	PatRed    TestPattern = "red"
	PatGreen  TestPattern = "green"
	PatBlue   TestPattern = "blue"
	PatWhite  TestPattern = "white"
	PatBlack  TestPattern = "black"
	PatGray   TestPattern = "gray"
	PatHLines TestPattern = "hlines"
	PatVLines TestPattern = "vlines"
	PatDiag   TestPattern = "diag"
	PatAging  TestPattern = "aging"
	PatCustom TestPattern = "custom"
)

var allTestPatterns = []TestPattern{
	PatGrid, PatBars, PatRed, PatGreen, PatBlue, PatWhite, PatBlack,
	PatGray, PatHLines, PatVLines, PatDiag, PatAging, PatCustom,
}

func patternLabel(p TestPattern) string {
	return i18n.T("testtool.pat." + string(p))
}

func patternIndex(p TestPattern) int {
	for i, cand := range allTestPatterns {
		if cand == p {
			return i
		}
	}
	return 0
}

// TestToolOptions configures the native Linux LED TestTool window.
type TestToolOptions struct {
	Fullscreen bool
	Pattern    string
	CabWidth   int
	CabHeight  int
	GraySteps  int
	Lang       string
}

// RunTestTool launches a standalone native Fyne v2 LED TestTool window (used by `novalct testtool`).
func RunTestTool(opts TestToolOptions) int {
	a := app.NewWithID("org.novalct.linux.testtool")
	initLanguage(a, opts.Lang)
	a.Settings().SetTheme(newStudioTheme())
	w := buildTestToolWindow(a, opts)
	w.ShowAndRun()
	return 0
}

// OpenTestToolWindow opens the LED TestTool as a secondary window inside an active Fyne GUI session.
func OpenTestToolWindow(a fyne.App, opts TestToolOptions) {
	w := buildTestToolWindow(a, opts)
	w.Show()
}

type testToolState struct {
	mu        sync.Mutex
	pattern   TestPattern
	cabW      int
	cabH      int
	graySteps int
	customR   uint8
	customG   uint8
	customB   uint8
	phase     int
	paused    bool
	hudShown  bool
	agingIdx  int
}

func normalizePattern(s string) TestPattern {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "bars", "smpte", "colorbars":
		return PatBars
	case "red", "r":
		return PatRed
	case "green", "g":
		return PatGreen
	case "blue", "b":
		return PatBlue
	case "white", "w":
		return PatWhite
	case "black", "k":
		return PatBlack
	case "gray", "grey", "ramp":
		return PatGray
	case "hlines", "hline", "h":
		return PatHLines
	case "vlines", "vline", "v":
		return PatVLines
	case "diag", "diagonal", "slash":
		return PatDiag
	case "aging", "age", "burnin":
		return PatAging
	case "custom", "rgb":
		return PatCustom
	default:
		return PatGrid
	}
}

func buildTestToolWindow(a fyne.App, opts TestToolOptions) fyne.Window {
	if opts.CabWidth <= 0 {
		opts.CabWidth = 256
	}
	if opts.CabHeight <= 0 {
		opts.CabHeight = 256
	}
	if opts.GraySteps <= 0 {
		opts.GraySteps = 32
	}

	st := &testToolState{
		pattern:   normalizePattern(opts.Pattern),
		cabW:      opts.CabWidth,
		cabH:      opts.CabHeight,
		graySteps: opts.GraySteps,
		customR:   255,
		customG:   128,
		customB:   0,
		hudShown:  !opts.Fullscreen,
	}

	w := a.NewWindow(i18n.T("testtool.title"))
	w.Resize(fyne.NewSize(1080, 680))

	raster := canvas.NewRaster(func(width, height int) image.Image {
		return st.renderImage(width, height)
	})

	patLabels := make([]string, len(allTestPatterns))
	for i, p := range allTestPatterns {
		patLabels[i] = patternLabel(p)
	}
	var patSel *widget.Select
	patSel = widget.NewSelect(patLabels, func(_ string) {
		idx := patSel.SelectedIndex()
		if idx < 0 || idx >= len(allTestPatterns) {
			return
		}
		st.mu.Lock()
		st.pattern = allTestPatterns[idx]
		st.mu.Unlock()
		raster.Refresh()
	})
	patSel.SetSelectedIndex(patternIndex(st.pattern))

	cabWEnt := widget.NewEntry()
	cabWEnt.SetText(strconv.Itoa(st.cabW))
	cabHEnt := widget.NewEntry()
	cabHEnt.SetText(strconv.Itoa(st.cabH))
	applyCab := func(_ string) {
		cw, _ := strconv.Atoi(strings.TrimSpace(cabWEnt.Text))
		ch, _ := strconv.Atoi(strings.TrimSpace(cabHEnt.Text))
		if cw >= 16 && ch >= 16 {
			st.mu.Lock()
			st.cabW = cw
			st.cabH = ch
			st.mu.Unlock()
			raster.Refresh()
		}
	}
	cabWEnt.OnChanged = applyCab
	cabHEnt.OnChanged = applyCab

	stepsSel := widget.NewSelect([]string{"8", "16", "32", "64", "256"}, func(s string) {
		if n, err := strconv.Atoi(s); err == nil {
			st.mu.Lock()
			st.graySteps = n
			st.mu.Unlock()
			raster.Refresh()
		}
	})
	stepsSel.SetSelected(strconv.Itoa(st.graySteps))

	rSlider := widget.NewSlider(0, 255)
	rSlider.Value = 255
	gSlider := widget.NewSlider(0, 255)
	gSlider.Value = 128
	bSlider := widget.NewSlider(0, 255)
	bSlider.Value = 0
	updateRGB := func(_ float64) {
		st.mu.Lock()
		st.customR = uint8(rSlider.Value)
		st.customG = uint8(gSlider.Value)
		st.customB = uint8(bSlider.Value)
		st.pattern = PatCustom
		st.mu.Unlock()
		patSel.SetSelectedIndex(patternIndex(PatCustom))
		raster.Refresh()
	}
	rSlider.OnChanged = updateRGB
	gSlider.OnChanged = updateRGB
	bSlider.OnChanged = updateRGB

	pauseBtn := widget.NewButton(i18n.T("testtool.pause"), nil)
	pauseBtn.OnTapped = func() {
		st.mu.Lock()
		st.paused = !st.paused
		p := st.paused
		st.mu.Unlock()
		if p {
			pauseBtn.SetText(i18n.T("testtool.resume"))
		} else {
			pauseBtn.SetText(i18n.T("testtool.pause"))
		}
	}

	fsBtn := widget.NewButtonWithIcon(i18n.T("testtool.fullscreen"), theme.ViewFullScreenIcon(), func() {
		w.SetFullScreen(!w.FullScreen())
	})
	fsBtn.Importance = widget.HighImportance

	controlsRow := container.NewGridWithColumns(4,
		labeledField(i18n.T("testtool.pattern"), patSel),
		labeledField(i18n.T("testtool.cab_w"), cabWEnt),
		labeledField(i18n.T("testtool.cab_h"), cabHEnt),
		labeledField(i18n.T("testtool.gray_steps"), stepsSel),
	)
	rgbRow := container.NewGridWithColumns(3,
		labeledField(i18n.T("testtool.custom_r"), rSlider),
		labeledField("G", gSlider),
		labeledField("B", bSlider),
	)
	actionRow := container.NewHBox(
		pauseBtn,
		fsBtn,
		layout.NewSpacer(),
		captionText(i18n.T("testtool.keys_hint")),
	)

	hudInner := vstack(8, controlsRow, rgbRow, actionRow)
	hudBar := container.NewVBox(
		surfacePanel(colChrome, nil, 0, 10, 14, hudInner),
		hairlineH(),
	)
	if !st.hudShown {
		hudBar.Hide()
	}

	toggleHUD := func() {
		st.mu.Lock()
		st.hudShown = !st.hudShown
		show := st.hudShown
		st.mu.Unlock()
		if show {
			hudBar.Show()
		} else {
			hudBar.Hide()
		}
	}

	stopCh := make(chan struct{})
	go func() {
		t := time.NewTicker(40 * time.Millisecond)
		defer t.Stop()
		tick := 0
		for {
			select {
			case <-stopCh:
				return
			case <-t.C:
				tick++
				st.mu.Lock()
				p := st.pattern
				paused := st.paused
				if !paused {
					if p == PatHLines || p == PatVLines || p == PatDiag {
						st.phase = (st.phase + 2) % 64
					}
					if p == PatAging && tick%50 == 0 {
						st.agingIdx = (st.agingIdx + 1) % 6
					}
				}
				st.mu.Unlock()
				if !paused && (p == PatHLines || p == PatVLines || p == PatDiag || (p == PatAging && tick%50 == 0)) {
					fyne.Do(func() { raster.Refresh() })
				}
			}
		}
	}()
	w.SetOnClosed(func() {
		close(stopCh)
	})

	selectPat := func(p TestPattern) {
		patSel.SetSelectedIndex(patternIndex(p))
	}

	w.Canvas().SetOnTypedKey(func(ev *fyne.KeyEvent) {
		switch ev.Name {
		case fyne.KeyEscape:
			if w.FullScreen() {
				w.SetFullScreen(false)
			} else {
				w.Close()
			}
		case fyne.KeyF11, fyne.KeyF:
			w.SetFullScreen(!w.FullScreen())
		case fyne.KeySpace, fyne.KeyH:
			toggleHUD()
		case fyne.KeyP:
			pauseBtn.OnTapped()
		case fyne.Key1:
			selectPat(PatGrid)
		case fyne.Key2:
			selectPat(PatBars)
		case fyne.Key3:
			selectPat(PatRed)
		case fyne.Key4:
			selectPat(PatGreen)
		case fyne.Key5:
			selectPat(PatBlue)
		case fyne.Key6:
			selectPat(PatWhite)
		case fyne.Key7:
			selectPat(PatGray)
		case fyne.Key8:
			selectPat(PatHLines)
		case fyne.Key9:
			selectPat(PatVLines)
		case fyne.Key0:
			selectPat(PatAging)
		}
	})

	w.SetContent(container.NewBorder(hudBar, nil, nil, nil, raster))
	if opts.Fullscreen {
		w.SetFullScreen(true)
	}
	return w
}

func (st *testToolState) renderImage(w, h int) image.Image {
	if w <= 0 || h <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	st.mu.Lock()
	pat := st.pattern
	cabW := st.cabW
	cabH := st.cabH
	steps := st.graySteps
	cr, cg, cb := st.customR, st.customG, st.customB
	phase := st.phase
	agingIdx := st.agingIdx
	st.mu.Unlock()

	if pat == PatAging {
		seq := []TestPattern{PatRed, PatGreen, PatBlue, PatWhite, PatGray, PatGrid}
		pat = seq[agingIdx%len(seq)]
	}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	pix := img.Pix
	stride := img.Stride

	fillSolid := func(r, g, b uint8) {
		for y := 0; y < h; y++ {
			row := y * stride
			for x := 0; x < w; x++ {
				off := row + x*4
				pix[off] = r
				pix[off+1] = g
				pix[off+2] = b
				pix[off+3] = 255
			}
		}
	}

	switch pat {
	case PatRed:
		fillSolid(255, 0, 0)
	case PatGreen:
		fillSolid(0, 255, 0)
	case PatBlue:
		fillSolid(0, 0, 255)
	case PatWhite:
		fillSolid(255, 255, 255)
	case PatBlack:
		fillSolid(0, 0, 0)
	case PatCustom:
		fillSolid(cr, cg, cb)

	case PatGray:
		if steps < 2 {
			steps = 256
		}
		for y := 0; y < h; y++ {
			row := y * stride
			for x := 0; x < w; x++ {
				step := (x * steps) / w
				if step >= steps {
					step = steps - 1
				}
				v := uint8((step * 255) / (steps - 1))
				off := row + x*4
				pix[off] = v
				pix[off+1] = v
				pix[off+2] = v
				pix[off+3] = 255
			}
		}

	case PatBars:
		bars := [][3]uint8{
			{235, 235, 235}, // White
			{235, 235, 16},  // Yellow
			{16, 235, 235},  // Cyan
			{16, 235, 16},   // Green
			{235, 16, 235},  // Magenta
			{235, 16, 16},   // Red
			{16, 16, 235},   // Blue
			{16, 16, 16},    // Black
		}
		for y := 0; y < h; y++ {
			row := y * stride
			for x := 0; x < w; x++ {
				idx := (x * len(bars)) / w
				if idx >= len(bars) {
					idx = len(bars) - 1
				}
				c := bars[idx]
				off := row + x*4
				pix[off] = c[0]
				pix[off+1] = c[1]
				pix[off+2] = c[2]
				pix[off+3] = 255
			}
		}

	case PatHLines:
		for y := 0; y < h; y++ {
			row := y * stride
			on := ((y + phase) % 16) < 2
			v := uint8(0)
			if on {
				v = 255
			}
			for x := 0; x < w; x++ {
				off := row + x*4
				pix[off], pix[off+1], pix[off+2], pix[off+3] = v, v, v, 255
			}
		}

	case PatVLines:
		for y := 0; y < h; y++ {
			row := y * stride
			for x := 0; x < w; x++ {
				v := uint8(0)
				if ((x + phase) % 16) < 2 {
					v = 255
				}
				off := row + x*4
				pix[off], pix[off+1], pix[off+2], pix[off+3] = v, v, v, 255
			}
		}

	case PatDiag:
		for y := 0; y < h; y++ {
			row := y * stride
			for x := 0; x < w; x++ {
				v := uint8(0)
				if ((x + y + phase) % 24) < 2 {
					v = 255
				}
				off := row + x*4
				pix[off], pix[off+1], pix[off+2], pix[off+3] = v, v, v, 255
			}
		}

	default: // PatGrid: cabinet alignment grid
		if cabW < 16 {
			cabW = 256
		}
		if cabH < 16 {
			cabH = 256
		}
		modW := cabW / 4
		modH := cabH / 4
		if modW < 8 {
			modW = 16
		}
		if modH < 8 {
			modH = 16
		}
		for y := 0; y < h; y++ {
			row := y * stride
			cy := y % cabH
			my := y % modH
			cabEdgeY := cy == 0 || cy == 1 || cy == cabH-1
			modEdgeY := my == 0
			for x := 0; x < w; x++ {
				cx := x % cabW
				mx := x % modW
				cabEdgeX := cx == 0 || cx == 1 || cx == cabW-1
				modEdgeX := mx == 0

				var r, g, b uint8
				if cabEdgeX || cabEdgeY {
					r, g, b = 255, 255, 255
				} else if cx == cy || cx == cabH-1-cy {
					r, g, b = 43, 138, 226
				} else if modEdgeX || modEdgeY {
					r, g, b = 70, 82, 100
				} else {
					cabIdx := (x / cabW) + (y / cabH)
					if cabIdx%2 == 0 {
						r, g, b = 12, 14, 18
					} else {
						r, g, b = 20, 24, 31
					}
				}
				off := row + x*4
				pix[off], pix[off+1], pix[off+2], pix[off+3] = r, g, b, 255
			}
		}
	}

	return img
}
