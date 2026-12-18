package gui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"

	"github.com/novalct-linux/novalct/internal/i18n"
	"github.com/novalct-linux/novalct/pkg/mars"
)

func (g *App) buildPeripheralsTab() fyne.CanvasObject {
	fcStatusLbl := widget.NewLabel(i18n.T("periph.fc_idle"))
	fcStatusLbl.Wrapping = fyne.TextWrapWord

	relayBtns := make([]*widget.Button, 8)
	relayStates := make([]bool, 8)
	relayGrid := container.NewGridWithColumns(4)

	updateRelayBtn := func(ch int, on bool) {
		relayStates[ch] = on
		if on {
			relayBtns[ch].SetText(i18n.Tf("periph.relay_on", ch))
			relayBtns[ch].Importance = widget.SuccessImportance
		} else {
			relayBtns[ch].SetText(i18n.Tf("periph.relay_off", ch))
			relayBtns[ch].Importance = widget.MediumImportance
		}
		relayBtns[ch].Refresh()
	}

	for i := 0; i < 8; i++ {
		ch := i
		btn := widget.NewButton(i18n.Tf("periph.relay_off", ch), func() {
			nextOn := !relayStates[ch]
			go func() {
				c := g.requireClient()
				if c == nil {
					return
				}
				if err := c.SetRelayChannel(context.Background(), 0, 0, 0, ch, nextOn); err != nil {
					fyne.Do(func() { dialog.ShowError(err, g.win) })
					return
				}
				fyne.Do(func() { updateRelayBtn(ch, nextOn) })
			}()
		})
		relayBtns[ch] = btn
		relayGrid.Add(btn)
	}

	powerModeSel := widget.NewSelect([]string{i18n.T("periph.mode_manual"), i18n.T("periph.mode_auto")}, nil)
	powerModeSel.SetSelectedIndex(0)
	stepDelayEnt := widget.NewEntry()
	stepDelayEnt.SetText("2")

	relaySchedEntry := monoEntry(4, i18n.T("periph.relay_sched_ph"))

	probeFC := func() {
		c := g.requireClient()
		if c == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		fc, err := c.ProbeFunctionCard(ctx, 0, 0, 0)
		if err != nil {
			fyne.Do(func() { fcStatusLbl.SetText(i18n.Tf("periph.fc_not_found", err.Error())) })
			return
		}
		var sb strings.Builder
		for i, s := range fc.Schedules {
			fmt.Fprintf(&sb, "%d=%02d:%02d-%02d:%02d\n", i, s.OpenHour, s.OpenMinute, s.CloseHour, s.CloseMinute)
		}
		fyne.Do(func() {
			tStr, hStr, vStr := i18n.T("common.na"), i18n.T("common.na"), i18n.T("common.na")
			if fc.TempValid {
				tStr = fmt.Sprintf("%.1f °C", fc.TemperatureC)
			}
			if fc.HumidityValid {
				hStr = fmt.Sprintf("%.1f%%", fc.HumidityPct)
			}
			if fc.VoltageValid {
				vStr = fmt.Sprintf("%.2f V", fc.VoltageV)
			}
			fcStatusLbl.SetText(fmt.Sprintf(
				"%s (0x%04X, FPGA %s)  ·  %s  ·  %s  ·  %s  ·  %d lx  ·  RTC %s",
				fc.ModelName, fc.ModelID, fc.GoldenFPGA, tStr, hStr, vStr, fc.ExtLux, fc.RTCTime,
			))
			for i := 0; i < 8; i++ {
				updateRelayBtn(i, fc.Relays[i])
			}
			if fc.PowerMode == mars.PowerModeAuto {
				powerModeSel.SetSelectedIndex(1)
			} else {
				powerModeSel.SetSelectedIndex(0)
			}
			stepDelayEnt.SetText(fmt.Sprintf("%d", fc.StepDelaySec))
			relaySchedEntry.SetText(strings.TrimSpace(sb.String()))
		})
	}

	probeFCBtn := widget.NewButtonWithIcon(i18n.T("periph.probe_fc"), icRefresh.onLight(), func() { go probeFC() })
	probeFCBtn.Importance = widget.HighImportance

	allOnBtn := widget.NewButton(i18n.T("periph.all_on"), func() {
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			if err := c.SetAllRelays(context.Background(), 0, 0, 0, true); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			probeFC()
		}()
	})

	allOffBtn := widget.NewButton(i18n.T("periph.all_off"), func() {
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			if err := c.SetAllRelays(context.Background(), 0, 0, 0, false); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			probeFC()
		}()
	})

	syncRTCBtn := widget.NewButton(i18n.T("periph.sync_rtc"), func() {
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			if err := c.SyncFunctionCardTime(context.Background(), 0, 0, 0, time.Now()); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			probeFC()
		}()
	})

	applyModeBtn := widget.NewButton(i18n.T("periph.apply_mode"), func() {
		mode := mars.PowerModeManual
		if powerModeSel.SelectedIndex() == 1 {
			mode = mars.PowerModeAuto
		}
		delay, _ := strconv.Atoi(strings.TrimSpace(stepDelayEnt.Text))
		delay = min(255, max(0, delay))

		var sched [8]mars.RelaySchedule
		for i := 0; i < 8; i++ {
			sched[i].Channel = i
		}
		for _, line := range strings.Split(relaySchedEntry.Text, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var ch, oh, om, chh, cmm int
			if _, err := fmt.Sscanf(line, "%d=%d:%d-%d:%d", &ch, &oh, &om, &chh, &cmm); err == nil && ch >= 0 && ch < 8 {
				sched[ch] = mars.RelaySchedule{
					Channel: ch, OpenHour: byte(oh), OpenMinute: byte(om),
					CloseHour: byte(chh), CloseMinute: byte(cmm),
				}
			}
		}
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			ctx := context.Background()
			if err := c.SetPowerModeAndDelay(ctx, 0, 0, 0, mode, byte(delay)); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			if err := c.WritePowerSchedules(ctx, 0, 0, 0, sched); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			probeFC()
		}()
	})
	fcSection := sectionPanel(i18n.T("periph.fc_section"), vstack(12,
		fcStatusLbl,
		container.NewHBox(probeFCBtn, allOnBtn, allOffBtn, syncRTCBtn),
		relayGrid,
		container.NewGridWithColumns(3,
			labeledField(i18n.T("periph.power_mode"), powerModeSel),
			labeledField(i18n.T("periph.step_delay"), stepDelayEnt),
			padded(16, 0, 0, 0, applyModeBtn),
		),
		labeledField(i18n.T("periph.relay_sched_lbl"), relaySchedEntry),
	))

	// Hardware auto-brightness schedule (0x0A000000)
	bsModes := []mars.BrightAdjustMode{
		mars.BrightModeManual,
		mars.BrightModeSchedule,
		mars.BrightModeAutoLux,
		mars.BrightModeSmart,
	}
	bsModeLabels := []string{
		i18n.T("periph.bs_manual"),
		i18n.T("periph.bs_timed"),
		i18n.T("periph.bs_lux"),
		i18n.T("periph.bs_smart"),
	}
	bsStatusLbl := widget.NewLabel(i18n.T("periph.bs_idle"))
	bsStatusLbl.Wrapping = fyne.TextWrapWord
	bsModeSel := widget.NewSelect(bsModeLabels, nil)
	bsModeSel.SetSelectedIndex(0)
	bsGammaChk := widget.NewCheck(i18n.T("periph.bs_gamma"), nil)
	bsGammaChk.SetChecked(true)
	bsGainChk := widget.NewCheck(i18n.T("periph.bs_gain"), nil)
	bsGainChk.SetChecked(true)

	bsEntriesText := monoEntry(5, "")
	bsEntriesText.SetText("07:00=180\n12:00=255\n21:00=100")

	readBS := func() {
		c := g.requireClient()
		if c == nil {
			return
		}
		bs, err := c.ReadBrightnessSchedule(context.Background(), 0)
		if err != nil {
			fyne.Do(func() { bsStatusLbl.SetText(i18n.Tf("status.error", err.Error())) })
			return
		}
		var sb strings.Builder
		for _, e := range bs.Entries {
			fmt.Fprintf(&sb, "%02d:%02d=%d\n", e.Hour, e.Minute, e.Global)
		}
		modeIdx := 0
		for i, m := range bsModes {
			if m == bs.Mode {
				modeIdx = i
				break
			}
		}
		fyne.Do(func() {
			bsStatusLbl.SetText(i18n.Tf("periph.bs_status_fmt", bsModeLabels[modeIdx], bs.EnvLux, len(bs.Entries)))
			bsModeSel.SetSelectedIndex(modeIdx)
			bsGammaChk.SetChecked(bs.EnableGamma)
			bsGainChk.SetChecked(bs.EnableGain)
			bsEntriesText.SetText(strings.TrimSpace(sb.String()))
		})
	}

	writeBS := func(save bool) {
		modeIdx := max(0, bsModeSel.SelectedIndex())
		if modeIdx >= len(bsModes) {
			modeIdx = 0
		}
		var entries []mars.BrightnessScheduleEntry
		for _, line := range strings.Split(bsEntriesText.Text, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var hh, mm, val int
			if _, err := fmt.Sscanf(line, "%d:%d=%d", &hh, &mm, &val); err == nil && hh >= 0 && hh <= 23 && mm >= 0 && mm <= 59 {
				val = min(255, max(0, val))
				entries = append(entries, mars.BrightnessScheduleEntry{
					Hour: byte(hh), Minute: byte(mm), Global: byte(val),
					Red: 255, Green: 255, Blue: 255, VRed: 255,
				})
			}
		}
		bs := &mars.BrightnessSchedule{
			Mode:        bsModes[modeIdx],
			EnableGamma: bsGammaChk.Checked,
			EnableGain:  bsGainChk.Checked,
			Entries:     entries,
		}
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			if err := c.WriteBrightnessSchedule(context.Background(), 0, bs, save); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			readBS()
			if save {
				fyne.Do(func() {
					dialog.ShowInformation(i18n.T("periph.bs_saved_title"), i18n.Tf("periph.bs_saved_msg", len(entries)), g.win)
				})
			}
		}()
	}

	bsSaveBtn := widget.NewButtonWithIcon(i18n.T("periph.bs_save"), icSave.secondary(), func() { writeBS(true) })

	bsSection := sectionPanel(i18n.T("periph.bs_section"), vstack(12,
		bsStatusLbl,
		container.NewGridWithColumns(3,
			labeledField(i18n.T("periph.bs_mode"), bsModeSel),
			padded(16, 0, 0, 0, bsGammaChk),
			padded(16, 0, 0, 0, bsGainChk),
		),
		labeledField(i18n.T("periph.bs_entries_lbl"), bsEntriesText),
		container.NewHBox(
			widget.NewButtonWithIcon(i18n.T("periph.bs_read"), icDownload.secondary(), func() { go readBS() }),
			widget.NewButtonWithIcon(i18n.T("periph.bs_write"), icUpload.secondary(), func() { writeBS(false) }),
			bsSaveBtn,
		),
	))

	return pageShell(
		i18n.T("periph.title"),
		i18n.T("periph.subtitle"),
		nil,
		container.NewVScroll(vstack(16, fcSection, bsSection)),
	)
}

