package gui

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/novalct-linux/novalct/internal/i18n"
	"github.com/novalct-linux/novalct/pkg/mars"
)

func (g *App) buildScreenConfigTab() fyne.CanvasObject {
	g.mu.Lock()
	if g.topo == nil {
		g.topo = mars.GenerateRegularTopology(0, 2, 2, 256, 256, 2, mars.RouteTopLeftHorizSnake)
	}
	g.mu.Unlock()

	g.topoSummaryLbl = widget.NewLabel("")
	g.topoSummaryLbl.Wrapping = fyne.TextWrapWord

	cabPortEnt := widget.NewEntry()
	cabCardEnt := widget.NewEntry()
	cabXEnt := widget.NewEntry()
	cabYEnt := widget.NewEntry()
	cabWEnt := widget.NewEntry()
	cabHEnt := widget.NewEntry()
	cabSelLbl := widget.NewLabel(i18n.T("screen.sel_none"))
	cabSelLbl.TextStyle = fyne.TextStyle{Bold: true}

	loadSelectedToForm := func(idx int) {
		g.mu.Lock()
		t := g.topo
		g.mu.Unlock()
		if t == nil || idx < 0 || idx >= len(t.Cabinets) {
			cabSelLbl.SetText(i18n.T("screen.sel_none"))
			return
		}
		c := t.Cabinets[idx]
		cabSelLbl.SetText(i18n.Tf("screen.sel_fmt", idx, c.PortAddr, c.ScanBoardAddr))
		cabPortEnt.SetText(fmt.Sprintf("%d", c.PortAddr))
		cabCardEnt.SetText(fmt.Sprintf("%d", c.ScanBoardAddr))
		cabXEnt.SetText(fmt.Sprintf("%d", c.X))
		cabYEnt.SetText(fmt.Sprintf("%d", c.Y))
		cabWEnt.SetText(fmt.Sprintf("%d", c.Width))
		cabHEnt.SetText(fmt.Sprintf("%d", c.Height))
	}

	g.topoCanvas = NewTopologyCanvas(func(idx int) {
		loadSelectedToForm(idx)
	})
	g.topoCanvas.SetTopology(g.topo, 0)
	loadSelectedToForm(0)

	rowsEnt := widget.NewEntry()
	rowsEnt.SetText("2")
	colsEnt := widget.NewEntry()
	colsEnt.SetText("2")
	wEnt := widget.NewEntry()
	wEnt.SetText("256")
	hEnt := widget.NewEntry()
	hEnt.SetText("256")
	portsEnt := widget.NewEntry()
	portsEnt.SetText("2")

	patOpts := make([]string, len(mars.AllRoutePatterns))
	for i, p := range mars.AllRoutePatterns {
		patOpts[i] = string(p)
	}
	patSel := widget.NewSelect(patOpts, nil)
	patSel.SetSelected(string(mars.RouteTopLeftHorizSnake))

	g.devSlaveChk = widget.NewCheck(i18n.T("screen.sender_slave"), func(v bool) {
		g.mu.Lock()
		if g.topo != nil {
			g.topo.DeviceSlave = v
		}
		g.mu.Unlock()
	})
	g.portSlaveBox = container.NewHBox()

	syncTopoUI := func(selIdx int) {
		g.mu.Lock()
		t := g.topo
		g.mu.Unlock()
		if t == nil {
			return
		}
		t.RecomputePortAreas()
		g.topoCanvas.SetTopology(t, selIdx)
		g.devSlaveChk.SetChecked(t.DeviceSlave)

		g.portSlaveBox.Objects = nil
		var parts []string
		w, h := t.TotalBounds()
		parts = append(parts, i18n.Tf("screen.wall_summary", w, h))
		for i := range t.Ports {
			pa := t.Ports[i]
			pIdx := i
			chk := widget.NewCheck(i18n.Tf("screen.port_slave_fmt", pa.PortAddr), func(v bool) {
				g.mu.Lock()
				if g.topo != nil && pIdx < len(g.topo.Ports) {
					g.topo.Ports[pIdx].IsSlave = v
				}
				g.mu.Unlock()
			})
			chk.SetChecked(pa.IsSlave)
			g.portSlaveBox.Add(chk)
			if pa.Enabled {
				parts = append(parts, fmt.Sprintf("P%d: %dx%d@(%d,%d) [%d]", pa.PortAddr, pa.Width, pa.Height, pa.OffsetX, pa.OffsetY, pa.CardCount))
			}
		}
		g.portSlaveBox.Refresh()
		g.topoSummaryLbl.SetText(strings.Join(parts, "  ·  "))
		if selIdx >= 0 && selIdx < len(t.Cabinets) {
			loadSelectedToForm(selIdx)
		} else {
			loadSelectedToForm(-1)
		}
	}
	g.syncTopoUI = syncTopoUI
	syncTopoUI(0)

	genBtn := widget.NewButtonWithIcon(i18n.T("screen.generate"), theme.GridIcon(), func() {
		r, _ := strconv.Atoi(strings.TrimSpace(rowsEnt.Text))
		c, _ := strconv.Atoi(strings.TrimSpace(colsEnt.Text))
		cw, _ := strconv.Atoi(strings.TrimSpace(wEnt.Text))
		ch, _ := strconv.Atoi(strings.TrimSpace(hEnt.Text))
		np, _ := strconv.Atoi(strings.TrimSpace(portsEnt.Text))
		if r < 1 || c < 1 || cw < 16 || ch < 16 || np < 1 {
			dialog.ShowError(fmt.Errorf("%s", i18n.T("screen.invalid_grid")), g.win)
			return
		}
		nt := mars.GenerateRegularTopology(0, r, c, uint16(cw), uint16(ch), np, mars.RoutePattern(patSel.Selected))
		g.mu.Lock()
		g.topo = nt
		g.mu.Unlock()
		syncTopoUI(0)
	})
	genBtn.Importance = widget.HighImportance

	updateCabBtn := widget.NewButton(i18n.T("screen.apply_cab"), func() {
		idx := g.topoCanvas.SelectedIndex()
		g.mu.Lock()
		t := g.topo
		if t != nil && idx >= 0 && idx < len(t.Cabinets) {
			p, _ := strconv.Atoi(strings.TrimSpace(cabPortEnt.Text))
			cd, _ := strconv.Atoi(strings.TrimSpace(cabCardEnt.Text))
			x, _ := strconv.Atoi(strings.TrimSpace(cabXEnt.Text))
			y, _ := strconv.Atoi(strings.TrimSpace(cabYEnt.Text))
			w, _ := strconv.Atoi(strings.TrimSpace(cabWEnt.Text))
			h, _ := strconv.Atoi(strings.TrimSpace(cabHEnt.Text))
			t.Cabinets[idx].PortAddr = byte(p)
			t.Cabinets[idx].ScanBoardAddr = uint16(cd)
			t.Cabinets[idx].X = uint16(x)
			t.Cabinets[idx].Y = uint16(y)
			if w > 0 {
				t.Cabinets[idx].Width = uint16(w)
			}
			if h > 0 {
				t.Cabinets[idx].Height = uint16(h)
			}
		}
		g.mu.Unlock()
		syncTopoUI(idx)
	})
	updateCabBtn.Importance = widget.HighImportance

	addCabBtn := widget.NewButton(i18n.T("screen.add_cab"), func() {
		g.mu.Lock()
		if g.topo == nil {
			g.topo = &mars.ScreenTopology{PortCount: 2}
		}
		var nextX uint16
		var nextCard uint16
		for _, c := range g.topo.Cabinets {
			if c.PortAddr == 0 {
				if c.ScanBoardAddr+1 > nextCard {
					nextCard = c.ScanBoardAddr + 1
				}
				if c.X+c.Width > nextX {
					nextX = c.X + c.Width
				}
			}
		}
		g.topo.Cabinets = append(g.topo.Cabinets, mars.CabinetNode{
			PortAddr: 0, ScanBoardAddr: nextCard, X: nextX, Y: 0, Width: 256, Height: 256,
		})
		newIdx := len(g.topo.Cabinets) - 1
		g.mu.Unlock()
		syncTopoUI(newIdx)
	})

	delCabBtn := widget.NewButton(i18n.T("screen.del_cab"), func() {
		idx := g.topoCanvas.SelectedIndex()
		g.mu.Lock()
		if g.topo != nil && idx >= 0 && idx < len(g.topo.Cabinets) {
			g.topo.Cabinets = append(g.topo.Cabinets[:idx], g.topo.Cabinets[idx+1:]...)
			if idx >= len(g.topo.Cabinets) {
				idx = len(g.topo.Cabinets) - 1
			}
		}
		g.mu.Unlock()
		syncTopoUI(idx)
	})
	delCabBtn.Importance = widget.DangerImportance

	readHWBtn := widget.NewButtonWithIcon(i18n.T("screen.read_hw"), theme.DownloadIcon(), func() {
		go g.readTopologyFromHW()
	})
	sendHWBtn := widget.NewButtonWithIcon(i18n.T("screen.send_hw"), theme.UploadIcon(), func() {
		go g.sendTopologyToHW(false)
	})
	sendHWBtn.Importance = widget.HighImportance
	sendSaveBtn := widget.NewButtonWithIcon(i18n.T("screen.send_save"), theme.DocumentSaveIcon(), func() {
		go g.sendTopologyToHW(true)
	})
	loadScrBtn := widget.NewButtonWithIcon(i18n.T("screen.load_scr"), theme.FolderOpenIcon(), func() {
		dialog.NewFileOpen(func(uc fyne.URIReadCloser, err error) {
			if err != nil || uc == nil {
				return
			}
			p := uc.URI().Path()
			_ = uc.Close()
			t, err := mars.LoadTopologyFile(p)
			if err != nil {
				dialog.ShowError(err, g.win)
				return
			}
			g.mu.Lock()
			g.topo = t
			g.mu.Unlock()
			syncTopoUI(0)
		}, g.win).Show()
	})
	saveScrBtn := widget.NewButtonWithIcon(i18n.T("screen.save_scr"), theme.DocumentSaveIcon(), func() {
		dialog.NewFileSave(func(uc fyne.URIWriteCloser, err error) {
			if err != nil || uc == nil {
				return
			}
			p := uc.URI().Path()
			_ = uc.Close()
			g.mu.Lock()
			t := g.topo
			g.mu.Unlock()
			if err := mars.SaveTopologyFile(p, t); err != nil {
				dialog.ShowError(err, g.win)
				return
			}
			dialog.ShowInformation(i18n.T("common.saved_title"), i18n.Tf("screen.saved_scr", p), g.win)
		}, g.win).Show()
	})

	toolbar := container.NewHBox(readHWBtn, sendHWBtn, sendSaveBtn, hairlineV(), loadScrBtn, saveScrBtn)

	leftPanel := container.NewVScroll(padded(0, 8, 0, 0, vstack(12,
		sectionPanel(i18n.T("screen.autogen"), vstack(8,
			container.NewGridWithColumns(2,
				labeledField(i18n.T("screen.rows"), rowsEnt),
				labeledField(i18n.T("screen.cols"), colsEnt),
				labeledField(i18n.T("screen.cab_w"), wEnt),
				labeledField(i18n.T("screen.cab_h"), hEnt),
			),
			labeledField(i18n.T("screen.ports"), portsEnt),
			labeledField(i18n.T("screen.route"), patSel),
			genBtn,
		)),
		sectionPanel(i18n.T("screen.selected"), vstack(8,
			cabSelLbl,
			container.NewGridWithColumns(2,
				labeledField(i18n.T("common.port"), cabPortEnt),
				labeledField(i18n.T("common.card"), cabCardEnt),
				labeledField("X", cabXEnt),
				labeledField("Y", cabYEnt),
				labeledField(i18n.T("common.width"), cabWEnt),
				labeledField(i18n.T("common.height"), cabHEnt),
			),
			container.NewGridWithColumns(3, updateCabBtn, addCabBtn, delCabBtn),
		)),
		sectionPanel(i18n.T("screen.redundancy"), vstack(6,
			g.devSlaveChk,
			container.NewHScroll(g.portSlaveBox),
		)),
	)))

	rightPanel := container.NewBorder(nil, padded(8, 0, 0, 0, g.topoSummaryLbl), nil, nil, g.topoCanvas)
	split := container.NewHSplit(leftPanel, padded(0, 0, 0, 8, rightPanel))
	split.Offset = 0.34

	body := container.NewBorder(padded(0, 0, 10, 0, toolbar), nil, nil, nil, split)
	return pageShell(i18n.T("screen.title"), i18n.T("screen.subtitle"), nil, body)
}

