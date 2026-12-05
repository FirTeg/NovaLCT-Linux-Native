package gui

import (
	"context"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/novalct-linux/novalct/internal/i18n"
	"github.com/novalct-linux/novalct/pkg/chiplib"
	"github.com/novalct-linux/novalct/pkg/mars"
)

func (g *App) buildChipLibTab() fyne.CanvasObject {
	if g.chips == nil {
		g.chips = chiplib.LoadDefault()
	}
	filtered := g.chips.List()
	var selectedChip *chiplib.ChipProfile

	searchEnt := widget.NewEntry()
	searchEnt.SetPlaceHolder(i18n.T("chip.search_ph"))

	chipDetail := monoEntry(10, "")
	chipDetail.SetText(i18n.Tf("chip.details_empty", g.chips.Count()))

	rGainSl := widget.NewSlider(0, 63)
	rGainSl.Value = 32
	gGainSl := widget.NewSlider(0, 63)
	gGainSl.Value = 32
	bGainSl := widget.NewSlider(0, 63)
	bGainSl.Value = 32
	gainLbl := widget.NewLabel(i18n.Tf("chip.gain_steps_fmt", 32, 32, 32))
	gainLbl.TextStyle = fyne.TextStyle{Bold: true}
	gainOut := monoEntry(4, "")

	updateGainLbl := func(_ float64) {
		gainLbl.SetText(i18n.Tf("chip.gain_steps_fmt", int(rGainSl.Value), int(gGainSl.Value), int(bGainSl.Value)))
	}
	rGainSl.OnChanged = updateGainLbl
	gGainSl.OnChanged = updateGainLbl
	bGainSl.OnChanged = updateGainLbl

	showChip := func(p *chiplib.ChipProfile) {
		selectedChip = p
		if p == nil {
			return
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "Driver IC : %s (ID %s, Version %d, Dialect: %s)\n", p.Name, p.IDHex, p.Version, p.Dialect)
		fmt.Fprintf(&sb, "Source JS : %s\n", p.SourceFile)
		fmt.Fprintf(&sb, "Hardware  : Channels=%d | MaxScan=1/%d | PWM=%v | DoubleLock=%v | CurrentGain=%v\n",
			p.BaseProp.ChannelCnt, p.BaseProp.MaxScanCnt, p.BaseProp.IsPWMChip, p.BaseProp.IsDoubleLock, p.BaseProp.IsSupportCurrentGain)
		fmt.Fprintf(&sb, "Registers : RegGroupCnt=%d | CfgRegNum=%d | RegCfgMode=%d | Bytes/Group=%d\n",
			p.BaseProp.RegGroupCnt, p.BaseProp.CfgRegNum, p.BaseProp.RegCfgMode, p.BaseProp.OneGroupRegisterBytes)
		fmt.Fprintf(&sb, "XBit      : Width=%d | Mode=%d | GrayDepth=%d | HighValid=%d\n",
			p.XBitData.XBitWidth, p.XBitData.XBitMode, p.XBitData.XBitGrayDepth, p.XBitData.XBitHighValidEn)
		fmt.Fprintf(&sb, "JS Hooks  : %s\n", strings.Join(p.Functions, ", "))
		if len(p.GainInfo.Steps) > 0 {
			sb.WriteString(fmt.Sprintf("\nCurrent Gain Curve (%d steps, %d..%d):\n", len(p.GainInfo.Steps), p.GainInfo.Min, p.GainInfo.Max))
			stepStride := max(1, len(p.GainInfo.Steps)/8)
			for i := 0; i < len(p.GainInfo.Steps); i += stepStride {
				st := p.GainInfo.Steps[i]
				fmt.Fprintf(&sb, "  Step %3d -> %6.2f%%\n", st.Step, st.Percent)
			}
			last := p.GainInfo.Steps[len(p.GainInfo.Steps)-1]
			fmt.Fprintf(&sb, "  Step %3d -> %6.2f%%\n", last.Step, last.Percent)
			if p.GainInfo.Max > 0 {
				rGainSl.Max = float64(p.GainInfo.Max)
				gGainSl.Max = float64(p.GainInfo.Max)
				bGainSl.Max = float64(p.GainInfo.Max)
			}
		}
		chipDetail.SetText(sb.String())
	}

	chipList := widget.NewList(
		func() int { return len(filtered) },
		func() fyne.CanvasObject {
			l := widget.NewLabel("ICND2153P (0x0102)")
			l.Truncation = fyne.TextTruncateEllipsis
			return l
		},
		func(id widget.ListItemID, obj fyne.CanvasObject) {
			if id < len(filtered) {
				c := filtered[id]
				obj.(*widget.Label).SetText(fmt.Sprintf("%-16s  %s  (1/%d)", c.Name, c.IDHex, c.BaseProp.MaxScanCnt))
			}
		},
	)
	chipList.OnSelected = func(id widget.ListItemID) {
		if id >= 0 && id < len(filtered) {
			showChip(filtered[id])
		}
	}

	searchEnt.OnChanged = func(q string) {
		filtered = g.chips.Search(q)
		chipList.Refresh()
	}

	execGainBtn := widget.NewButtonWithIcon(i18n.T("chip.exec_gain"), theme.MediaPlayIcon(), func() {
		if selectedChip == nil {
			gainOut.SetText(i18n.T("chip.select_first"))
			return
		}
		groups, raw, err := g.chips.UpdateRegisterByGain(selectedChip.Name, int(rGainSl.Value), int(gGainSl.Value), int(bGainSl.Value), nil)
		if err != nil {
			gainOut.SetText("JS Error: " + err.Error())
			return
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "goja JS OK (%s):\n", selectedChip.Name)
		for i, grp := range groups {
			if i >= 6 {
				fmt.Fprintf(&sb, "  ... (%d total groups)\n", len(groups))
				break
			}
			fmt.Fprintf(&sb, "  Reg[%d]: R=0x%04X  G=0x%04X  B=0x%04X\n", i, grp.R, grp.G, grp.B)
		}
		if len(raw) > 0 {
			n := min(24, len(raw))
			fmt.Fprintf(&sb, "Payload (%d B): % X ...", len(raw), raw[:n])
		}
		gainOut.SetText(sb.String())
	})
	execGainBtn.Importance = widget.HighImportance

	nrfFiles := chiplib.DiscoverNRFFiles()
	nrfOpts := make([]string, len(nrfFiles))
	nrfByLabel := make(map[string]string, len(nrfFiles))
	for i, f := range nrfFiles {
		lbl := strings.TrimSuffix(filepath.Base(f), ".nrf")
		nrfOpts[i] = lbl
		nrfByLabel[lbl] = f
	}
	nrfPathEnt := widget.NewEntry()
	nrfPathEnt.SetPlaceHolder(i18n.T("chip.nrf_path_ph"))
	nrfOut := monoEntry(6, "")

	var loadedNRF *chiplib.NRFProfile
	inspectNRF := func(path string) {
		path = strings.TrimSpace(path)
		if path == "" {
			return
		}
		prof, err := chiplib.LoadNRF(path)
		if err != nil {
			nrfOut.SetText("NRF Parse Error: " + err.Error())
			loadedNRF = nil
			return
		}
		loadedNRF = prof
		scan := 0
		if len(prof.LampBoards) > 0 {
			scan = prof.LampBoards[0].ScanCount
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "NRF Profile : %s (Version %d)\n", prof.Name, prof.Version)
		fmt.Fprintf(&sb, "Cabinet     : %dx%d px (%dx%d modules) | PhysGrp=%d LogicGrp=%d | Scan=1/%d\n",
			prof.Width, prof.Height, prof.ModuleCols, prof.ModuleRows,
			prof.PhysicalDataGroupCount, prof.LogicalDataGroupCount, scan)
		fmt.Fprintf(&sb, "Timing      : GrayDepth=%dbit | RefNumPerVs=%d | DCLK=%d | GCLK=%d | MinOE=%d | MaxGamma=%d\n",
			prof.CapabilityParam.GrayDepth, prof.CapabilityParam.RefNumPerVs,
			prof.CapabilityParam.DclkUnitCycle, prof.CapabilityParam.GclkRate,
			prof.CapabilityParam.MinOE, prof.CapabilityParam.MaxGamma)
		fmt.Fprintf(&sb, "IC Regs     : %d RGB triplets", len(prof.RegValueGroups))
		if len(prof.RegValueGroups) > 0 {
			g0 := prof.RegValueGroups[0]
			fmt.Fprintf(&sb, " (Group0: R=0x%04X G=0x%04X B=0x%04X)", g0.R, g0.G, g0.B)
		}
		nrfOut.SetText(sb.String())
	}

	nrfSel := widget.NewSelect(nrfOpts, func(lbl string) {
		if p, ok := nrfByLabel[lbl]; ok {
			nrfPathEnt.SetText(p)
			inspectNRF(p)
		}
	})
	nrfSel.PlaceHolder = i18n.Tf("chip.nrf_sel_ph", len(nrfOpts))

	browseNRFBtn := widget.NewButtonWithIcon(i18n.T("chip.browse_nrf"), theme.FolderOpenIcon(), func() {
		fd := dialog.NewFileOpen(func(rc fyne.URIReadCloser, err error) {
			if err != nil || rc == nil {
				return
			}
			p := rc.URI().Path()
			_ = rc.Close()
			nrfPathEnt.SetText(p)
			inspectNRF(p)
		}, g.win)
		fd.SetFilter(storage.NewExtensionFileFilter([]string{".nrf"}))
		fd.Show()
	})

	applyNRF := func(save bool) {
		if loadedNRF == nil {
			inspectNRF(nrfPathEnt.Text)
		}
		if loadedNRF == nil {
			dialog.ShowError(fmt.Errorf("%s", i18n.T("chip.nrf_need")), g.win)
			return
		}
		prof := loadedNRF
		var chipID byte = 0x22
		if selectedChip != nil {
			chipID = byte(selectedChip.ID & 0xFF)
		}
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			rc := prof.ToReceivingCardConfig(chipID)
			if err := c.SendReceivingCardConfig(context.Background(), 0, port, card, rc, save); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			g.refreshAll()
			fyne.Do(func() {
				dialog.ShowInformation(
					i18n.T("chip.nrf_applied_t"),
					i18n.Tf("chip.nrf_applied_m", prof.Name, rc.CabinetWidth, rc.CabinetHeight, rc.ScanType, rc.GrayDepth, save),
					g.win,
				)
			})
		}()
	}

	applyNRFSaveBtn := widget.NewButtonWithIcon(i18n.T("chip.apply_nrf_save"), theme.DocumentSaveIcon(), func() { applyNRF(true) })
	applyNRFSaveBtn.Importance = widget.HighImportance

	leftPane := surfacePanel(colSurface, colBorder, 8, 10, 10,
		container.NewBorder(padded(0, 0, 8, 0, searchEnt), nil, nil, nil, chipList),
	)
	rightPane := container.NewVScroll(padded(0, 0, 0, 10, vstack(14,
		sectionPanel(i18n.T("chip.details_sec"), chipDetail),
		sectionPanel(i18n.T("chip.gain_sec"), vstack(8,
			gainLbl,
			container.NewGridWithColumns(3,
				labeledField("R", rGainSl),
				labeledField("G", gGainSl),
				labeledField("B", bGainSl),
			),
			container.NewHBox(execGainBtn),
			gainOut,
		)),
		sectionPanel(i18n.T("chip.nrf_sec"), vstack(8,
			container.NewGridWithColumns(2, nrfSel, container.NewBorder(nil, nil, nil, browseNRFBtn, nrfPathEnt)),
			nrfOut,
			container.NewHBox(
				widget.NewButtonWithIcon(i18n.T("chip.apply_nrf"), theme.UploadIcon(), func() { applyNRF(false) }),
				applyNRFSaveBtn,
			),
		)),
	)))

	split := container.NewHSplit(leftPane, rightPane)
	split.Offset = 0.30
	return pageShell(i18n.T("chip.title"), i18n.T("chip.subtitle"), nil, split)
}

