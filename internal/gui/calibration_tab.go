package gui

import (
	"context"
	"fmt"
	"image"
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/novalct-linux/novalct/internal/i18n"
	"github.com/novalct-linux/novalct/pkg/mars"
)

func (g *App) buildCalibrationColorTab() fyne.CanvasObject {
	calibStatusLbl := widget.NewLabel(i18n.T("calib.ready"))
	calibStatusLbl.Wrapping = fyne.TextWrapWord

	topSl := widget.NewSlider(0.70, 1.30)
	topSl.Step = 0.01
	topSl.Value = 1.00
	botSl := widget.NewSlider(0.70, 1.30)
	botSl.Step = 0.01
	botSl.Value = 1.00
	leftSl := widget.NewSlider(0.70, 1.30)
	leftSl.Step = 0.01
	leftSl.Value = 1.00
	rightSl := widget.NewSlider(0.70, 1.30)
	rightSl.Step = 0.01
	rightSl.Value = 1.00
	modHSl := widget.NewSlider(0.70, 1.30)
	modHSl.Step = 0.01
	modHSl.Value = 1.00
	modVSl := widget.NewSlider(0.70, 1.30)
	modVSl.Step = 0.01
	modVSl.Value = 1.00
	edgePxSel := widget.NewSelect([]string{"1 px", "2 px", "3 px", "4 px"}, nil)
	edgePxSel.SetSelectedIndex(1)

	seamValLbl := widget.NewLabel(i18n.Tf("calib.seam_vals", 1.0, 1.0, 1.0, 1.0, 1.0, 1.0))
	seamValLbl.TextStyle = fyne.TextStyle{Bold: true}
	seamValLbl.Wrapping = fyne.TextWrapWord

	seamHeatmap := canvas.NewRaster(func(w, h int) image.Image {
		if w <= 0 || h <= 0 {
			return image.NewRGBA(image.Rect(0, 0, 1, 1))
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		pix := img.Pix
		stride := img.Stride

		gainToRGB := func(gain float64) (uint8, uint8, uint8) {
			delta := gain - 1.0
			if math.Abs(delta) < 0.005 {
				return 30, 35, 46
			}
			t := math.Min(1.0, math.Abs(delta)/0.30)
			if delta > 0 {
				return uint8(30 + t*205), uint8(35 + t*130), uint8(46 - t*16)
			}
			return uint8(30 - t*10), uint8(35 + t*120), uint8(46 + t*190)
		}

		edgeBands := max(1, edgePxSel.SelectedIndex()+1)
		bandW := max(4, (w*edgeBands)/32)
		bandH := max(4, (h*edgeBands)/32)

		for y := 0; y < h; y++ {
			row := y * stride
			for x := 0; x < w; x++ {
				gVal := 1.0
				if y < bandH {
					gVal *= topSl.Value
				}
				if y >= h-bandH {
					gVal *= botSl.Value
				}
				if x < bandW {
					gVal *= leftSl.Value
				}
				if x >= w-bandW {
					gVal *= rightSl.Value
				}
				for m := 1; m < 4; m++ {
					sy := (h * m) / 4
					sx := (w * m) / 4
					if absInt(y-sy) <= bandH/2 {
						gVal *= modHSl.Value
					}
					if absInt(x-sx) <= bandW/2 {
						gVal *= modVSl.Value
					}
				}
				r, gr, b := gainToRGB(gVal)
				// Subtle 4x4 module grid guides so the cabinet structure is readable at neutral 1.00.
				isGuide := false
				for m := 1; m < 4; m++ {
					if y == (h*m)/4 || x == (w*m)/4 {
						isGuide = true
						break
					}
				}
				if isGuide && math.Abs(gVal-1.0) < 0.005 {
					r, gr, b = 52, 60, 76
				}
				if x == 0 || y == 0 || x == w-1 || y == h-1 {
					r, gr, b = colBorder.R, colBorder.G, colBorder.B
				}
				off := row + x*4
				pix[off], pix[off+1], pix[off+2], pix[off+3] = r, gr, b, 255
			}
		}
		return img
	})
	seamHeatmap.SetMinSize(fyne.NewSize(230, 190))

	updateSeamUI := func() {
		seamValLbl.SetText(i18n.Tf("calib.seam_vals",
			topSl.Value, botSl.Value, leftSl.Value, rightSl.Value, modHSl.Value, modVSl.Value))
		seamHeatmap.Refresh()
	}
	for _, sl := range []*widget.Slider{topSl, botSl, leftSl, rightSl, modHSl, modVSl} {
		sl.OnChanged = func(_ float64) { updateSeamUI() }
	}
	edgePxSel.OnChanged = func(_ string) { updateSeamUI() }

	setModeBtn := func(label string, m mars.CalibrationMode) *widget.Button {
		return widget.NewButton(label, func() {
			go func() {
				c := g.requireClient()
				if c == nil {
					return
				}
				port, card := g.selectedPortCard()
				if err := c.SetCalibrationMode(context.Background(), 0, port, card, m); err != nil {
					fyne.Do(func() { dialog.ShowError(err, g.win) })
					return
				}
				fyne.Do(func() { calibStatusLbl.SetText(i18n.Tf("calib.mode_active", m.String())) })
			}()
		})
	}

	uploadSeam := func(saveTarget string) {
		edgePx := max(1, edgePxSel.SelectedIndex()+1)
		sc := mars.SeamConfig{
			CabinetWidth:  64,
			CabinetHeight: 64,
			ModuleWidth:   16,
			ModuleHeight:  16,
			EdgeWidthPx:   edgePx,
			TopGain:       topSl.Value,
			BottomGain:    botSl.Value,
			LeftGain:      leftSl.Value,
			RightGain:     rightSl.Value,
			ModHorizGain:  modHSl.Value,
			ModVertGain:   modVSl.Value,
			FeatherEdges:  true,
		}
		cm := mars.NewUniformCalibrationMap(sc.CabinetWidth, sc.CabinetHeight, mars.CalibSeamOnly)
		mars.ApplySeamCorrection(cm, sc)
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			n, err := c.UploadCalibrationMap(context.Background(), 0, port, card, cm, saveTarget, nil)
			if err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			fyne.Do(func() {
				calibStatusLbl.SetText(i18n.Tf("calib.uploaded_seam", n, saveTarget))
			})
		}()
	}

	importCSVBtn := widget.NewButtonWithIcon(i18n.T("calib.import_csv"), theme.FolderOpenIcon(), func() {
		fd := dialog.NewFileOpen(func(rc fyne.URIReadCloser, err error) {
			if err != nil || rc == nil {
				return
			}
			p := rc.URI().Path()
			_ = rc.Close()
			cm, err := mars.LoadCalibrationCSV(p)
			if err != nil {
				dialog.ShowError(err, g.win)
				return
			}
			go func() {
				c := g.requireClient()
				if c == nil {
					return
				}
				port, card := g.selectedPortCard()
				n, err := c.UploadCalibrationMap(context.Background(), 0, port, card, cm, "spi", nil)
				if err != nil {
					fyne.Do(func() { dialog.ShowError(err, g.win) })
					return
				}
				fyne.Do(func() {
					calibStatusLbl.SetText(i18n.Tf("calib.uploaded_csv", cm.Width, cm.Height, cm.Mode, n))
				})
			}()
		}, g.win)
		fd.SetFilter(storage.NewExtensionFileFilter([]string{".csv"}))
		fd.Show()
	})

	reloadSPIBtn := widget.NewButton(i18n.T("calib.reload_spi"), func() {
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			if err := c.ReloadCalibrationFlash(context.Background(), 0, port, card, false); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			fyne.Do(func() { calibStatusLbl.SetText(i18n.T("calib.reloaded")) })
		}()
	})

	eraseSeamBtn := widget.NewButton(i18n.T("calib.erase_seam"), func() {
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			if err := c.EraseCalibrationFlash(context.Background(), 0, port, card, "seam"); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			fyne.Do(func() { calibStatusLbl.SetText(i18n.T("calib.erased")) })
		}()
	})
	eraseSeamBtn.Importance = widget.DangerImportance

	uploadSPIBtn := widget.NewButtonWithIcon(i18n.T("calib.upload_spi"), theme.DocumentSaveIcon(), func() { uploadSeam("spi") })
	uploadSPIBtn.Importance = widget.HighImportance

	modeRow := container.NewGridWithColumns(5,
		setModeBtn(i18n.T("calib.mode_off"), mars.CalibOff),
		setModeBtn(i18n.T("calib.mode_lum"), mars.CalibLuminance),
		setModeBtn(i18n.T("calib.mode_chroma"), mars.CalibChromaticity),
		setModeBtn(i18n.T("calib.mode_full"), mars.CalibFull),
		setModeBtn(i18n.T("calib.mode_seam"), mars.CalibSeamOnly),
	)

	seamControls := padded(0, 0, 0, 12, vstack(8,
		seamValLbl,
		container.NewGridWithColumns(2,
			labeledField(i18n.T("calib.top_edge"), topSl),
			labeledField(i18n.T("calib.bot_edge"), botSl),
			labeledField(i18n.T("calib.left_edge"), leftSl),
			labeledField(i18n.T("calib.right_edge"), rightSl),
			labeledField(i18n.T("calib.mod_h"), modHSl),
			labeledField(i18n.T("calib.mod_v"), modVSl),
		),
		container.NewHBox(
			withMinWidth(100, edgePxSel),
			widget.NewButton(i18n.T("calib.reset_1"), func() {
				for _, sl := range []*widget.Slider{topSl, botSl, leftSl, rightSl, modHSl, modVSl} {
					sl.SetValue(1.0)
				}
				updateSeamUI()
			}),
			layout.NewSpacer(),
			widget.NewButton(i18n.T("calib.upload_ram"), func() { uploadSeam("") }),
			uploadSPIBtn,
		),
	))

	heatmapBox := vstack(6, seamHeatmap, captionText(i18n.T("calib.heatmap_legend")))

	calibSection := sectionPanel(i18n.T("calib.seam_sec"), vstack(10,
		calibStatusLbl,
		labeledField(i18n.T("calib.mode_label"), modeRow),
		container.NewHBox(importCSVBtn, reloadSPIBtn, eraseSeamBtn),
		hairlineH(),
		container.NewBorder(nil, nil, heatmapBox, nil, seamControls),
	))

	// 3x3 Color Gamut Management
	srcGamutKeys := []string{"srgb", "p3", "rec2020", "adobe", "custom"}
	srcGamutSel := widget.NewSelect([]string{
		"sRGB / Rec.709",
		"DCI-P3",
		"Rec.2020",
		"Adobe RGB",
		i18n.T("calib.gamut_custom"),
	}, nil)
	srcGamutSel.SetSelectedIndex(0)

	dstGamutKeys := []string{"native", "srgb", "p3"}
	dstGamutSel := widget.NewSelect([]string{
		i18n.T("calib.gamut_native"),
		"sRGB / Rec.709",
		"DCI-P3",
	}, nil)
	dstGamutSel.SetSelectedIndex(0)

	satSl := widget.NewSlider(0.2, 1.8)
	satSl.Step = 0.05
	satSl.Value = 1.0
	tempSl := widget.NewSlider(2800, 10000)
	tempSl.Step = 100
	tempSl.Value = 6500
	colorParamLbl := widget.NewLabel(i18n.Tf("calib.color_params", 1.0, 6500.0))
	colorParamLbl.TextStyle = fyne.TextStyle{Bold: true}

	matrixOut := monoEntry(4, "")

	var customICCGamut *mars.GamutPrimaries
	computeCurrentMatrix := func() mars.ColorMatrix3x3 {
		srcIdx := max(0, srcGamutSel.SelectedIndex())
		srcKey := "srgb"
		if srcIdx < len(srcGamutKeys) {
			srcKey = srcGamutKeys[srcIdx]
		}
		src := mars.StandardGamuts["srgb"]
		if srcKey == "custom" {
			if customICCGamut != nil {
				src = *customICCGamut
			}
		} else if gVal, ok := mars.StandardGamuts[srcKey]; ok {
			src = gVal
		}

		dstIdx := max(0, dstGamutSel.SelectedIndex())
		dstKey := "native"
		if dstIdx < len(dstGamutKeys) {
			dstKey = dstGamutKeys[dstIdx]
		}
		dst := mars.StandardGamuts["native"]
		if gVal, ok := mars.StandardGamuts[dstKey]; ok {
			dst = gVal
		}

		m, err := mars.ComputeGamutMatrix(src, dst)
		if err != nil {
			m = mars.IdentityColorMatrix()
		}
		return mars.ApplySaturationAndTemp(m, satSl.Value, tempSl.Value)
	}

	refreshMatrixText := func() {
		colorParamLbl.SetText(i18n.Tf("calib.color_params", satSl.Value, tempSl.Value))
		m := computeCurrentMatrix()
		matrixOut.SetText(fmt.Sprintf(
			"3×3 Linear LED Gamut Matrix (Q12 -> 0x02000063):\n"+
				"  R_out = [ %+8.4f  %+8.4f  %+8.4f ]\n"+
				"  G_out = [ %+8.4f  %+8.4f  %+8.4f ]\n"+
				"  B_out = [ %+8.4f  %+8.4f  %+8.4f ]",
			m[0][0], m[0][1], m[0][2],
			m[1][0], m[1][1], m[1][2],
			m[2][0], m[2][1], m[2][2],
		))
	}
	satSl.OnChanged = func(_ float64) { refreshMatrixText() }
	tempSl.OnChanged = func(_ float64) { refreshMatrixText() }
	srcGamutSel.OnChanged = func(_ string) { refreshMatrixText() }
	dstGamutSel.OnChanged = func(_ string) { refreshMatrixText() }
	refreshMatrixText()

	loadICCBtn := widget.NewButtonWithIcon(i18n.T("calib.load_icc"), theme.FolderOpenIcon(), func() {
		fd := dialog.NewFileOpen(func(rc fyne.URIReadCloser, err error) {
			if err != nil || rc == nil {
				return
			}
			p := rc.URI().Path()
			_ = rc.Close()
			prof, err := mars.LoadICCProfile(p)
			if err != nil {
				dialog.ShowError(err, g.win)
				return
			}
			customICCGamut = &prof.Primaries
			srcGamutSel.SetSelectedIndex(4)
			refreshMatrixText()
		}, g.win)
		fd.SetFilter(storage.NewExtensionFileFilter([]string{".icc", ".icm"}))
		fd.Show()
	})

	loadCubeBtn := widget.NewButtonWithIcon(i18n.T("calib.load_cube"), theme.ColorPaletteIcon(), func() {
		fd := dialog.NewFileOpen(func(rc fyne.URIReadCloser, err error) {
			if err != nil || rc == nil {
				return
			}
			p := rc.URI().Path()
			_ = rc.Close()
			cube, err := mars.LoadCubeLUT(p)
			if err != nil {
				dialog.ShowError(err, g.win)
				return
			}
			mat, gam, magic := cube.BakeToHardware(2.8)
			go func() {
				c := g.requireClient()
				if c == nil {
					return
				}
				port, card := g.selectedPortCard()
				ctx := context.Background()
				if err := c.WriteColorMatrix(ctx, 0, port, card, mat, true, false); err != nil {
					fyne.Do(func() { dialog.ShowError(err, g.win) })
					return
				}
				if err := c.WriteGammaLUT(ctx, 0, port, card, gam, false); err != nil {
					fyne.Do(func() { dialog.ShowError(err, g.win) })
					return
				}
				if err := c.WriteReg(ctx, 0, mars.DeviceScanner, port, card, mars.RegScannerMagicGrayLut, magic); err != nil {
					fyne.Do(func() { dialog.ShowError(err, g.win) })
					return
				}
				if err := c.SaveScannerParams(ctx, 0, port, card); err != nil {
					fyne.Do(func() { dialog.ShowError(err, g.win) })
					return
				}
				fyne.Do(func() {
					dialog.ShowInformation(i18n.T("calib.cube_ok_t"), i18n.Tf("calib.cube_ok_m", cube.Title, cube.Size3D), g.win)
				})
			}()
		}, g.win)
		fd.SetFilter(storage.NewExtensionFileFilter([]string{".cube"}))
		fd.Show()
	})

	applyMatrixBtn := widget.NewButtonWithIcon(i18n.T("calib.apply_matrix"), theme.ConfirmIcon(), func() {
		m := computeCurrentMatrix()
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			if err := c.WriteColorMatrix(context.Background(), 0, port, card, m, true, true); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			fyne.Do(func() {
				dialog.ShowInformation(i18n.T("calib.matrix_ok_t"), i18n.T("calib.matrix_ok_m"), g.win)
			})
		}()
	})
	applyMatrixBtn.Importance = widget.HighImportance

	resetMatrixBtn := widget.NewButton(i18n.T("calib.reset_matrix"), func() {
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			if err := c.WriteColorMatrix(context.Background(), 0, port, card, mars.IdentityColorMatrix(), false, true); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
			}
		}()
	})

	colorSection := sectionPanel(i18n.T("calib.color_sec"), vstack(10,
		container.NewGridWithColumns(2,
			labeledField(i18n.T("calib.src_space"), srcGamutSel),
			labeledField(i18n.T("calib.dst_space"), dstGamutSel),
		),
		colorParamLbl,
		container.NewGridWithColumns(2,
			labeledField(i18n.T("calib.saturation"), satSl),
			labeledField(i18n.T("calib.color_temp"), tempSl),
		),
		matrixOut,
		container.NewHBox(loadICCBtn, loadCubeBtn, layout.NewSpacer(), resetMatrixBtn, applyMatrixBtn),
	))

	// Demura / Low-Gray Uniformity
	demuraBoostSl := widget.NewSlider(0.70, 1.50)
	demuraBoostSl.Step = 0.05
	demuraBoostSl.Value = 1.05
	demuraCompSl := widget.NewSlider(0, 32)
	demuraCompSl.Step = 1
	demuraCompSl.Value = 4
	demuraEnChk := widget.NewCheck(i18n.T("calib.demura_enable"), nil)
	demuraEnChk.SetChecked(true)
	demuraStatusLbl := widget.NewLabel(i18n.Tf("calib.demura_status", 1.05, 4))
	demuraStatusLbl.TextStyle = fyne.TextStyle{Bold: true}
	demuraStatusLbl.Wrapping = fyne.TextWrapWord

	updateDemuraLbl := func(_ float64) {
		demuraStatusLbl.SetText(i18n.Tf("calib.demura_status", demuraBoostSl.Value, int(demuraCompSl.Value)))
	}
	demuraBoostSl.OnChanged = updateDemuraLbl
	demuraCompSl.OnChanged = updateDemuraLbl

	applyDemuraBtn := widget.NewButtonWithIcon(i18n.T("calib.demura_apply"), theme.UploadIcon(), func() {
		cfg := mars.DefaultDemuraConfig()
		cfg.Enabled = demuraEnChk.Checked
		cfg.LowGrayBoost = demuraBoostSl.Value
		cfg.LowGrayCompensation = byte(demuraCompSl.Value)
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			if err := c.WriteDemuraCalibration(context.Background(), 0, port, card, cfg, nil, true); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			fyne.Do(func() {
				demuraStatusLbl.SetText(i18n.Tf("calib.demura_applied", cfg.Enabled, cfg.LowGrayBoost, cfg.LowGrayCompensation))
			})
		}()
	})
	applyDemuraBtn.Importance = widget.HighImportance

	demuraSection := sectionPanel(i18n.T("calib.demura_sec"), vstack(10,
		demuraStatusLbl,
		container.NewGridWithColumns(2,
			labeledField(i18n.T("calib.demura_boost"), demuraBoostSl),
			labeledField(i18n.T("calib.demura_comp"), demuraCompSl),
		),
		container.NewHBox(demuraEnChk, layout.NewSpacer(), applyDemuraBtn),
	))

	return pageShell(
		i18n.T("calib.title"),
		i18n.T("calib.subtitle"),
		nil,
		container.NewVScroll(vstack(14, calibSection, colorSection, demuraSection)),
	)
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