func (g *App) readTopologyFromHW() {
	c := g.requireClient()
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	t, err := c.ReadScreenTopology(ctx, 0)
	if err != nil {
		fyne.Do(func() { dialog.ShowError(err, g.win) })
		return
	}
	g.mu.Lock()
	g.topo = t
	g.mu.Unlock()
	fyne.Do(func() {
		if g.syncTopoUI != nil {
			g.syncTopoUI(0)
		}
	})
}

func (g *App) sendTopologyToHW(save bool) {
	c := g.requireClient()
	if c == nil {
		return
	}
	g.mu.Lock()
	t := g.topo
	g.mu.Unlock()
	if t == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := c.SendScreenTopology(ctx, t, save); err != nil {
		fyne.Do(func() { dialog.ShowError(err, g.win) })
		return
	}
	fyne.Do(func() {
		msg := i18n.Tf("screen.sent_msg", len(t.Cabinets), len(t.Ports))
		if save {
			msg += i18n.T("screen.sent_flash")
		}
		dialog.ShowInformation(i18n.T("screen.sent_title"), msg, g.win)
	})
	g.refreshAll()
}

func (g *App) buildRcfgxEditorTab() fyne.CanvasObject {
	g.mu.Lock()
	if g.rcfgxCfg == nil {
		g.rcfgxCfg = &mars.ReceivingCardConfig{
			CabinetWidth:     256,
			CabinetHeight:    256,
			ModuleWidth:      64,
			ModuleHeight:     64,
			CabinetCols:      4,
			CabinetRows:      4,
			ScanType:         16,
			PhysDataGroups:   16,
			LogicDataGroups:  16,
			GrayDepth:        14,
			RefNumPerVs:      64,
			Gamma:            2.8,
			GlobalBrightness: 255,
			RedBrightness:    255,
			GreenBrightness:  255,
			BlueBrightness:   255,
			VRedBrightness:   255,
		}
	}
	initCfg := g.rcfgxCfg
	g.mu.Unlock()

	g.rcfgxOutput = monoEntry(8, i18n.T("rcfgx.placeholder"))

	wEnt := widget.NewEntry()
	hEnt := widget.NewEntry()
	mwEnt := widget.NewEntry()
	mhEnt := widget.NewEntry()
	colsEnt := widget.NewEntry()
	rowsEnt := widget.NewEntry()
	chipEnt := widget.NewEntry()
	scanEnt := widget.NewEntry()
	oeSel := widget.NewSelect([]string{i18n.T("rcfgx.oe_high"), i18n.T("rcfgx.oe_low")}, nil)
	decEnt := widget.NewEntry()
	pGrpEnt := widget.NewEntry()
	lGrpEnt := widget.NewEntry()
	grayEnt := widget.NewEntry()
	refEnt := widget.NewEntry()
	gamEnt := widget.NewEntry()
	briEnt := widget.NewEntry()

	loadCfgToFields := func(cfg *mars.ReceivingCardConfig) {
		wEnt.SetText(fmt.Sprintf("%d", cfg.CabinetWidth))
		hEnt.SetText(fmt.Sprintf("%d", cfg.CabinetHeight))
		mwEnt.SetText(fmt.Sprintf("%d", cfg.ModuleWidth))
		mhEnt.SetText(fmt.Sprintf("%d", cfg.ModuleHeight))
		colsEnt.SetText(fmt.Sprintf("%d", cfg.CabinetCols))
		rowsEnt.SetText(fmt.Sprintf("%d", cfg.CabinetRows))
		chipEnt.SetText(fmt.Sprintf("0x%02X", cfg.ChipType))
		scanEnt.SetText(fmt.Sprintf("%d", cfg.ScanType))
		if cfg.OEPolarity == 1 {
			oeSel.SetSelectedIndex(1)
		} else {
			oeSel.SetSelectedIndex(0)
		}
		decEnt.SetText(fmt.Sprintf("%d", cfg.DecodeType))
		pGrpEnt.SetText(fmt.Sprintf("%d", cfg.PhysDataGroups))
		lGrpEnt.SetText(fmt.Sprintf("%d", cfg.LogicDataGroups))
		grayEnt.SetText(fmt.Sprintf("%d", cfg.GrayDepth))
		refEnt.SetText(fmt.Sprintf("%d", cfg.RefNumPerVs))
		gamEnt.SetText(fmt.Sprintf("%.1f", cfg.Gamma))
		briEnt.SetText(fmt.Sprintf("%d", cfg.GlobalBrightness))
	}
	loadCfgToFields(initCfg)

	readFieldsToCfg := func() *mars.ReceivingCardConfig {
		g.mu.Lock()
		cfg := g.rcfgxCfg
		if cfg == nil {
			cfg = &mars.ReceivingCardConfig{}
			g.rcfgxCfg = cfg
		}
		g.mu.Unlock()

		if v, err := strconv.Atoi(strings.TrimSpace(wEnt.Text)); err == nil {
			cfg.CabinetWidth = uint16(v)
		}
		if v, err := strconv.Atoi(strings.TrimSpace(hEnt.Text)); err == nil {
			cfg.CabinetHeight = uint16(v)
		}
		if v, err := strconv.Atoi(strings.TrimSpace(mwEnt.Text)); err == nil {
			cfg.ModuleWidth = byte(v)
		}
		if v, err := strconv.Atoi(strings.TrimSpace(mhEnt.Text)); err == nil {
			cfg.ModuleHeight = byte(v)
		}
		if v, err := strconv.Atoi(strings.TrimSpace(colsEnt.Text)); err == nil {
			cfg.CabinetCols = byte(v)
		}
		if v, err := strconv.Atoi(strings.TrimSpace(rowsEnt.Text)); err == nil {
			cfg.CabinetRows = byte(v)
		}
		if v, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(chipEnt.Text)), "0x"), 16, 8); err == nil {
			cfg.ChipType = byte(v)
		}
		if v, err := strconv.Atoi(strings.TrimSpace(scanEnt.Text)); err == nil {
			cfg.ScanType = byte(v)
		}
		if oeSel.SelectedIndex() == 1 {
			cfg.OEPolarity = 1
		} else {
			cfg.OEPolarity = 0
		}
		if v, err := strconv.Atoi(strings.TrimSpace(decEnt.Text)); err == nil {
			cfg.DecodeType = byte(v)
		}
		if v, err := strconv.Atoi(strings.TrimSpace(pGrpEnt.Text)); err == nil {
			cfg.PhysDataGroups = byte(v)
		}
		if v, err := strconv.Atoi(strings.TrimSpace(lGrpEnt.Text)); err == nil {
			cfg.LogicDataGroups = byte(v)
		}
		if v, err := strconv.Atoi(strings.TrimSpace(grayEnt.Text)); err == nil {
			cfg.GrayDepth = byte(v)
		}
		if v, err := strconv.Atoi(strings.TrimSpace(refEnt.Text)); err == nil {
			cfg.RefNumPerVs = uint16(v)
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(gamEnt.Text), 64); err == nil && v >= 1.0 && v <= 4.0 {
			cfg.Gamma = v
		}
		if v, err := strconv.Atoi(strings.TrimSpace(briEnt.Text)); err == nil {
			cfg.GlobalBrightness = byte(v)
		}
		cfg.BuildParamBlock512()
		return cfg
	}

	readbackBtn := widget.NewButtonWithIcon(i18n.T("rcfgx.readback"), theme.DownloadIcon(), func() {
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			if port == mars.BroadcastPortAddr {
				port = 0
			}
			if card == mars.BroadcastScannerAddr {
				card = 0
			}
			cfg, err := c.ReadReceivingCardConfig(context.Background(), 0, port, card)
			if err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			g.mu.Lock()
			g.rcfgxCfg = cfg
			g.mu.Unlock()
			fyne.Do(func() {
				loadCfgToFields(cfg)
				g.rcfgxOutput.SetText(fmt.Sprintf(
					"Readback OK from Port %d / Card %d (%s, ModelID 0x%04X)\nParamBlock: %d bytes | GammaLUT: %d bytes\nCabinet: %dx%d px (%dx%d modules of %dx%d)\nScan: 1/%d | Groups: %d/%d | Gray: %d-bit | Ref: %d | Gamma: %.1f",
					port, card, cfg.ModelName, cfg.ModelID, len(cfg.ParamBlock512), len(cfg.GammaTable),
					cfg.CabinetWidth, cfg.CabinetHeight, cfg.CabinetCols, cfg.CabinetRows, cfg.ModuleWidth, cfg.ModuleHeight,
					cfg.ScanType, cfg.PhysDataGroups, cfg.LogicDataGroups, cfg.GrayDepth, cfg.RefNumPerVs, cfg.Gamma,
				))
			})
		}()
	})

	openBtn := widget.NewButtonWithIcon(i18n.T("rcfgx.open"), theme.FolderOpenIcon(), func() {
		dialog.NewFileOpen(func(uc fyne.URIReadCloser, err error) {
			if err != nil || uc == nil {
				return
			}
			path := uc.URI().Path()
			_ = uc.Close()
			cfg, sum, err := mars.LoadRcfgxForSend(path)
			if err != nil {
				dialog.ShowError(err, g.win)
				return
			}
			g.mu.Lock()
			g.rcfgxCfg = cfg
			g.mu.Unlock()
			loadCfgToFields(cfg)

			var sb strings.Builder
			fmt.Fprintf(&sb, "Loaded: %s (ZIP=%v, ParamBlock=%dB, GammaLUT=%dB)\n", sum.FilePath, sum.IsZip, len(cfg.ParamBlock512), len(cfg.GammaTable))
			if len(sum.Entries) > 0 {
				fmt.Fprintf(&sb, "\nArchive Entries (%d):\n", len(sum.Entries))
				for _, e := range sum.Entries {
					fmt.Fprintf(&sb, "  - %-40s %d B\n", e.Name, e.Size)
				}
			}
			if len(sum.Properties) > 0 {
				fmt.Fprintf(&sb, "\nXML Properties (%d):\n", len(sum.Properties))
				keys := make([]string, 0, len(sum.Properties))
				for k := range sum.Properties {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					fmt.Fprintf(&sb, "  %-28s = %s\n", k, sum.Properties[k])
				}
			}
			g.rcfgxOutput.SetText(sb.String())
		}, g.win).Show()
	})

	sendRcfgx := func(save bool) {
		cfg := readFieldsToCfg()
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			port, card := g.selectedPortCard()
			if err := c.SendReceivingCardConfig(context.Background(), 0, port, card, cfg, save); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			fyne.Do(func() {
				msg := i18n.Tf("rcfgx.sent_msg", cfg.CabinetWidth, cfg.CabinetHeight, cfg.ScanType, cfg.Gamma)
				if save {
					msg += i18n.T("rcfgx.sent_flash")
				}
				dialog.ShowInformation(i18n.T("rcfgx.sent_title"), msg, g.win)
			})
			g.refreshAll()
		}()
	}

	sendBtn := widget.NewButtonWithIcon(i18n.T("rcfgx.send"), theme.UploadIcon(), func() { sendRcfgx(false) })
	sendBtn.Importance = widget.HighImportance
	sendSaveBtn := widget.NewButtonWithIcon(i18n.T("rcfgx.send_save"), theme.DocumentSaveIcon(), func() { sendRcfgx(true) })

	exportBtn := widget.NewButtonWithIcon(i18n.T("rcfgx.export"), theme.DocumentCreateIcon(), func() {
		cfg := readFieldsToCfg()
		dialog.NewFileSave(func(uc fyne.URIWriteCloser, err error) {
			if err != nil || uc == nil {
				return
			}
			p := uc.URI().Path()
			_ = uc.Close()
			if err := mars.ExportRcfgx(p, cfg); err != nil {
				dialog.ShowError(err, g.win)
				return
			}
			dialog.ShowInformation(i18n.T("common.saved_title"), i18n.Tf("rcfgx.exported", p), g.win)
		}, g.win).Show()
	})

	toolbar := container.NewHBox(readbackBtn, openBtn, hairlineV(), sendBtn, sendSaveBtn, exportBtn)

	paramGrid := container.NewGridWithColumns(4,
		labeledField(i18n.T("rcfgx.cab_w"), wEnt),
		labeledField(i18n.T("rcfgx.cab_h"), hEnt),
		labeledField(i18n.T("rcfgx.mod_w"), mwEnt),
		labeledField(i18n.T("rcfgx.mod_h"), mhEnt),
		labeledField(i18n.T("rcfgx.mod_cols"), colsEnt),
		labeledField(i18n.T("rcfgx.mod_rows"), rowsEnt),
		labeledField(i18n.T("rcfgx.chip_hex"), chipEnt),
		labeledField(i18n.T("rcfgx.scan"), scanEnt),
		labeledField(i18n.T("rcfgx.oe_pol"), oeSel),
		labeledField(i18n.T("rcfgx.decode"), decEnt),
		labeledField(i18n.T("rcfgx.phys_grp"), pGrpEnt),
		labeledField(i18n.T("rcfgx.logic_grp"), lGrpEnt),
		labeledField(i18n.T("rcfgx.gray_bit"), grayEnt),
		labeledField(i18n.T("rcfgx.ref_vs"), refEnt),
		labeledField(i18n.T("rcfgx.gamma"), gamEnt),
		labeledField(i18n.T("rcfgx.bright"), briEnt),
	)

	top := vstack(12,
		toolbar,
		sectionPanel(i18n.T("rcfgx.params"), paramGrid),
	)
	body := container.NewBorder(
		padded(0, 0, 12, 0, top),
		nil, nil, nil,
		sectionPanelFill(i18n.T("rcfgx.details"), nil, g.rcfgxOutput),
	)
	return pageShell(i18n.T("rcfgx.title"), i18n.T("rcfgx.subtitle"), nil, body)
}