func (g *App) buildSmartSetGammaTab() fyne.CanvasObject {
	modWEnt := widget.NewEntry()
	modWEnt.SetText("64")
	modHEnt := widget.NewEntry()
	modHEnt.SetText("64")
	colsEnt := widget.NewEntry()
	colsEnt.SetText("4")
	rowsEnt := widget.NewEntry()
	rowsEnt.SetText("4")
	grpEnt := widget.NewEntry()
	grpEnt.SetText("2")
	litEnt := widget.NewEntry()
	litEnt.SetText("2")
	scanEnt := widget.NewEntry()
	scanEnt.SetText("16")

	rgbSel := widget.NewSelect([]string{"RGB", "RBG", "GRB", "GBR", "BRG", "BGR"}, nil)
	rgbSel.SetSelectedIndex(0)
	oePolSel := widget.NewSelect([]string{i18n.T("rcfgx.oe_high"), i18n.T("rcfgx.oe_low")}, nil)
	oePolSel.SetSelectedIndex(0)
	decSel := widget.NewSelect([]string{
		i18n.T("smart.dec_static"),
		i18n.T("smart.dec_138"),
		i18n.T("smart.dec_595"),
		i18n.T("smart.dec_5958"),
	}, nil)
	decSel.SetSelectedIndex(1)
	snakeChk := widget.NewCheck(i18n.T("smart.serpentine"), nil)
	snakeChk.SetChecked(true)

	ssStatusLbl := widget.NewLabel(i18n.T("smart.ready"))
	ssStatusLbl.Wrapping = fyne.TextWrapWord

	deriveScanBtn := widget.NewButton(i18n.T("smart.derive_scan"), func() {
		mh, _ := strconv.Atoi(strings.TrimSpace(modHEnt.Text))
		gr, _ := strconv.Atoi(strings.TrimSpace(grpEnt.Text))
		lr, _ := strconv.Atoi(strings.TrimSpace(litEnt.Text))
		sc := mars.DeriveScanRatio(mh, gr, lr)
		scanEnt.SetText(fmt.Sprintf("%d", sc))
		ssStatusLbl.SetText(i18n.Tf("smart.derived_fmt", sc, mh, gr, lr))
	})

	enterProbeBtn := widget.NewButton(i18n.T("smart.enter_probe"), func() {
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			if err := c.EnterSmartSetMode(context.Background(), 0, port, card); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			fyne.Do(func() { ssStatusLbl.SetText(i18n.T("smart.probe_active")) })
		}()
	})

	exitProbeBtn := widget.NewButton(i18n.T("smart.exit_probe"), func() {
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			_ = c.ExitSmartSetMode(context.Background(), 0, port, card)
			_ = c.SetTestMode(context.Background(), 0, port, card, mars.TestModeNormal)
			fyne.Do(func() { ssStatusLbl.SetText(i18n.T("smart.probe_exited")) })
		}()
	})

	probeColorRow := container.NewGridWithColumns(5,
		widget.NewButton(i18n.T("control.pat.red"), func() { go g.setTestMode(mars.TestModeRed) }),
		widget.NewButton(i18n.T("control.pat.green"), func() { go g.setTestMode(mars.TestModeGreen) }),
		widget.NewButton(i18n.T("control.pat.blue"), func() { go g.setTestMode(mars.TestModeBlue) }),
		widget.NewButton(i18n.T("control.pat.hline"), func() { go g.setTestMode(mars.TestModeHorizonLine) }),
		widget.NewButton(i18n.T("control.pat.off"), func() { go g.setTestMode(mars.TestModeNormal) }),
	)

	gammaMasterSl := widget.NewSlider(1.0, 4.0)
	gammaMasterSl.Step = 0.1
	gammaMasterSl.Value = 2.8
	gammaRSl := widget.NewSlider(1.0, 4.0)
	gammaRSl.Step = 0.1
	gammaRSl.Value = 2.8
	gammaGSl := widget.NewSlider(1.0, 4.0)
	gammaGSl.Step = 0.1
	gammaGSl.Value = 2.8
	gammaBSl := widget.NewSlider(1.0, 4.0)
	gammaBSl.Step = 0.1
	gammaBSl.Value = 2.8
	lowGraySl := widget.NewSlider(0, 16)
	lowGraySl.Step = 1
	lowGraySl.Value = 2

	grayDepthSel := widget.NewSelect([]string{"10", "12", "14", "15", "16"}, nil)
	grayDepthSel.SetSelected("14")
	minOESl := widget.NewSlider(8, 128)
	minOESl.Step = 2
	minOESl.Value = 24
	lightRatioSl := widget.NewSlider(0.3, 1.0)
	lightRatioSl.Step = 0.02
	lightRatioSl.Value = 0.92
	extOEChk := widget.NewCheck(i18n.T("smart.ext_oe"), nil)

	curveInfoLbl := widget.NewLabel(i18n.Tf("smart.curve_fmt", 2.8, 2.8, 2.8, 2.8, 2, "14", 24, 0.92))
	curveInfoLbl.TextStyle = fyne.TextStyle{Bold: true}
	curveInfoLbl.Wrapping = fyne.TextWrapWord

	currentGammaParams := func() mars.GammaCurveParams {
		return mars.GammaCurveParams{
			Gamma:           gammaMasterSl.Value,
			MaxOutput:       65535,
			LowGrayOffset:   int(lowGraySl.Value),
			PerChannelGamma: [3]float64{gammaRSl.Value, gammaGSl.Value, gammaBSl.Value},
			PerChannelGain:  [3]float64{1.0, 1.0, 1.0},
		}
	}
	currentOEParams := func() mars.OEParams {
		gd, _ := strconv.Atoi(grayDepthSel.Selected)
		sc, _ := strconv.Atoi(strings.TrimSpace(scanEnt.Text))
		if sc <= 0 {
			sc = 16
		}
		return mars.OEParams{
			GrayDepth:      gd,
			RefNumPerVs:    64,
			ScanRatio:      sc,
			MinOEWidth:     uint16(minOESl.Value),
			LightTimeRatio: lightRatioSl.Value,
			HighValid:      true,
			Extended1024:   extOEChk.Checked,
		}
	}

	curvePlot := canvas.NewRaster(func(w, h int) image.Image {
		if w <= 0 || h <= 0 {
			return image.NewRGBA(image.Rect(0, 0, 1, 1))
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		pix := img.Pix
		stride := img.Stride

		setPx := func(x, y int, r, g, b uint8) {
			if x < 0 || x >= w || y < 0 || y >= h {
				return
			}
			off := y*stride + x*4
			pix[off], pix[off+1], pix[off+2], pix[off+3] = r, g, b, 255
		}

		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if x == 0 || y == 0 || x == w-1 || y == h-1 {
					setPx(x, y, colBorder.R, colBorder.G, colBorder.B)
				} else if x%32 == 0 || y%32 == 0 {
					setPx(x, y, 24, 28, 36)
				} else {
					setPx(x, y, colWell.R, colWell.G, colWell.B)
				}
			}
		}

		splitX := (w * 6) / 10
		for y := 1; y < h-1; y++ {
			setPx(splitX, y, colBorder.R, colBorder.G, colBorder.B)
		}

		_, curves := mars.GenerateGammaLUT16(currentGammaParams())
		plotW := splitX - 16
		plotH := h - 16
		if plotW > 8 && plotH > 8 {
			for x := 0; x < plotW; x++ {
				y := h - 8 - (x*plotH)/plotW
				setPx(8+x, y, 52, 60, 74)
			}
			colors := [3][3]uint8{{224, 79, 95}, {46, 189, 118}, {43, 138, 226}}
			for ch := 0; ch < 3; ch++ {
				c := colors[ch]
				for x := 0; x < plotW; x++ {
					idx := (x * 255) / (plotW - 1)
					val := curves[ch][idx]
					y := h - 8 - int(math.Round(float64(val)/65535.0*float64(plotH-1)))
					setPx(8+x, y, c[0], c[1], c[2])
					setPx(8+x, y-1, c[0], c[1], c[2])
				}
			}
		}

		_, pulses := mars.GenerateOETable(currentOEParams())
		bars := min(16, len(pulses))
		oeW := w - splitX - 18
		if oeW > bars*2 && plotH > 8 && bars > 0 {
			maxP := uint16(1)
			for i := 0; i < bars; i++ {
				if pulses[i] > maxP {
					maxP = pulses[i]
				}
			}
			barW := oeW / bars
			for i := 0; i < bars; i++ {
				bh := int(math.Round(float64(pulses[i]) / float64(maxP) * float64(plotH-4)))
				x0 := splitX + 10 + i*barW + 2
				x1 := max(x0+1, x0+barW-4)
				for x := x0; x < x1; x++ {
					for y := h - 8 - bh; y < h-8; y++ {
						setPx(x, y, colWarning.R, colWarning.G, colWarning.B)
					}
				}
			}
		}
		return img
	})
	curvePlot.SetMinSize(fyne.NewSize(520, 200))

	refreshPlot := func() {
		curveInfoLbl.SetText(i18n.Tf("smart.curve_fmt",
			gammaMasterSl.Value, gammaRSl.Value, gammaGSl.Value, gammaBSl.Value, int(lowGraySl.Value),
			grayDepthSel.Selected, int(minOESl.Value), lightRatioSl.Value))
		curvePlot.Refresh()
	}

	gammaMasterSl.OnChanged = func(v float64) {
		gammaRSl.SetValue(v)
		gammaGSl.SetValue(v)
		gammaBSl.SetValue(v)
		refreshPlot()
	}
	gammaRSl.OnChanged = func(_ float64) { refreshPlot() }
	gammaGSl.OnChanged = func(_ float64) { refreshPlot() }
	gammaBSl.OnChanged = func(_ float64) { refreshPlot() }
	lowGraySl.OnChanged = func(_ float64) { refreshPlot() }
	minOESl.OnChanged = func(_ float64) { refreshPlot() }
	lightRatioSl.OnChanged = func(_ float64) { refreshPlot() }
	grayDepthSel.OnChanged = func(_ string) { refreshPlot() }

	applySmartSet := func(save bool) {
		mw, _ := strconv.Atoi(strings.TrimSpace(modWEnt.Text))
		mh, _ := strconv.Atoi(strings.TrimSpace(modHEnt.Text))
		cc, _ := strconv.Atoi(strings.TrimSpace(colsEnt.Text))
		cr, _ := strconv.Atoi(strings.TrimSpace(rowsEnt.Text))
		gr, _ := strconv.Atoi(strings.TrimSpace(grpEnt.Text))
		sc, _ := strconv.Atoi(strings.TrimSpace(scanEnt.Text))
		gd, _ := strconv.Atoi(grayDepthSel.Selected)
		oePol := byte(0)
		if oePolSel.SelectedIndex() == 1 {
			oePol = 1
		}
		dec := byte(max(0, decSel.SelectedIndex()))

		cfg := mars.DefaultSmartSettingConfig()
		cfg.ModuleWidth = byte(mw)
		cfg.ModuleHeight = byte(mh)
		cfg.CabinetCols = byte(cc)
		cfg.CabinetRows = byte(cr)
		cfg.ModuleGroups = byte(gr)
		cfg.ScanRatio = byte(sc)
		cfg.OEPolarity = oePol
		cfg.DecodeType = dec
		cfg.RGBOrder = rgbSel.Selected
		cfg.SerpentineRouting = snakeChk.Checked
		cfg.GrayDepth = byte(gd)
		cfg.Gamma = gammaMasterSl.Value
		cfg.MinOEWidth = uint16(minOESl.Value)

		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			rc, err := c.ApplySmartSetting(context.Background(), 0, port, card, cfg, save)
			if err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			g.refreshAll()
			fyne.Do(func() {
				ssStatusLbl.SetText(i18n.Tf("smart.applied_fmt",
					rc.CabinetWidth, rc.CabinetHeight, rc.CabinetCols, rc.CabinetRows, rc.ScanType, cfg.RGBOrder, rc.Gamma, save))
			})
		}()
	}

	writeGammaBtn := widget.NewButtonWithIcon(i18n.T("smart.write_gamma"), theme.UploadIcon(), func() {
		lut, _ := mars.GenerateGammaLUT16(currentGammaParams())
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			if err := c.WriteGammaLUT(context.Background(), 0, port, card, lut, true); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			fyne.Do(func() {
				dialog.ShowInformation(i18n.T("smart.gamma_ok_t"), i18n.T("smart.gamma_ok_m"), g.win)
			})
		}()
	})
	writeGammaBtn.Importance = widget.HighImportance

	writeOEBtn := widget.NewButtonWithIcon(i18n.T("smart.write_oe"), theme.UploadIcon(), func() {
		p := currentOEParams()
		raw, _ := mars.GenerateOETable(p)
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			if err := c.WriteOETable(context.Background(), 0, port, card, raw, p.Extended1024, true); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			fyne.Do(func() {
				dialog.ShowInformation(i18n.T("smart.oe_ok_t"), i18n.Tf("smart.oe_ok_m", len(raw)), g.win)
			})
		}()
	})

	applySaveSSBtn := widget.NewButtonWithIcon(i18n.T("smart.apply_save"), theme.DocumentSaveIcon(), func() { applySmartSet(true) })
	applySaveSSBtn.Importance = widget.HighImportance

	ssSection := sectionPanel(i18n.T("smart.wizard_sec"), vstack(10,
		ssStatusLbl,
		container.NewGridWithColumns(4,
			labeledField(i18n.T("smart.mod_w"), modWEnt),
			labeledField(i18n.T("smart.mod_h"), modHEnt),
			labeledField(i18n.T("smart.mod_cols"), colsEnt),
			labeledField(i18n.T("smart.mod_rows"), rowsEnt),
		),
		container.NewGridWithColumns(4,
			labeledField(i18n.T("smart.groups_mod"), grpEnt),
			labeledField(i18n.T("smart.lit_rows"), litEnt),
			labeledField(i18n.T("smart.scan_ratio"), scanEnt),
			padded(16, 0, 0, 0, deriveScanBtn),
		),
		container.NewGridWithColumns(3,
			labeledField(i18n.T("smart.rgb_order"), rgbSel),
			labeledField(i18n.T("smart.oe_pol"), oePolSel),
			labeledField(i18n.T("smart.decoder"), decSel),
		),
		container.NewHBox(snakeChk, layout.NewSpacer(), enterProbeBtn, exitProbeBtn),
		labeledField(i18n.T("smart.visual_check"), probeColorRow),
		container.NewHBox(
			widget.NewButtonWithIcon(i18n.T("smart.apply"), theme.ConfirmIcon(), func() { applySmartSet(false) }),
			applySaveSSBtn,
		),
	))

	gammaOESection := sectionPanel(i18n.T("smart.gamma_sec"), vstack(10,
		curveInfoLbl,
		curvePlot,
		captionText(i18n.T("smart.plot_legend")),
		container.NewGridWithColumns(2,
			labeledField(i18n.T("smart.master_gamma"), gammaMasterSl),
			labeledField(i18n.T("smart.low_gray"), lowGraySl),
		),
		container.NewGridWithColumns(3,
			labeledField(i18n.T("smart.r_gamma"), gammaRSl),
			labeledField(i18n.T("smart.g_gamma"), gammaGSl),
			labeledField(i18n.T("smart.b_gamma"), gammaBSl),
		),
		container.NewGridWithColumns(3,
			labeledField(i18n.T("smart.gray_bits"), grayDepthSel),
			labeledField(i18n.T("smart.min_oe"), minOESl),
			labeledField(i18n.T("smart.light_ratio"), lightRatioSl),
		),
		container.NewHBox(extOEChk, layout.NewSpacer(), writeGammaBtn, writeOEBtn),
	))

	return pageShell(
		i18n.T("smart.title"),
		i18n.T("smart.subtitle"),
		nil,
		container.NewVScroll(vstack(14, ssSection, gammaOESection)),
	)
}