func (g *App) buildFirmwareTab() fyne.CanvasObject {
	var loadedPkg *mars.FirmwarePackage

	pathEnt := widget.NewEntry()
	pathEnt.SetPlaceHolder(i18n.T("fw.pkg_ph"))

	manifestOut := monoEntry(8, "")
	manifestOut.Wrapping = fyne.TextWrapWord
	manifestOut.SetText(i18n.T("fw.manifest_empty"))

	flashLog := monoEntry(6, "")

	progBar := newGraphiteProgress()
	progLbl := widget.NewLabel(i18n.T("fw.idle"))

	portEnt := widget.NewEntry()
	portEnt.SetText("0")
	cardEnt := widget.NewEntry()
	cardEnt.SetText("0")
	broadcastChk := widget.NewCheck(i18n.T("fw.broadcast"), nil)
	dryRunChk := widget.NewCheck(i18n.T("fw.dry_run_chk"), nil)
	dryRunChk.SetChecked(true)
	rebootChk := widget.NewCheck(i18n.T("fw.reboot_chk"), nil)
	rebootChk.SetChecked(true)
	forceChk := widget.NewCheck(i18n.T("fw.force_chk"), nil)

	inspectPath := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		pkg, err := mars.LoadFirmwarePackage(p)
		if err != nil {
			manifestOut.SetText("LOAD ERROR: " + err.Error())
			loadedPkg = nil
			return
		}
		loadedPkg = pkg
		var sb strings.Builder
		fmt.Fprintf(&sb, "Package   : %s\n", pkg.SourcePath)
		fmt.Fprintf(&sb, "Target    : %s | ModelID: 0x%04X (%d) — %s\n", pkg.DeviceTypes, pkg.ModuleID, pkg.ModuleID, pkg.ModelName)
		fmt.Fprintf(&sb, "Version   : %s | Marker: %s | Created: %s\n", pkg.Version, pkg.BigMarker, pkg.CreatePackageTime)
		fmt.Fprintf(&sb, "Payloads  : Ready=%v (%d bytes total across %d FileInfo entries)\n\n",
			pkg.AllPayloadsLoaded(), pkg.TotalPayloadBytes(), len(pkg.Files))
		for i, f := range pkg.Files {
			pl := "MISSING (manifest only — provide .zip or sibling .dat)"
			if f.PayloadLoaded {
				pl = fmt.Sprintf("LOADED %d bytes (sha256=%s)", f.PayloadSize, f.SHA256[:12])
			}
			fmt.Fprintf(&sb, "[%d] %-14s @ 0x%08X | v%s | %s\n    Payload: %s\n",
				i+1, f.FileLabel, f.Address, f.Version, f.FileName, pl)
		}
		if len(pkg.EndSendCmd) > 0 {
			sb.WriteString("\nEndSendCmd:\n")
			for _, cmd := range pkg.EndSendCmd {
				fmt.Fprintf(&sb, "  - %s -> 0x%08X data=[%s] wait=%dms\n", cmd.CmdName, cmd.Address, cmd.DataRaw, cmd.WaitTimeMs)
			}
		}
		manifestOut.SetText(sb.String())
	}

	browseBtn := widget.NewButtonWithIcon(i18n.T("fw.browse"), icFolder.secondary(), func() {
		fd := dialog.NewFileOpen(func(rc fyne.URIReadCloser, err error) {
			if err != nil || rc == nil {
				return
			}
			p := rc.URI().Path()
			_ = rc.Close()
			pathEnt.SetText(p)
			inspectPath(p)
		}, g.win)
		fd.SetFilter(storage.NewExtensionFileFilter([]string{".xml", ".zip", ".nfw"}))
		fd.Show()
	})

	loadBtn := widget.NewButtonWithIcon(i18n.T("fw.inspect"), icScan.secondary(), func() {
		inspectPath(pathEnt.Text)
	})

	runFlash := func(dry bool) {
		if loadedPkg == nil {
			inspectPath(pathEnt.Text)
		}
		if loadedPkg == nil {
			dialog.ShowError(fmt.Errorf("%s", i18n.T("fw.need_pkg")), g.win)
			return
		}
		port := mars.BroadcastPortAddr
		card := mars.BroadcastScannerAddr
		if !broadcastChk.Checked {
			p, _ := strconv.Atoi(strings.TrimSpace(portEnt.Text))
			c, _ := strconv.Atoi(strings.TrimSpace(cardEnt.Text))
			port = byte(p)
			card = uint16(c)
		}
		pkg := loadedPkg
		opts := mars.FlashOptions{
			DryRun:             dry,
			ForceModelMismatch: forceChk.Checked,
			SkipWaitDelays:     g.endpoint.Kind == "demo",
			RebootAfterFlash:   rebootChk.Checked,
			OnProgress: func(stage string, done, total int64) {
				frac := 0.0
				if total > 0 {
					frac = float64(done) / float64(total)
				}
				fyne.Do(func() {
					progBar.SetValue(frac)
					progLbl.SetText(fmt.Sprintf("%s (%d / %d B)", stage, done, total))
				})
			},
		}

		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			fyne.Do(func() {
				progBar.SetValue(0)
				flashLog.SetText(i18n.T("fw.starting"))
			})
			res, err := c.FlashFirmware(context.Background(), pkg, 0, port, card, opts)
			fyne.Do(func() {
				var sb strings.Builder
				if res != nil {
					for _, s := range res.Steps {
						sb.WriteString("- " + s + "\n")
					}
				}
				if err != nil {
					sb.WriteString("\nERROR: " + err.Error())
					progLbl.SetText(i18n.Tf("fw.failed", err.Error()))
					flashLog.SetText(sb.String())
					dialog.ShowError(err, g.win)
					return
				}
				progBar.SetValue(1.0)
				status := i18n.Tf("fw.success", res.DryRun, res.FilesFlashed, res.TotalBytes, res.DurationMs)
				progLbl.SetText(status)
				sb.WriteString("\n" + status)
				flashLog.SetText(sb.String())
			})
		}()
	}

	dryBtn := widget.NewButtonWithIcon(i18n.T("fw.dry_btn"), icCheck.onLight(), func() { runFlash(true) })
	dryBtn.Importance = widget.HighImportance

	flashBtn := widget.NewButtonWithIcon(i18n.T("fw.flash_btn"), icUpload.primary(), func() {
		if dryRunChk.Checked {
			runFlash(true)
			return
		}
		dialog.ShowConfirm(i18n.T("fw.confirm_title"), i18n.T("fw.confirm_msg"),
			func(ok bool) {
				if ok {
					runFlash(false)
				}
			}, g.win)
	})
	flashBtn.Importance = widget.DangerImportance

	pkgRow := container.NewBorder(nil, nil, nil, container.NewHBox(browseBtn, loadBtn), pathEnt)
	portCardRow := container.NewGridWithColumns(2,
		labeledField(i18n.T("common.port"), portEnt),
		labeledField(i18n.T("common.card"), cardEnt),
	)
	optionsGrid := container.NewGridWithColumns(2,
		broadcastChk,
		rebootChk,
		dryRunChk,
		forceChk,
	)
	actionRow := container.NewHBox(progLbl, layout.NewSpacer(), dryBtn, flashBtn)

	topControls := surfacePanel(colSurface, colBorder, 12, 16, 20, vstack(12,
		labeledField(i18n.T("fw.pkg_label"), pkgRow),
		portCardRow,
		optionsGrid,
		progBar,
		actionRow,
	))

	split := container.NewVSplit(
		sectionPanelFill(i18n.T("fw.manifest_sec"), nil, manifestOut),
		sectionPanelFill(i18n.T("fw.log_sec"), nil, flashLog),
	)
	split.Offset = 0.54

	body := container.NewBorder(padded(0, 0, 12, 0, topControls), nil, nil, nil, split)
	return pageShell(i18n.T("fw.title"), i18n.T("fw.subtitle"), nil, body)
}