func (g *App) buildDVIEdidTab() fyne.CanvasObject {
	dviSigLbl := widget.NewLabel(i18n.T("dvi.sig_not_read"))
	dviSigLbl.TextStyle = fyne.TextStyle{Bold: true}

	dviWEnt := widget.NewEntry()
	dviWEnt.SetText("1920")
	dviHEnt := widget.NewEntry()
	dviHEnt.SetText("1080")
	dviXEnt := widget.NewEntry()
	dviXEnt.SetText("0")
	dviYEnt := widget.NewEntry()
	dviYEnt.SetText("0")

	srcSel := widget.NewSelect([]string{i18n.T("dvi.src_dvi"), i18n.T("dvi.src_hdmi"), i18n.T("dvi.src_dp")}, nil)
	srcSel.SetSelectedIndex(0)
	mirSel := widget.NewSelect([]string{i18n.T("dvi.mir_0"), i18n.T("dvi.mir_90"), i18n.T("dvi.mir_180"), i18n.T("dvi.mir_270")}, nil)
	mirSel.SetSelectedIndex(0)
	en18Chk := widget.NewCheck(i18n.T("dvi.enable_18bit"), nil)

	readDVIBtn := widget.NewButtonWithIcon(i18n.T("dvi.read"), theme.DownloadIcon(), func() {
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			cfg, err := c.ReadDVIConfig(context.Background(), 0)
			if err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			fyne.Do(func() {
				sig := i18n.T("common.no_signal")
				if cfg.DVISignal {
					sig = i18n.Tf("common.signal_active", cfg.Width, cfg.Height, cfg.FieldRateHz)
				}
				dviSigLbl.SetText(i18n.Tf("dvi.sig_fmt", sig))
				dviWEnt.SetText(fmt.Sprintf("%d", cfg.Width))
				dviHEnt.SetText(fmt.Sprintf("%d", cfg.Height))
				dviXEnt.SetText(fmt.Sprintf("%d", cfg.OffsetX))
				dviYEnt.SetText(fmt.Sprintf("%d", cfg.OffsetY))
				if int(cfg.VideoSource) < len(srcSel.Options) {
					srcSel.SetSelectedIndex(int(cfg.VideoSource))
				}
				if int(cfg.MirrorDisplay) < len(mirSel.Options) {
					mirSel.SetSelectedIndex(int(cfg.MirrorDisplay))
				}
				en18Chk.SetChecked(cfg.Enable18Bit)
			})
		}()
	})

	applyDVI := func(save bool) {
		w, _ := strconv.Atoi(strings.TrimSpace(dviWEnt.Text))
		h, _ := strconv.Atoi(strings.TrimSpace(dviHEnt.Text))
		ox, _ := strconv.Atoi(strings.TrimSpace(dviXEnt.Text))
		oy, _ := strconv.Atoi(strings.TrimSpace(dviYEnt.Text))
		src := byte(max(0, srcSel.SelectedIndex()))
		mir := byte(max(0, mirSel.SelectedIndex()))
		cfg := mars.DVIConfig{
			VideoSource:   src,
			Width:         uint16(w),
			Height:        uint16(h),
			OffsetX:       uint16(ox),
			OffsetY:       uint16(oy),
			RealWidth:     uint16(w),
			MirrorDisplay: mir,
			Enable18Bit:   en18Chk.Checked,
		}
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			if err := c.WriteDVIConfig(context.Background(), 0, cfg, save); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			fyne.Do(func() {
				dialog.ShowInformation(i18n.T("dvi.updated_title"), i18n.Tf("dvi.updated_msg", w, h, ox, oy), g.win)
			})
			g.refreshAll()
		}()
	}

	applyDVIBtn := widget.NewButtonWithIcon(i18n.T("dvi.apply"), theme.ConfirmIcon(), func() { applyDVI(false) })
	applyDVIBtn.Importance = widget.HighImportance
	saveDVIBtn := widget.NewButtonWithIcon(i18n.T("common.apply_save"), theme.DocumentSaveIcon(), func() { applyDVI(true) })

	dviSection := sectionPanel(i18n.T("dvi.input_section"), vstack(10,
		dviSigLbl,
		container.NewGridWithColumns(4,
			labeledField(i18n.T("common.width"), dviWEnt),
			labeledField(i18n.T("common.height"), dviHEnt),
			labeledField(i18n.T("dvi.offset_x"), dviXEnt),
			labeledField(i18n.T("dvi.offset_y"), dviYEnt),
		),
		container.NewGridWithColumns(3,
			labeledField(i18n.T("dvi.source"), srcSel),
			labeledField(i18n.T("dvi.mirror"), mirSel),
			padded(16, 0, 0, 0, en18Chk),
		),
		container.NewHBox(readDVIBtn, applyDVIBtn, saveDVIBtn),
	))

	edWEnt := widget.NewEntry()
	edWEnt.SetText("1920")
	edHEnt := widget.NewEntry()
	edHEnt.SetText("1080")
	edHzEnt := widget.NewEntry()
	edHzEnt.SetText("60")
	edNameEnt := widget.NewEntry()
	edNameEnt.SetText("MSD300 LED")

	edOut := monoEntry(6, "")

	var currentEDID []byte
	showEDID := func(raw []byte, label string) {
		info, err := mars.ParseEDID(raw)
		if err != nil {
			edOut.SetText("EDID Parse Error: " + err.Error())
			return
		}
		currentEDID = raw
		edWEnt.SetText(fmt.Sprintf("%d", info.PreferredWidth))
		edHEnt.SetText(fmt.Sprintf("%d", info.PreferredHeight))
		edHzEnt.SetText(fmt.Sprintf("%.2f", info.RefreshHz))
		if info.MonitorName != "" {
			edNameEnt.SetText(info.MonitorName)
		}
		edOut.SetText(fmt.Sprintf(
			"[%s]\nEDID v%s | Manufacturer: %s (Product 0x%04X) | Monitor Name: %s\nPreferred DTD0: %dx%d @ %.2f Hz (PixelClock %d kHz, HBlank=%d, VBlank=%d)\nChecksums: Base=%v | CEA-861 Ext=%v (%d bytes, %d extension)",
			label, info.EDIDVersion, info.Manufacturer, info.ProductCode, info.MonitorName,
			info.PreferredWidth, info.PreferredHeight, info.RefreshHz, info.PixelClockKHz, info.HBlank, info.VBlank,
			info.BaseChecksumOK, info.ExtChecksumOK, info.RawLength, info.Extensions,
		))
	}

	presetGrid := container.NewGridWithColumns(6)
	for _, pr := range []struct {
		lbl  string
		w, h int
		hz   float64
	}{
		{"1920×1080@60", 1920, 1080, 60},
		{"1280×720@60", 1280, 720, 60},
		{"1440×900@60", 1440, 900, 60},
		{"1024×768@60", 1024, 768, 60},
		{"3840×2160@30", 3840, 2160, 30},
	} {
		p := pr
		presetGrid.Add(widget.NewButton(p.lbl, func() {
			raw, err := mars.GenerateEDID(p.w, p.h, p.hz, edNameEnt.Text)
			if err != nil {
				dialog.ShowError(err, g.win)
				return
			}
			showEDID(raw, "Preset "+p.lbl)
		}))
	}
	presetGrid.Add(widget.NewButton(i18n.T("dvi.match_wall"), func() {
		g.mu.Lock()
		t := g.topo
		g.mu.Unlock()
		if t == nil {
			return
		}
		w, h := t.TotalBounds()
		raw, err := mars.GenerateEDID(int(w), int(h), 60, edNameEnt.Text)
		if err != nil {
			dialog.ShowError(err, g.win)
			return
		}
		showEDID(raw, fmt.Sprintf("Wall %dx%d@60", w, h))
	}))

	genEDID := func() ([]byte, error) {
		w, _ := strconv.Atoi(strings.TrimSpace(edWEnt.Text))
		h, _ := strconv.Atoi(strings.TrimSpace(edHEnt.Text))
		hz, _ := strconv.ParseFloat(strings.TrimSpace(edHzEnt.Text), 64)
		return mars.GenerateEDID(w, h, hz, strings.TrimSpace(edNameEnt.Text))
	}

	readEDIDBtn := widget.NewButtonWithIcon(i18n.T("dvi.read_edid"), theme.DownloadIcon(), func() {
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			raw, _, err := c.ReadEDID(context.Background(), 0)
			if err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			fyne.Do(func() { showEDID(raw, "HW 0x08000000") })
		}()
	})
	genEDIDBtn := widget.NewButton(i18n.T("dvi.gen_preview"), func() {
		raw, err := genEDID()
		if err != nil {
			dialog.ShowError(err, g.win)
			return
		}
		showEDID(raw, "VESA EDID 1.3 + CEA-861")
	})
	writeEDIDBtn := widget.NewButtonWithIcon(i18n.T("dvi.write_edid"), theme.UploadIcon(), func() {
		raw := currentEDID
		if len(raw) == 0 {
			var err error
			raw, err = genEDID()
			if err != nil {
				dialog.ShowError(err, g.win)
				return
			}
			showEDID(raw, "VESA EDID 1.3 + CEA-861")
		}
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			if err := c.WriteEDID(context.Background(), 0, raw, true); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			fyne.Do(func() {
				dialog.ShowInformation(i18n.T("dvi.written_title"), i18n.T("dvi.written_msg"), g.win)
			})
		}()
	})
	writeEDIDBtn.Importance = widget.HighImportance

	loadEDIDBtn := widget.NewButton(i18n.T("dvi.load_edid"), func() {
		dialog.NewFileOpen(func(uc fyne.URIReadCloser, err error) {
			if err != nil || uc == nil {
				return
			}
			p := uc.URI().Path()
			_ = uc.Close()
			raw, _, err := mars.LoadEDIDFile(p)
			if err != nil {
				dialog.ShowError(err, g.win)
				return
			}
			showEDID(raw, p)
		}, g.win).Show()
	})
	saveEDIDBtn := widget.NewButton(i18n.T("dvi.save_edid"), func() {
		raw := currentEDID
		if len(raw) == 0 {
			var err error
			raw, err = genEDID()
			if err != nil {
				dialog.ShowError(err, g.win)
				return
			}
		}
		dialog.NewFileSave(func(uc fyne.URIWriteCloser, err error) {
			if err != nil || uc == nil {
				return
			}
			p := uc.URI().Path()
			_ = uc.Close()
			if err := mars.SaveEDIDFile(p, raw); err != nil {
				dialog.ShowError(err, g.win)
				return
			}
			dialog.ShowInformation(i18n.T("common.saved_title"), i18n.Tf("dvi.saved_edid", p), g.win)
		}, g.win).Show()
	})

	edidSection := sectionPanel(i18n.T("dvi.edid_section"), vstack(10,
		labeledField(i18n.T("dvi.presets"), presetGrid),
		container.NewGridWithColumns(4,
			labeledField(i18n.T("common.width"), edWEnt),
			labeledField(i18n.T("common.height"), edHEnt),
			labeledField(i18n.T("dvi.refresh_hz"), edHzEnt),
			labeledField(i18n.T("dvi.monitor_name"), edNameEnt),
		),
		container.NewHBox(readEDIDBtn, genEDIDBtn, writeEDIDBtn, layout.NewSpacer(), loadEDIDBtn, saveEDIDBtn),
		edOut,
	))

	return pageShell(
		i18n.T("dvi.title"),
		i18n.T("dvi.subtitle"),
		nil,
		container.NewVScroll(vstack(14, dviSection, edidSection)),
	)
}