func (g *App) buildMonitorTab() fyne.CanvasObject {
	g.monHeaderLbl = widget.NewLabel(i18n.T("mon.idle"))
	g.monHeaderLbl.TextStyle = fyne.TextStyle{Monospace: true}
	g.monHeaderLbl.Importance = widget.LowImportance

	pollNowBtn := widget.NewButtonWithIcon(i18n.T("mon.poll"), icRefresh.onLight(), func() {
		go g.refreshAll()
	})
	pollNowBtn.Importance = widget.HighImportance

	g.autoPollChk = widget.NewCheck(i18n.T("mon.auto_poll"), func(on bool) {
		if on {
			g.startMonitorLoop()
		} else {
			g.stopMonitorLoop()
		}
	})

	runBER := func(fn func(c *mars.Client) error) {
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			if err := fn(c); err != nil {
				fyne.Do(func() { dialog.ShowError(err, g.win) })
				return
			}
			g.refreshAll()
		}()
	}
	berStartBtn := widget.NewButton(i18n.T("mon.ber_start"), func() {
		runBER(func(c *mars.Client) error {
			return c.SetBERDetection(context.Background(), 0, mars.BroadcastPortAddr, mars.BroadcastScannerAddr, true)
		})
	})
	berStopBtn := widget.NewButton(i18n.T("mon.ber_stop"), func() {
		runBER(func(c *mars.Client) error {
			return c.SetBERDetection(context.Background(), 0, mars.BroadcastPortAddr, mars.BroadcastScannerAddr, false)
		})
	})
	berClearBtn := widget.NewButton(i18n.T("mon.ber_clear"), func() {
		runBER(func(c *mars.Client) error {
			return c.ClearBERCount(context.Background(), 0, mars.BroadcastPortAddr, mars.BroadcastScannerAddr)
		})
	})

	headers := []string{
		i18n.T("mon.col.port"),
		i18n.T("mon.col.card"),
		i18n.T("mon.col.model"),
		i18n.T("mon.col.temp"),
		i18n.T("mon.col.main_v"),
		i18n.T("mon.col.rails"),
		i18n.T("mon.col.humidity"),
		i18n.T("mon.col.cable"),
		i18n.T("mon.col.smoke"),
		i18n.T("mon.col.ber"),
	}
	monNumericCols := map[int]bool{0: true, 1: true, 3: true, 4: true, 5: true, 6: true, 9: true}
	monMonoCols := map[int]bool{0: true, 1: true, 3: true, 4: true, 5: true, 6: true, 9: true}

	g.monTable = widget.NewTable(
		func() (int, int) {
			g.mu.Lock()
			defer g.mu.Unlock()
			return len(g.diags) + 1, len(headers)
		},
		func() fyne.CanvasObject {
			bg := canvas.NewRectangle(colSurface)
			l := widget.NewLabel("cell")
			l.Truncation = fyne.TextTruncateEllipsis
			return container.NewStack(bg, l)
		},
		func(id widget.TableCellID, obj fyne.CanvasObject) {
			cell := obj.(*fyne.Container)
			bg := cell.Objects[0].(*canvas.Rectangle)
			lbl := cell.Objects[1].(*widget.Label)

			if id.Row == 0 {
				bg.FillColor = colRowHeader
				bg.Refresh()
				lbl.TextStyle = fyne.TextStyle{Bold: true}
				lbl.Importance = widget.LowImportance
				if monNumericCols[id.Col] {
					lbl.Alignment = fyne.TextAlignTrailing
				} else {
					lbl.Alignment = fyne.TextAlignLeading
				}
				lbl.SetText(headers[id.Col])
				return
			}

			bg.FillColor = colSurface
			bg.Refresh()
			lbl.Importance = widget.MediumImportance
			lbl.TextStyle = fyne.TextStyle{Monospace: monMonoCols[id.Col]}
			if monNumericCols[id.Col] {
				lbl.Alignment = fyne.TextAlignTrailing
			} else {
				lbl.Alignment = fyne.TextAlignLeading
			}

			g.mu.Lock()
			defer g.mu.Unlock()
			if id.Row-1 >= len(g.diags) {
				lbl.SetText("")
				return
			}
			d := g.diags[id.Row-1]
			switch id.Col {
			case 0:
				lbl.SetText(fmt.Sprintf("%d", d.PortAddr))
			case 1:
				lbl.SetText(fmt.Sprintf("%d", d.ScanBoardAddr))
			case 2:
				lbl.SetText(d.ModelName)
			case 3:
				if d.TempValid {
					lbl.SetText(fmt.Sprintf("%.1f °C", d.TemperatureC))
				} else {
					lbl.SetText(i18n.T("common.na"))
				}
			case 4:
				if d.VoltageValid {
					lbl.SetText(fmt.Sprintf("%.2f V", d.VoltageV))
				} else {
					lbl.SetText(i18n.T("common.na"))
				}
			case 5:
				lbl.SetText(fmt.Sprintf("%.1f/%.1f/%.1f/%.1f V", d.Voltages9[0], d.Voltages9[1], d.Voltages9[2], d.Voltages9[3]))
			case 6:
				if d.HumidityValid {
					lbl.SetText(fmt.Sprintf("%.0f%%", d.HumidityPct))
				} else {
					lbl.SetText(i18n.T("common.na"))
				}
			case 7:
				if d.FlatCableOK {
					lbl.Importance = widget.LowImportance
					lbl.SetText(i18n.T("common.ok"))
				} else {
					lbl.Importance = widget.DangerImportance
					lbl.SetText(i18n.Tf("common.fault", d.FaultyModules))
				}
			case 8:
				if d.SmokeAlarm {
					lbl.Importance = widget.DangerImportance
					lbl.SetText(i18n.T("common.alarm"))
				} else {
					lbl.Importance = widget.LowImportance
					lbl.SetText(i18n.T("common.ok"))
				}
			case 9:
				if d.BEREnabled {
					lbl.SetText(fmt.Sprintf("%d (%s)", d.BERCount, i18n.T("common.on")))
				} else {
					lbl.SetText(fmt.Sprintf("%d", d.BERCount))
				}
			}
		},
	)
	for i, cw := range []float32{54, 60, 84, 86, 86, 188, 86, 92, 72, 88} {
		g.monTable.SetColumnWidth(i, cw)
	}

	g.monEmptyLbl = widget.NewLabel(i18n.T("mon.empty_table"))
	g.monEmptyLbl.Wrapping = fyne.TextWrapWord
	g.monEmptyLbl.Importance = widget.LowImportance
	g.monTable.Hide()

	cfg := g.alerts.Config()
	maxTempEnt := widget.NewEntry()
	maxTempEnt.TextStyle = fyne.TextStyle{Monospace: true}
	maxTempEnt.SetText(fmt.Sprintf("%.1f", cfg.MaxTempC))
	minVoltEnt := widget.NewEntry()
	minVoltEnt.TextStyle = fyne.TextStyle{Monospace: true}
	minVoltEnt.SetText(fmt.Sprintf("%.1f", cfg.MinVoltV))
	maxVoltEnt := widget.NewEntry()
	maxVoltEnt.TextStyle = fyne.TextStyle{Monospace: true}
	maxVoltEnt.SetText(fmt.Sprintf("%.1f", cfg.MaxVoltV))
	maxBEREnt := widget.NewEntry()
	maxBEREnt.TextStyle = fyne.TextStyle{Monospace: true}
	maxBEREnt.SetText(fmt.Sprintf("%d", cfg.MaxBER))
	webhookEnt := widget.NewEntry()
	webhookEnt.TextStyle = fyne.TextStyle{Monospace: true}
	webhookEnt.SetText(cfg.WebhookURL)
	webhookEnt.SetPlaceHolder(i18n.T("mon.webhook_ph"))

	g.alertLogEntry = monoEntry(4, "")
	g.alertLogEntry.SetText(i18n.T("mon.default_alarms"))

	applyThreshBtn := widget.NewButton(i18n.T("mon.apply_thresh"), func() {
		c := g.alerts.Config()
		if v, err := strconv.ParseFloat(strings.TrimSpace(maxTempEnt.Text), 64); err == nil {
			c.MaxTempC = v
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(minVoltEnt.Text), 64); err == nil {
			c.MinVoltV = v
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(maxVoltEnt.Text), 64); err == nil {
			c.MaxVoltV = v
		}
		if v, err := strconv.Atoi(strings.TrimSpace(maxBEREnt.Text)); err == nil && v >= 0 {
			c.MaxBER = uint16(v)
		}
		c.WebhookURL = strings.TrimSpace(webhookEnt.Text)
		g.alerts.UpdateConfig(c)
		go g.refreshAll()
	})

	clearAlarmsBtn := widget.NewButton(i18n.T("mon.clear_alarms"), func() {
		g.alerts.ClearHistory()
		g.alertLogEntry.SetText(i18n.T("mon.alarms_cleared"))
	})

	alertControls := vstack(8,
		container.NewGridWithColumns(4,
			labeledField(i18n.T("mon.max_temp"), maxTempEnt),
			labeledField(i18n.T("mon.min_volt"), minVoltEnt),
			labeledField(i18n.T("mon.max_volt"), maxVoltEnt),
			labeledField(i18n.T("mon.max_ber"), maxBEREnt),
		),
		container.NewBorder(nil, nil, nil, padded(16, 0, 0, 8, hstack(8, applyThreshBtn, clearAlarmsBtn)),
			labeledField(i18n.T("mon.webhook"), webhookEnt),
		),
	)
	alertSection := sectionPanelFill(
		i18n.T("mon.alerts_section"),
		nil,
		container.NewBorder(padded(0, 0, 8, 0, alertControls), nil, nil, nil, g.alertLogEntry),
	)

	toolbar := hstack(8, pollNowBtn, g.autoPollChk, padded(4, 4, 4, 4, hairlineV()), berStartBtn, berStopBtn, berClearBtn)
	tableSection := sectionPanelFill(
		i18n.T("mon.table_section"),
		g.monHeaderLbl,
		container.NewStack(g.monEmptyLbl, g.monTable),
	)

	split := container.NewVSplit(tableSection, alertSection)
	split.Offset = 0.56

	body := container.NewBorder(padded(0, 0, 12, 0, toolbar), nil, nil, nil, split)
	return pageShell(i18n.T("mon.title"), i18n.T("mon.subtitle"), nil, body)
}
