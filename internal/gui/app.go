package gui

import (
	"context"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/lang"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/novalct-linux/novalct/internal/cli"
	"github.com/novalct-linux/novalct/internal/i18n"
	"github.com/novalct-linux/novalct/pkg/api"
	"github.com/novalct-linux/novalct/pkg/chiplib"
	"github.com/novalct-linux/novalct/pkg/mars"
	"github.com/novalct-linux/novalct/pkg/transport"
)

const prefKeyLang = "ui.lang"

// LaunchOptions configures initial GUI startup.
type LaunchOptions struct {
	InitialTarget string
	AutoConnect   bool
	Lang          string
}

type pageID string

const (
	pageDevices     pageID = "devices"
	pageMonitoring  pageID = "monitoring"
	pagePeripherals pageID = "peripherals"
	pageScreen      pageID = "screen"
	pageRCFGX       pageID = "rcfgx"
	pageDVI         pageID = "dvi"
	pageSmartSet    pageID = "smartset"
	pageChipLib     pageID = "chiplib"
	pageBrightness  pageID = "brightness"
	pageControl     pageID = "control"
	pageCalibration pageID = "calibration"
	pageFirmware    pageID = "firmware"
	pageDebugger    pageID = "debugger"
)

type cardTarget struct {
	broadcast bool
	port      byte
	card      uint16
	model     string
}

// App manages the native Fyne desktop interface and Mars 3G client lifecycle.
type App struct {
	fyneApp fyne.App
	win     fyne.Window

	mu            sync.Mutex
	client        *mars.Client
	endpoint      transport.Endpoint
	endpoints     []transport.Endpoint
	sender        *mars.SenderInfo
	scanners      []*mars.ScannerInfo
	diags         []*mars.ScannerDiagnostics
	stopMon       chan struct{}
	autoPollOn    bool
	activePage    pageID
	currentURI    string
	targetChoices []cardTarget
	targetIdx     int

	// Persistent feature state preserved across language switches.
	topo           *mars.ScreenTopology
	topoCanvas     *TopologyCanvas
	topoSummaryLbl *widget.Label
	devSlaveChk    *widget.Check
	portSlaveBox   *fyne.Container
	syncTopoUI     func(selIdx int)
	rcfgxCfg       *mars.ReceivingCardConfig
	apiSrv         *api.Server
	apiBound       string
	alerts         *mars.AlertManager
	alertLogEntry  *widget.Entry
	chips          *chiplib.Registry

	// Shell widgets
	topChrome    fyne.CanvasObject
	epSelect     *widget.Select
	uriEntry     *widget.Entry
	connectBtn   *widget.Button
	scanBtn      *widget.Button
	apiBtn       *widget.Button
	langBtn      *widget.Button
	topDot       *canvas.Circle
	statusDot    *canvas.Circle
	statusLbl    *widget.Label
	targetSelect *widget.Select
	navRows      map[pageID]*navRow
	pageViews    map[pageID]fyne.CanvasObject
	pageHost     *fyne.Container

	// Devices page
	statModel          *statCardState
	statDVI            *statCardState
	statCards          *statCardState
	statThermal        *statCardState
	senderEmptyBox     fyne.CanvasObject
	senderMetricsBox   fyne.CanvasObject
	cardsEmptyLbl      *widget.Label
	scannerTable       *widget.Table
	overviewWallCanvas *TopologyCanvas

	// Brightness & Color page
	globalSlider *widget.Slider
	redSlider    *widget.Slider
	greenSlider  *widget.Slider
	blueSlider   *widget.Slider
	vredSlider   *widget.Slider
	gammaSlider  *widget.Slider
	globalValLbl *widget.Label
	redValLbl    *widget.Label
	greenValLbl  *widget.Label
	blueValLbl   *widget.Label
	vredValLbl   *widget.Label
	gammaValLbl  *widget.Label

	// Screen control page
	screenModeLbl  *widget.Label
	testModeLbl    *widget.Label
	modeNormalCard *tallyCard
	modeFreezeCard *tallyCard
	modeBlackCard  *tallyCard
	testPatBtns    map[mars.TestMode]*widget.Button
	activeCtrlMode mars.ControlMode
	activeTestMode mars.TestMode

	// Monitoring page
	monHeaderLbl *widget.Label
	monEmptyLbl  *widget.Label
	monTable     *widget.Table
	autoPollChk  *widget.Check

	// RCFGX page
	rcfgxOutput *widget.Entry

	// Debugger page
	logMu       sync.Mutex
	logLines    []string
	logEntry    *widget.Entry
	regOutEntry *widget.Entry
}

var fyneLocaleOnce sync.Once

func initFyneLocales() {
	fyneLocaleOnce.Do(func() {
		ruStrings := `{
			"(Select one)": "Выберите...",
			"OK": "ОК",
			"Cancel": "Отмена",
			"Yes": "Да",
			"No": "Нет",
			"Open": "Открыть",
			"Save": "Сохранить",
			"Confirm": "Подтвердить",
			"Error": "Ошибка",
			"Information": "Информация",
			"File": "Файл",
			"Folder": "Папка",
			"New Folder": "Новая папка",
			"Show Hidden Files": "Скрытые файлы",
			"Favorites": "Избранное",
			"Home": "Домой",
			"Computer": "Компьютер",
			"Quit": "Выход"
		}`
		_ = lang.AddTranslationsForLocale([]byte(ruStrings), fyne.Locale("ru"))
	})
}

func initLanguage(a fyne.App, override string) {
	initFyneLocales()
	if langCode, ok := i18n.Normalize(override); ok {
		i18n.Set(langCode)
		a.Preferences().SetString(prefKeyLang, string(langCode))
		return
	}
	if saved := a.Preferences().StringWithFallback(prefKeyLang, ""); saved != "" {
		if langCode, ok := i18n.Normalize(saved); ok {
			i18n.Set(langCode)
			return
		}
	}
	i18n.Set(i18n.DetectSystemLang())
}

// Run launches the native Fyne v2 desktop GUI.
func Run(opts LaunchOptions) int {
	a := app.NewWithID("org.novalct.linux")
	initLanguage(a, opts.Lang)
	a.Settings().SetTheme(newStudioTheme())

	w := a.NewWindow(i18n.Tf("app.title", cli.Version))
	w.SetIcon(appLogoRes)
	w.Resize(fyne.NewSize(1280, 820))

	g := &App{
		fyneApp:    a,
		win:        w,
		activePage: pageDevices,
		alerts:     mars.NewAlertManager(mars.DefaultAlertConfig()),
		targetChoices: []cardTarget{
			{broadcast: true, port: mars.BroadcastPortAddr, card: mars.BroadcastScannerAddr},
		},
	}

	g.buildUI()
	w.SetOnClosed(func() {
		g.stopAPIServer()
		g.disconnect()
	})

	go func() {
		g.scanDevices(opts.InitialTarget)
		if opts.AutoConnect {
			fyne.Do(func() {
				g.connect()
			})
		}
	}()

	w.ShowAndRun()
	return 0
}

func (g *App) switchLanguage(next i18n.Lang) {
	if g.uriEntry != nil {
		g.mu.Lock()
		g.currentURI = strings.TrimSpace(g.uriEntry.Text)
		g.mu.Unlock()
	}
	i18n.Set(next)
	g.fyneApp.Preferences().SetString(prefKeyLang, string(next))
	g.win.SetTitle(i18n.Tf("app.title", cli.Version))
	g.buildUI()
	g.restoreUIState()
}

func (g *App) buildUI() {
	g.win.SetTitle(i18n.Tf("app.title", cli.Version))

	// Authentic NovaLCT brand mark + version + live hardware tally indicator.
	logoImg := canvas.NewImageFromResource(appLogoRes)
	logoImg.FillMode = canvas.ImageFillContain
	logoImg.SetMinSize(fyne.NewSize(20, 20))

	brand := canvas.NewText(i18n.T("app.brand"), colTextPrimary)
	brand.TextSize = 15
	brand.TextStyle = fyne.TextStyle{Bold: true}

	ver := canvas.NewText("v"+cli.Version, colTextMuted)
	ver.TextSize = 12
	ver.TextStyle = fyne.TextStyle{Monospace: true}

	topDot, topDotWrap := newStatusIndicator()
	g.topDot = topDot

	brandBlock := hstack(8, container.NewCenter(logoImg), container.NewCenter(brand), container.NewCenter(ver), topDotWrap)

	g.epSelect = widget.NewSelect([]string{i18n.T("top.scanning")}, func(selected string) {
		g.mu.Lock()
		var matchedURI string
		for _, ep := range g.endpoints {
			if ep.DisplayName() == selected {
				matchedURI = ep.URI
				break
			}
		}
		g.mu.Unlock()
		if matchedURI != "" {
			g.uriEntry.SetText(matchedURI)
		}
	})
	g.epSelect.PlaceHolder = i18n.T("top.controller_ph")

	g.uriEntry = widget.NewEntry()
	g.uriEntry.TextStyle = fyne.TextStyle{Monospace: true}
	g.uriEntry.SetPlaceHolder(i18n.T("top.uri_ph"))

	g.scanBtn = widget.NewButtonWithIcon(i18n.T("top.scan"), icScan.secondary(), func() {
		go g.scanDevices("")
	})
	g.connectBtn = widget.NewButtonWithIcon(i18n.T("top.connect"), icPlug.onLight(), func() {
		if g.isConnected() {
			g.disconnect()
		} else {
			g.connect()
		}
	})
	g.connectBtn.Importance = widget.HighImportance

	testToolBtn := widget.NewButtonWithIcon(i18n.T("top.testtool"), icTestTool.secondary(), func() {
		OpenTestToolWindow(g.fyneApp, TestToolOptions{Pattern: "grid", CabWidth: 256, CabHeight: 256})
	})

	g.apiBtn = widget.NewButtonWithIcon(i18n.T("top.api_off"), icAPI.secondary(), func() {
		g.toggleAPIServer()
	})

	nextLang := i18n.LangRU
	langText := "EN / RU"
	if i18n.Current() == i18n.LangRU {
		nextLang = i18n.LangEN
		langText = "RU / EN"
	}
	g.langBtn = widget.NewButton(langText, func() {
		g.switchLanguage(nextLang)
	})

	topActions := hstack(8,
		g.scanBtn,
		g.connectBtn,
		padded(4, 4, 4, 4, hairlineV()),
		testToolBtn,
		g.apiBtn,
		g.langBtn,
	)
	epFields := container.NewGridWithColumns(2, g.epSelect, g.uriEntry)
	topInner := container.NewBorder(nil, nil, padded(0, 16, 0, 4, brandBlock), padded(0, 0, 0, 12, topActions), epFields)
	g.topChrome = container.NewVBox(
		surfacePanel(colDeepest, nil, 0, 12, 16, topInner),
		hairlineH(),
	)

	// Bottom status bar with global Target Receiving Card selector.
	statusDot, statusDotWrap := newStatusIndicator()
	g.statusDot = statusDot
	g.statusLbl = widget.NewLabel(i18n.T("status.offline"))
	g.statusLbl.Truncation = fyne.TextTruncateEllipsis

	g.targetSelect = widget.NewSelect([]string{i18n.T("target.broadcast")}, func(_ string) {
		idx := g.targetSelect.SelectedIndex()
		if idx >= 0 {
			g.mu.Lock()
			g.targetIdx = idx
			g.mu.Unlock()
		}
	})
	g.targetSelect.SetSelectedIndex(0)

	targetBar := hstack(8,
		container.NewCenter(captionText(i18n.T("status.target"))),
		withMinWidth(260, g.targetSelect),
	)
	statusInner := container.NewBorder(
		nil, nil,
		padded(0, 8, 0, 0, statusDotWrap),
		targetBar,
		g.statusLbl,
	)
	bottomChrome := container.NewVBox(
		hairlineH(),
		surfacePanel(colDeepest, nil, 0, 8, 16, statusInner),
	)

	// Build all pages upfront so live telemetry updates always keep views fresh.
	g.pageViews = map[pageID]fyne.CanvasObject{
		pageDevices:     g.buildDevicesTab(),
		pageMonitoring:  g.buildMonitorTab(),
		pagePeripherals: g.buildPeripheralsTab(),
		pageScreen:      g.buildScreenConfigTab(),
		pageRCFGX:       g.buildRcfgxEditorTab(),
		pageDVI:         g.buildDVIEdidTab(),
		pageSmartSet:    g.buildSmartSetGammaTab(),
		pageChipLib:     g.buildChipLibTab(),
		pageBrightness:  g.buildBrightnessTab(),
		pageControl:     g.buildScreenTab(),
		pageCalibration: g.buildCalibrationColorTab(),
		pageFirmware:    g.buildFirmwareTab(),
		pageDebugger:    g.buildDebugTab(),
	}

	// Left grouped navigation rail (240px wide, 32px rows, aligned 16px stroke-1.5 icons).
	type navItem struct {
		id    pageID
		label string
		icon  lineIcon
	}
	type navGroup struct {
		title string
		items []navItem
	}
	groups := []navGroup{
		{
			title: i18n.T("nav.group.hardware"),
			items: []navItem{
				{pageDevices, i18n.T("nav.devices"), icDevices},
				{pageMonitoring, i18n.T("nav.monitoring"), icMonitoring},
				{pagePeripherals, i18n.T("nav.peripherals"), icPeripherals},
			},
		},
		{
			title: i18n.T("nav.group.setup"),
			items: []navItem{
				{pageScreen, i18n.T("nav.screen"), icScreen},
				{pageRCFGX, i18n.T("nav.rcfgx"), icRCFGX},
				{pageDVI, i18n.T("nav.dvi"), icDVI},
				{pageSmartSet, i18n.T("nav.smartset"), icSmartSet},
				{pageChipLib, i18n.T("nav.chiplib"), icChipLib},
			},
		},
		{
			title: i18n.T("nav.group.control"),
			items: []navItem{
				{pageBrightness, i18n.T("nav.brightness"), icBrightness},
				{pageControl, i18n.T("nav.control"), icControl},
				{pageCalibration, i18n.T("nav.calibration"), icCalibration},
			},
		},
		{
			title: i18n.T("nav.group.system"),
			items: []navItem{
				{pageFirmware, i18n.T("nav.firmware"), icFirmware},
				{pageDebugger, i18n.T("nav.debugger"), icDebugger},
			},
		},
	}

	g.navRows = make(map[pageID]*navRow, len(g.pageViews))
	navList := vstack(2)
	for gi, grp := range groups {
		navList.Add(navGroupHeader(grp.title, gi == 0))
		for _, item := range grp.items {
			it := item
			row := newNavRow(it.label, it.icon, func() {
				g.selectPage(it.id)
			})
			g.navRows[it.id] = row
			navList.Add(row)
		}
	}

	navScroll := container.NewVScroll(padded(8, 12, 16, 12, navList))
	sidebar := container.NewBorder(nil, nil, nil, hairlineV(),
		surfacePanel(colDeepest, nil, 0, 0, 0, withMinWidth(240, navScroll)),
	)

	g.pageHost = container.NewStack()
	g.selectPage(g.activePage)

	g.win.SetContent(container.NewBorder(g.topChrome, bottomChrome, sidebar, nil, g.pageHost))
}

func (g *App) selectPage(id pageID) {
	view, ok := g.pageViews[id]
	if !ok {
		id = pageDevices
		view = g.pageViews[pageDevices]
	}
	g.activePage = id
	for pid, row := range g.navRows {
		row.SetActive(pid == id)
	}
	g.pageHost.Objects = []fyne.CanvasObject{view}
	g.pageHost.Refresh()
}

func (g *App) setConnectionDots(online bool) {
	c := colTextMuted
	if online {
		c = colSuccess
	}
	if g.topDot != nil {
		g.topDot.FillColor = c
		g.topDot.Refresh()
	}
	if g.statusDot != nil {
		g.statusDot.FillColor = c
		g.statusDot.Refresh()
	}
}

func (g *App) restoreUIState() {
	g.mu.Lock()
	eps := append([]transport.Endpoint(nil), g.endpoints...)
	connected := g.client != nil
	ep := g.endpoint
	uri := g.currentURI
	if uri == "" && ep.URI != "" {
		uri = ep.URI
	}
	apiBound := g.apiBound
	apiRunning := g.apiSrv != nil
	autoPoll := g.autoPollOn
	sender := g.sender
	scanners := g.scanners
	diags := g.diags
	g.mu.Unlock()

	if len(eps) > 0 {
		names := make([]string, len(eps))
		selName := ""
		for i, e := range eps {
			names[i] = e.DisplayName()
			if e.URI == uri {
				selName = names[i]
			}
		}
		g.epSelect.Options = names
		if selName != "" {
			g.epSelect.SetSelected(selName)
		} else if len(names) > 0 {
			g.epSelect.SetSelectedIndex(0)
		}
	}
	if uri != "" {
		g.uriEntry.SetText(uri)
	}

	if connected {
		g.connectBtn.SetText(i18n.T("top.disconnect"))
		g.connectBtn.SetIcon(icUnplug.secondary())
		g.connectBtn.Importance = widget.MediumImportance
		g.connectBtn.Refresh()
		g.setConnectionDots(true)
	} else {
		g.setConnectionDots(false)
		if len(eps) > 0 {
			g.statusLbl.SetText(i18n.Tf("status.found", len(eps)))
		}
	}

	if apiRunning && apiBound != "" {
		port := apiBound
		if parts := strings.Split(apiBound, ":"); len(parts) > 1 {
			port = parts[len(parts)-1]
		}
		g.apiBtn.SetText(i18n.Tf("top.api_on", port))
		g.apiBtn.SetIcon(icAPI.onLight())
		g.apiBtn.Importance = widget.SuccessImportance
		g.apiBtn.Refresh()
	}
	if g.topChrome != nil {
		g.topChrome.Refresh()
	}
	if g.autoPollChk != nil {
		g.autoPollChk.SetChecked(autoPoll)
	}

	g.logMu.Lock()
	traceText := strings.Join(g.logLines, "\n")
	g.logMu.Unlock()
	if g.logEntry != nil && traceText != "" {
		g.logEntry.SetText(traceText)
	}

	g.mu.Lock()
	topo := g.topo
	g.mu.Unlock()
	if g.overviewWallCanvas != nil && topo != nil {
		g.overviewWallCanvas.SetTopology(topo, -1)
	}

	if sender != nil {
		g.applyTelemetrySnapshot(ep, sender, scanners, diags)
	}
}

func (g *App) requireClient() *mars.Client {
	c := g.getClient()
	if c == nil {
		fyne.Do(func() {
			dialog.ShowInformation(i18n.T("common.not_connected_title"), i18n.T("common.not_connected_msg"), g.win)
		})
	}
	return c
}

func (g *App) buildDevicesTab() fyne.CanvasObject {
	refreshBtn := widget.NewButtonWithIcon(i18n.T("devices.refresh"), icRefresh.secondary(), func() {
		go g.refreshAll()
	})
	saveAllBtn := widget.NewButtonWithIcon(i18n.T("devices.save_flash"), icSave.onLight(), func() {
		go g.saveHardware(true, true)
	})
	saveAllBtn.Importance = widget.HighImportance

	g.statModel = newStatCard(i18n.T("devices.metric.model"), false, false)
	g.statDVI = newStatCard(i18n.T("devices.metric.dvi"), true, true)
	g.statCards = newStatCard(i18n.T("devices.metric.cards"), true, false)
	g.statThermal = newStatCard(i18n.T("devices.metric.sensors"), true, false)

	g.senderMetricsBox = container.NewGridWithColumns(4,
		g.statModel.card,
		g.statDVI.card,
		g.statCards.card,
		g.statThermal.card,
	)
	g.senderMetricsBox.Hide()

	emptyLbl := widget.NewLabel(i18n.T("devices.empty_sender"))
	emptyLbl.Wrapping = fyne.TextWrapWord
	emptyLbl.Importance = widget.LowImportance
	g.senderEmptyBox = surfacePanel(colSurface, colBorder, 12, 16, 20, emptyLbl)

	senderTop := container.NewStack(g.senderEmptyBox, g.senderMetricsBox)

	headers := []string{
		i18n.T("devices.col.port"),
		i18n.T("devices.col.card"),
		i18n.T("devices.col.model"),
		i18n.T("devices.col.fpga"),
		i18n.T("devices.col.size"),
		i18n.T("devices.col.bright"),
		i18n.T("devices.col.gamma"),
		i18n.T("devices.col.temp"),
		i18n.T("devices.col.voltage"),
	}
	numericCols := map[int]bool{0: true, 1: true, 4: true, 5: true, 6: true, 7: true, 8: true}
	monoCols := map[int]bool{0: true, 1: true, 3: true, 4: true, 5: true, 6: true, 7: true, 8: true}

	g.scannerTable = widget.NewTable(
		func() (int, int) {
			g.mu.Lock()
			defer g.mu.Unlock()
			return len(g.scanners) + 1, len(headers)
		},
		func() fyne.CanvasObject {
			bg := canvas.NewRectangle(colSurface)
			l := widget.NewLabel("template")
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
				if numericCols[id.Col] {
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
			lbl.TextStyle = fyne.TextStyle{Monospace: monoCols[id.Col]}
			if numericCols[id.Col] {
				lbl.Alignment = fyne.TextAlignTrailing
			} else {
				lbl.Alignment = fyne.TextAlignLeading
			}

			g.mu.Lock()
			defer g.mu.Unlock()
			if id.Row-1 >= len(g.scanners) {
				lbl.SetText("")
				return
			}
			sc := g.scanners[id.Row-1]
			switch id.Col {
			case 0:
				lbl.SetText(fmt.Sprintf("%d", sc.PortAddr))
			case 1:
				lbl.SetText(fmt.Sprintf("%d", sc.ScanBoardAddr))
			case 2:
				lbl.SetText(sc.ModelName)
			case 3:
				lbl.SetText(sc.FPGAGoldenVer)
			case 4:
				lbl.SetText(fmt.Sprintf("%d×%d", sc.Width, sc.Height))
			case 5:
				lbl.SetText(fmt.Sprintf("%d%%", int(sc.Brightness.Global)*100/255))
			case 6:
				lbl.SetText(fmt.Sprintf("%.1f", sc.Gamma))
			case 7:
				if sc.Monitor.TempValid {
					lbl.SetText(fmt.Sprintf("%.1f °C", sc.Monitor.TemperatureC))
				} else {
					lbl.SetText(i18n.T("common.na"))
				}
			case 8:
				if sc.Monitor.VoltageValid {
					lbl.SetText(fmt.Sprintf("%.2f V", sc.Monitor.VoltageV))
				} else {
					lbl.SetText(i18n.T("common.na"))
				}
			}
		},
	)
	colWidths := []float32{52, 58, 72, 88, 74, 70, 68, 74, 72}
	for i, cw := range colWidths {
		g.scannerTable.SetColumnWidth(i, cw)
	}

	g.cardsEmptyLbl = widget.NewLabel(i18n.T("devices.empty_cards"))
	g.cardsEmptyLbl.Wrapping = fyne.TextWrapWord
	g.cardsEmptyLbl.Importance = widget.LowImportance
	g.scannerTable.Hide()

	cardsSection := sectionPanelFill(
		i18n.T("devices.cards_section"),
		nil,
		container.NewStack(g.cardsEmptyLbl, g.scannerTable),
	)

	g.overviewWallCanvas = NewCompactTopologyPreview(func() {
		g.selectPage(pageScreen)
	})
	openTopoBtn := widget.NewButton(i18n.T("devices.open_topology"), func() {
		g.selectPage(pageScreen)
	})
	openTopoBtn.Importance = widget.LowImportance
	wallSection := sectionPanelFill(
		i18n.T("devices.wall_preview"),
		openTopoBtn,
		g.overviewWallCanvas,
	)

	mainArea := container.NewBorder(nil, nil, nil, padded(0, 0, 0, 16, withMinWidth(248, wallSection)), cardsSection)
	body := container.NewBorder(padded(0, 0, 16, 0, senderTop), nil, nil, nil, mainArea)
	return pageShell(
		i18n.T("devices.title"),
		i18n.T("devices.subtitle"),
		hstack(8, refreshBtn, saveAllBtn),
		body,
	)
}

func (g *App) buildBrightnessTab() fyne.CanvasObject {
	g.globalValLbl = widget.NewLabel("204 (80%)")
	g.globalValLbl.Alignment = fyne.TextAlignTrailing
	g.globalValLbl.TextStyle = fyne.TextStyle{Bold: true, Monospace: true}
	g.redValLbl = widget.NewLabel("255")
	g.redValLbl.Alignment = fyne.TextAlignTrailing
	g.redValLbl.TextStyle = fyne.TextStyle{Monospace: true}
	g.greenValLbl = widget.NewLabel("255")
	g.greenValLbl.Alignment = fyne.TextAlignTrailing
	g.greenValLbl.TextStyle = fyne.TextStyle{Monospace: true}
	g.blueValLbl = widget.NewLabel("255")
	g.blueValLbl.Alignment = fyne.TextAlignTrailing
	g.blueValLbl.TextStyle = fyne.TextStyle{Monospace: true}
	g.vredValLbl = widget.NewLabel("255")
	g.vredValLbl.Alignment = fyne.TextAlignTrailing
	g.vredValLbl.TextStyle = fyne.TextStyle{Monospace: true}
	g.gammaValLbl = widget.NewLabel("2.8")
	g.gammaValLbl.Alignment = fyne.TextAlignTrailing
	g.gammaValLbl.TextStyle = fyne.TextStyle{Monospace: true}

	g.globalSlider = widget.NewSlider(0, 255)
	g.globalSlider.Step = 1
	g.globalSlider.Value = 204
	g.globalSlider.OnChanged = func(v float64) {
		g.globalValLbl.SetText(fmt.Sprintf("%d (%d%%)", int(v), int(v)*100/255))
	}

	g.redSlider = widget.NewSlider(0, 255)
	g.redSlider.Step = 1
	g.redSlider.Value = 255
	g.redSlider.OnChanged = func(v float64) { g.redValLbl.SetText(fmt.Sprintf("%d", int(v))) }

	g.greenSlider = widget.NewSlider(0, 255)
	g.greenSlider.Step = 1
	g.greenSlider.Value = 255
	g.greenSlider.OnChanged = func(v float64) { g.greenValLbl.SetText(fmt.Sprintf("%d", int(v))) }

	g.blueSlider = widget.NewSlider(0, 255)
	g.blueSlider.Step = 1
	g.blueSlider.Value = 255
	g.blueSlider.OnChanged = func(v float64) { g.blueValLbl.SetText(fmt.Sprintf("%d", int(v))) }

	g.vredSlider = widget.NewSlider(0, 255)
	g.vredSlider.Step = 1
	g.vredSlider.Value = 255
	g.vredSlider.OnChanged = func(v float64) { g.vredValLbl.SetText(fmt.Sprintf("%d", int(v))) }

	g.gammaSlider = widget.NewSlider(1.0, 4.0)
	g.gammaSlider.Step = 0.1
	g.gammaSlider.Value = 2.8
	g.gammaSlider.OnChanged = func(v float64) { g.gammaValLbl.SetText(fmt.Sprintf("%.1f", v)) }

	presetGrid := container.NewGridWithColumns(5)
	for _, pct := range []int{0, 25, 50, 75, 100} {
		p := pct
		presetGrid.Add(widget.NewButton(fmt.Sprintf("%d%%", p), func() {
			g.globalSlider.SetValue(float64(p * 255 / 100))
			go g.applyBrightnessAndGamma(false)
		}))
	}

	applyBtn := widget.NewButtonWithIcon(i18n.T("bright.apply"), icCheck.onLight(), func() {
		go g.applyBrightnessAndGamma(false)
	})
	applyBtn.Importance = widget.HighImportance

	saveBtn := widget.NewButtonWithIcon(i18n.T("bright.apply_save"), icSave.secondary(), func() {
		go g.applyBrightnessAndGamma(true)
	})

	sliderRow := func(name string, s *widget.Slider, val *widget.Label) fyne.CanvasObject {
		return container.NewBorder(
			nil, nil,
			withMinWidth(180, widget.NewLabel(name)),
			withMinWidth(96, val),
			s,
		)
	}

	lumSection := sectionPanel(i18n.T("bright.luminance"), vstack(12,
		sliderRow(i18n.T("bright.global"), g.globalSlider, g.globalValLbl),
		labeledField(i18n.T("bright.presets"), presetGrid),
	))

	rgbSection := sectionPanel(i18n.T("bright.rgb_section"), vstack(8,
		sliderRow(i18n.T("bright.red"), g.redSlider, g.redValLbl),
		sliderRow(i18n.T("bright.green"), g.greenSlider, g.greenValLbl),
		sliderRow(i18n.T("bright.blue"), g.blueSlider, g.blueValLbl),
		sliderRow(i18n.T("bright.vred"), g.vredSlider, g.vredValLbl),
		padded(4, 0, 4, 0, hairlineH()),
		sliderRow(i18n.T("bright.gamma"), g.gammaSlider, g.gammaValLbl),
	))

	return pageShell(
		i18n.T("bright.title"),
		i18n.T("bright.subtitle"),
		hstack(8, saveBtn, applyBtn),
		container.NewVScroll(vstack(16, lumSection, rgbSection)),
	)
}

func (g *App) buildScreenTab() fyne.CanvasObject {
	g.screenModeLbl = widget.NewLabel(i18n.Tf("control.current_mode", mars.ControlNormal.String()))
	g.screenModeLbl.Importance = widget.LowImportance
	g.testModeLbl = widget.NewLabel(i18n.Tf("control.current_test", mars.TestModeNormal.String()))
	g.testModeLbl.Importance = widget.LowImportance

	g.modeNormalCard = newTallyCard(i18n.T("control.mode_normal"), "0x00 · Live output", colSuccess, func() {
		go g.setControlMode(mars.ControlNormal)
	})
	g.modeFreezeCard = newTallyCard(i18n.T("control.mode_freeze"), "0xFF · Frame hold", colWarning, func() {
		go g.setControlMode(mars.ControlFreeze)
	})
	g.modeBlackCard = newTallyCard(i18n.T("control.mode_blackout"), "0xFF · Output cut", colDanger, func() {
		go g.setControlMode(mars.ControlBlackout)
	})
	g.syncControlModeCards(g.activeCtrlMode)

	modeSection := sectionPanel(i18n.T("control.output_section"), vstack(12,
		g.screenModeLbl,
		container.NewGridWithColumns(3, g.modeNormalCard, g.modeFreezeCard, g.modeBlackCard),
	))

	patterns := []struct {
		key  string
		mode mars.TestMode
	}{
		{"control.pat.off", mars.TestModeNormal},
		{"control.pat.red", mars.TestModeRed},
		{"control.pat.green", mars.TestModeGreen},
		{"control.pat.blue", mars.TestModeBlue},
		{"control.pat.white", mars.TestModeWhite},
		{"control.pat.hline", mars.TestModeHorizonLine},
		{"control.pat.vline", mars.TestModeVerticalLine},
		{"control.pat.diag", mars.TestModeInclineLine},
		{"control.pat.gray", mars.TestModeGrayIncrease},
		{"control.pat.aging", mars.TestModeAge},
	}
	g.testPatBtns = make(map[mars.TestMode]*widget.Button, len(patterns))
	patGrid := container.NewGridWithColumns(5)
	for _, pat := range patterns {
		p := pat
		btn := widget.NewButton(i18n.T(p.key), func() {
			go g.setTestMode(p.mode)
		})
		g.testPatBtns[p.mode] = btn
		patGrid.Add(btn)
	}
	g.syncTestPatternBtns(g.activeTestMode)

	testSection := sectionPanel(i18n.T("control.hw_test_section"), vstack(12,
		g.testModeLbl,
		patGrid,
	))

	launchGridBtn := widget.NewButtonWithIcon(i18n.T("control.launch_grid"), icScreen.onLight(), func() {
		OpenTestToolWindow(g.fyneApp, TestToolOptions{Pattern: "grid", CabWidth: 256, CabHeight: 256})
	})
	launchGridBtn.Importance = widget.HighImportance
	launchFSBtn := widget.NewButtonWithIcon(i18n.T("control.launch_smpte"), icTestTool.secondary(), func() {
		OpenTestToolWindow(g.fyneApp, TestToolOptions{Fullscreen: true, Pattern: "bars", CabWidth: 256, CabHeight: 256})
	})
	launchAgingBtn := widget.NewButtonWithIcon(i18n.T("control.launch_aging"), icBrightness.secondary(), func() {
		OpenTestToolWindow(g.fyneApp, TestToolOptions{Pattern: "aging", CabWidth: 256, CabHeight: 256})
	})

	softDesc := widget.NewLabel(i18n.T("control.soft_desc"))
	softDesc.Wrapping = fyne.TextWrapWord
	softDesc.Importance = widget.LowImportance

	softSection := sectionPanel(i18n.T("control.soft_section"), vstack(12,
		softDesc,
		container.NewGridWithColumns(3, launchGridBtn, launchFSBtn, launchAgingBtn),
	))

	return pageShell(
		i18n.T("control.title"),
		i18n.T("control.subtitle"),
		nil,
		container.NewVScroll(vstack(16, modeSection, testSection, softSection)),
	)
}

func (g *App) syncControlModeCards(mode mars.ControlMode) {
	g.activeCtrlMode = mode
	if g.modeNormalCard != nil {
		g.modeNormalCard.SetActive(mode == mars.ControlNormal)
	}
	if g.modeFreezeCard != nil {
		g.modeFreezeCard.SetActive(mode == mars.ControlFreeze)
	}
	if g.modeBlackCard != nil {
		g.modeBlackCard.SetActive(mode == mars.ControlBlackout)
	}
}

func (g *App) syncTestPatternBtns(mode mars.TestMode) {
	g.activeTestMode = mode
	for m, btn := range g.testPatBtns {
		if m == mode {
			btn.Importance = widget.HighImportance
		} else {
			btn.Importance = widget.MediumImportance
		}
		btn.Refresh()
	}
}

func (g *App) buildDebugTab() fyne.CanvasObject {
	devTypes := []mars.DeviceType{
		mars.DeviceSender,
		mars.DeviceScanner,
		mars.DeviceFunctionCard,
		mars.DeviceDistributor,
	}
	devLabels := []string{
		i18n.T("debug.dev_sender"),
		i18n.T("debug.dev_scanner"),
		i18n.T("debug.dev_fc"),
		i18n.T("debug.dev_dist"),
	}
	devSel := widget.NewSelect(devLabels, nil)
	devSel.SetSelectedIndex(0)

	portEntry := widget.NewEntry()
	portEntry.TextStyle = fyne.TextStyle{Monospace: true}
	portEntry.SetText("0")
	cardEntry := widget.NewEntry()
	cardEntry.TextStyle = fyne.TextStyle{Monospace: true}
	cardEntry.SetText("0")
	addrEntry := widget.NewEntry()
	addrEntry.TextStyle = fyne.TextStyle{Monospace: true}
	addrEntry.SetText("0x00000000")
	lenOrHexEntry := widget.NewEntry()
	lenOrHexEntry.TextStyle = fyne.TextStyle{Monospace: true}
	lenOrHexEntry.SetText("32")

	type regPreset struct {
		key    string
		devIdx int
		addr   string
		length string
	}
	presets := []regPreset{
		{"debug.preset.s_info", 0, "0x00000000", "32"},
		{"debug.preset.s_dvi", 0, "0x02000000", "46"},
		{"debug.preset.r_info", 1, "0x00000000", "13"},
		{"debug.preset.r_bri", 1, "0x02000000", "27"},
		{"debug.preset.r_ctrl", 1, "0x02000100", "4"},
		{"debug.preset.r_mon", 1, "0x0A000000", "82"},
	}
	presetLabels := make([]string, len(presets))
	for i, p := range presets {
		presetLabels[i] = i18n.T(p.key)
	}
	var presetSel *widget.Select
	presetSel = widget.NewSelect(presetLabels, func(_ string) {
		idx := presetSel.SelectedIndex()
		if idx < 0 || idx >= len(presets) {
			return
		}
		p := presets[idx]
		devSel.SetSelectedIndex(p.devIdx)
		addrEntry.SetText(p.addr)
		lenOrHexEntry.SetText(p.length)
	})
	presetSel.PlaceHolder = i18n.T("debug.preset_ph")

	g.regOutEntry = monoEntry(6, "")
	g.logEntry = monoEntry(8, "")

	selectedDev := func() mars.DeviceType {
		idx := devSel.SelectedIndex()
		if idx >= 0 && idx < len(devTypes) {
			return devTypes[idx]
		}
		return mars.DeviceSender
	}

	readBtn := widget.NewButtonWithIcon(i18n.T("debug.read_btn"), icDownload.onLight(), func() {
		dev := selectedDev()
		port, _ := strconv.Atoi(strings.TrimSpace(portEntry.Text))
		card, _ := strconv.Atoi(strings.TrimSpace(cardEntry.Text))
		addr, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(addrEntry.Text)), "0x"), 16, 32)
		if err != nil {
			g.regOutEntry.SetText(i18n.Tf("debug.bad_addr", err.Error()))
			return
		}
		ln, err := strconv.ParseUint(strings.TrimSpace(lenOrHexEntry.Text), 0, 32)
		if err != nil || ln == 0 {
			g.regOutEntry.SetText(i18n.T("debug.bad_len"))
			return
		}
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			data, err := c.ReadReg(context.Background(), 0, dev, byte(port), uint16(card), uint32(addr), uint32(ln))
			fyne.Do(func() {
				if err != nil {
					g.regOutEntry.SetText("READ ERROR: " + err.Error())
					return
				}
				g.regOutEntry.SetText(fmt.Sprintf("READ %s port=%d card=%d addr=0x%08X (%d B):\n%s",
					dev, port, card, addr, len(data), hex.Dump(data)))
			})
		}()
	})
	readBtn.Importance = widget.HighImportance

	writeBtn := widget.NewButtonWithIcon(i18n.T("debug.write_btn"), icUpload.secondary(), func() {
		dev := selectedDev()
		port, _ := strconv.Atoi(strings.TrimSpace(portEntry.Text))
		card, _ := strconv.Atoi(strings.TrimSpace(cardEntry.Text))
		addr, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(addrEntry.Text)), "0x"), 16, 32)
		if err != nil {
			g.regOutEntry.SetText(i18n.Tf("debug.bad_addr", err.Error()))
			return
		}
		clean := strings.ReplaceAll(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(lenOrHexEntry.Text)), "0x"), " ", "")
		payload, err := hex.DecodeString(clean)
		if err != nil || len(payload) == 0 {
			g.regOutEntry.SetText(i18n.T("debug.bad_hex"))
			return
		}
		go func() {
			c := g.requireClient()
			if c == nil {
				return
			}
			err := c.WriteReg(context.Background(), 0, dev, byte(port), uint16(card), uint32(addr), payload)
			fyne.Do(func() {
				if err != nil {
					g.regOutEntry.SetText("WRITE ERROR: " + err.Error())
					return
				}
				g.regOutEntry.SetText(fmt.Sprintf("WROTE %d B -> %s port=%d card=%d addr=0x%08X: % X",
					len(payload), dev, port, card, addr, payload))
			})
		}()
	})

	clearLogBtn := widget.NewButton(i18n.T("debug.clear_log"), func() {
		g.logMu.Lock()
		g.logLines = nil
		g.logMu.Unlock()
		g.logEntry.SetText("")
	})

	controls := vstack(12,
		presetSel,
		container.NewGridWithColumns(5,
			labeledField(i18n.T("debug.device"), devSel),
			labeledField(i18n.T("common.port"), portEntry),
			labeledField(i18n.T("common.card"), cardEntry),
			labeledField(i18n.T("debug.addr"), addrEntry),
			labeledField(i18n.T("debug.len_hex"), lenOrHexEntry),
		),
		container.NewHBox(readBtn, writeBtn, layout.NewSpacer(), clearLogBtn),
	)

	split := container.NewVSplit(
		sectionPanelFill(i18n.T("debug.resp_sec"), nil, g.regOutEntry),
		sectionPanelFill(i18n.T("debug.trace_sec"), nil, g.logEntry),
	)
	split.Offset = 0.42

	body := container.NewBorder(padded(0, 0, 12, 0, controls), nil, nil, nil, split)
	return pageShell(i18n.T("debug.title"), i18n.T("debug.subtitle"), nil, body)
}

func (g *App) scanDevices(preferURI string) {
	fyne.Do(func() {
		if g.scanBtn != nil {
			g.scanBtn.Disable()
		}
		if g.statusLbl != nil {
			g.statusLbl.SetText(i18n.T("status.scanning"))
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()

	eps := transport.DiscoverAll(ctx, transport.DiscoverOptions{
		IncludeDemo:       true,
		IncludeEthernetL2: true,
		LANTimeout:        700 * time.Millisecond,
	})

	names := make([]string, len(eps))
	selectedName := ""
	selectedURI := preferURI
	for i, ep := range eps {
		names[i] = ep.DisplayName()
		if preferURI != "" && ep.URI == preferURI {
			selectedName = names[i]
		} else if selectedName == "" && ep.NovaLikely && ep.Kind != transport.KindDemo {
			selectedName = names[i]
			selectedURI = ep.URI
		}
	}
	if selectedName == "" && len(eps) > 0 {
		for i, ep := range eps {
			if ep.Kind == transport.KindDemo {
				selectedName = names[i]
				selectedURI = ep.URI
				break
			}
		}
	}

	g.mu.Lock()
	g.endpoints = eps
	if selectedURI != "" {
		g.currentURI = selectedURI
	}
	g.mu.Unlock()

	fyne.Do(func() {
		g.epSelect.Options = names
		if selectedName != "" {
			g.epSelect.SetSelected(selectedName)
		}
		if selectedURI != "" {
			g.uriEntry.SetText(selectedURI)
		}
		g.scanBtn.Enable()
		if !g.isConnected() {
			g.statusLbl.SetText(i18n.Tf("status.found", len(eps)))
		}
	})
}

func (g *App) isConnected() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.client != nil
}

func (g *App) getClient() *mars.Client {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.client
}

func (g *App) connect() {
	uri := strings.TrimSpace(g.uriEntry.Text)
	if uri == "" {
		uri = "demo://msd300"
	}
	g.connectBtn.Disable()
	g.statusLbl.SetText(i18n.Tf("status.connecting", uri))

	go func() {
		rwc, ep, err := transport.OpenURI(uri)
		if err != nil {
			fyne.Do(func() {
				g.connectBtn.Enable()
				g.statusLbl.SetText(i18n.Tf("status.error", err.Error()))
				dialog.ShowError(err, g.win)
			})
			return
		}

		c := mars.NewClient(rwc, mars.WithTrace(g.appendTrace))
		g.mu.Lock()
		g.client = c
		g.endpoint = ep
		g.currentURI = uri
		g.mu.Unlock()

		fyne.Do(func() {
			g.connectBtn.SetText(i18n.T("top.disconnect"))
			g.connectBtn.SetIcon(icUnplug.secondary())
			g.connectBtn.Importance = widget.MediumImportance
			g.connectBtn.Enable()
			g.connectBtn.Refresh()
			if g.topChrome != nil {
				g.topChrome.Refresh()
			}
			g.setConnectionDots(true)
		})

		g.refreshAll()
		g.readTopologyFromHW()
	}()
}

func (g *App) disconnect() {
	g.stopMonitorLoop()
	g.mu.Lock()
	c := g.client
	g.client = nil
	g.sender = nil
	g.scanners = nil
	g.diags = nil
	g.autoPollOn = false
	g.targetChoices = []cardTarget{
		{broadcast: true, port: mars.BroadcastPortAddr, card: mars.BroadcastScannerAddr},
	}
	g.targetIdx = 0
	g.mu.Unlock()
	if c != nil {
		_ = c.Close()
	}
	fyne.Do(func() {
		if g.connectBtn != nil {
			g.connectBtn.SetText(i18n.T("top.connect"))
			g.connectBtn.SetIcon(icPlug.onLight())
			g.connectBtn.Importance = widget.HighImportance
			g.connectBtn.Refresh()
			if g.topChrome != nil {
				g.topChrome.Refresh()
			}
		}
		g.setConnectionDots(false)
		if g.statusLbl != nil {
			g.statusLbl.SetText(i18n.T("status.offline"))
		}
		if g.overviewWallCanvas != nil {
			g.overviewWallCanvas.SetTopology(nil, -1)
		}
		if g.senderMetricsBox != nil {
			g.senderMetricsBox.Hide()
		}
		if g.senderEmptyBox != nil {
			g.senderEmptyBox.Show()
		}
		if g.scannerTable != nil {
			g.scannerTable.Hide()
			g.scannerTable.Refresh()
		}
		if g.cardsEmptyLbl != nil {
			g.cardsEmptyLbl.Show()
		}
		if g.monTable != nil {
			g.monTable.Hide()
			g.monTable.Refresh()
		}
		if g.monEmptyLbl != nil {
			g.monEmptyLbl.Show()
		}
		if g.monHeaderLbl != nil {
			g.monHeaderLbl.SetText(i18n.T("mon.idle"))
		}
		if g.autoPollChk != nil {
			g.autoPollChk.SetChecked(false)
		}
		if g.targetSelect != nil {
			g.targetSelect.Options = []string{i18n.T("target.broadcast")}
			g.targetSelect.SetSelectedIndex(0)
		}
	})
}

func (g *App) refreshAll() {
	c := g.getClient()
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	sender, err := c.ProbeSender(ctx, 0)
	if err != nil {
		fyne.Do(func() {
			g.statusLbl.SetText(i18n.Tf("status.probe_err", err.Error()))
		})
		return
	}
	scanners := c.DiscoverScanners(ctx, 0, sender.PortCount, 16)
	diags := make([]*mars.ScannerDiagnostics, 0, len(scanners))
	for _, sc := range scanners {
		if d, err := c.ReadScannerDiagnostics(ctx, 0, sc.PortAddr, sc.ScanBoardAddr); err == nil {
			d.ModelName = sc.ModelName
			diags = append(diags, d)
		}
	}
	g.alerts.Evaluate(sender, diags, nil)

	g.mu.Lock()
	g.sender = sender
	g.scanners = scanners
	g.diags = diags
	ep := g.endpoint
	g.mu.Unlock()

	fyne.Do(func() {
		g.applyTelemetrySnapshot(ep, sender, scanners, diags)
	})
}

func (g *App) applyTelemetrySnapshot(ep transport.Endpoint, sender *mars.SenderInfo, scanners []*mars.ScannerInfo, diags []*mars.ScannerDiagnostics) {
	if sender == nil {
		return
	}
	dviVal := i18n.T("common.no_signal")
	dviMeta := "DVI"
	dviDot := colTextMuted
	dviStr := dviVal
	if sender.DVISignal {
		dviVal = fmt.Sprintf("%d×%d", sender.DVIWidth, sender.DVIHeight)
		dviMeta = fmt.Sprintf("%.2f Hz · DVI", sender.DVIFieldRateHz)
		dviDot = colSuccess
		dviStr = i18n.Tf("common.signal_active", sender.DVIWidth, sender.DVIHeight, sender.DVIFieldRateHz)
	}
	tempStr := i18n.T("common.na")
	tempMeta := i18n.T("devices.metric.sensors_none")
	if sender.TempValid {
		tempStr = fmt.Sprintf("%.1f °C", sender.TemperatureC)
		if sender.HumidityValid {
			tempMeta = fmt.Sprintf("%.0f%% RH", sender.HumidityPct)
		} else {
			tempMeta = i18n.T("devices.sender_sensor")
		}
	} else {
		// Fall back to peak receiving-card temperature when controller has no onboard sensor (e.g. MSD300).
		var peak float64
		var peakOK bool
		for _, sc := range scanners {
			if sc.Monitor.TempValid && (!peakOK || sc.Monitor.TemperatureC > peak) {
				peak = sc.Monitor.TemperatureC
				peakOK = true
			}
		}
		if peakOK {
			tempStr = fmt.Sprintf("%.1f °C", peak)
			tempMeta = i18n.T("devices.peak_card_temp")
		}
	}
	if sender.RTC != "" {
		tempMeta = sender.RTC
	}

	activeAlarms := g.alerts.ActiveAlerts()
	alarmText := i18n.T("mon.all_clear")
	if len(activeAlarms) > 0 {
		var sb strings.Builder
		sb.WriteString(i18n.Tf("mon.active_alarms", len(activeAlarms)) + "\n")
		for _, a := range activeAlarms {
			fmt.Fprintf(&sb, "[%s] %s (%s): %s\n", strings.ToUpper(string(a.Severity)), a.Source, a.Code, a.Message)
		}
		alarmText = strings.TrimSpace(sb.String())
	}

	choices := make([]cardTarget, 0, len(scanners)+1)
	choices = append(choices, cardTarget{
		broadcast: true,
		port:      mars.BroadcastPortAddr,
		card:      mars.BroadcastScannerAddr,
	})
	targetOpts := make([]string, 0, len(scanners)+1)
	targetOpts = append(targetOpts, i18n.T("target.broadcast"))
	for _, sc := range scanners {
		choices = append(choices, cardTarget{
			port:  sc.PortAddr,
			card:  sc.ScanBoardAddr,
			model: sc.ModelName,
		})
		targetOpts = append(targetOpts, i18n.Tf("target.card", sc.PortAddr, sc.ScanBoardAddr, sc.ModelName))
	}

	g.mu.Lock()
	g.targetChoices = choices
	if g.targetIdx >= len(choices) {
		g.targetIdx = 0
	}
	selIdx := g.targetIdx
	g.mu.Unlock()

	g.statusLbl.SetText(i18n.Tf("status.connected", ep.URI, sender.ModelName, len(scanners)))
	shortModel := sender.ModelName
	if idx := strings.Index(shortModel, " / "); idx > 0 {
		shortModel = shortModel[:idx]
	}
	g.statModel.set(shortModel, fmt.Sprintf("ID 0x%04X · Proto 0x%04X", sender.ModelID, sender.ProtocolVer), nil)
	g.statDVI.set(dviVal, dviMeta, dviDot)
	g.statCards.set(fmt.Sprintf("%d", len(scanners)), i18n.Tf("devices.ports_meta", sender.PortCount, sender.PortLinkMask), nil)
	g.statThermal.set(tempStr, tempMeta, nil)
	g.senderEmptyBox.Hide()
	g.senderMetricsBox.Show()

	if len(scanners) > 0 {
		g.cardsEmptyLbl.Hide()
		g.scannerTable.Show()
	} else {
		g.scannerTable.Hide()
		g.cardsEmptyLbl.Show()
	}
	g.scannerTable.Refresh()

	if len(diags) > 0 {
		g.monEmptyLbl.Hide()
		g.monTable.Show()
	} else {
		g.monTable.Hide()
		g.monEmptyLbl.Show()
	}
	g.monTable.Refresh()

	g.monHeaderLbl.SetText(i18n.Tf("mon.header_fmt", time.Now().Format("15:04:05"), sender.ModelName, dviStr, tempStr))
	if g.alertLogEntry != nil {
		g.alertLogEntry.SetText(alarmText)
	}

	g.targetSelect.Options = targetOpts
	g.targetSelect.SetSelectedIndex(selIdx)

	if len(scanners) > 0 {
		sc0 := scanners[0]
		g.globalSlider.SetValue(float64(sc0.Brightness.Global))
		g.redSlider.SetValue(float64(sc0.Brightness.Red))
		g.greenSlider.SetValue(float64(sc0.Brightness.Green))
		g.blueSlider.SetValue(float64(sc0.Brightness.Blue))
		g.vredSlider.SetValue(float64(sc0.Brightness.VRed))
		if sc0.Gamma >= 1.0 && sc0.Gamma <= 4.0 {
			g.gammaSlider.SetValue(sc0.Gamma)
		}
		g.screenModeLbl.SetText(i18n.Tf("control.current_mode", sc0.ControlMode.String()))
		g.testModeLbl.SetText(i18n.Tf("control.current_test", sc0.TestMode.String()))
		g.syncControlModeCards(sc0.ControlMode)
		g.syncTestPatternBtns(sc0.TestMode)
	}
}

func (g *App) selectedPortCard() (byte, uint16) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.targetIdx >= 0 && g.targetIdx < len(g.targetChoices) {
		t := g.targetChoices[g.targetIdx]
		return t.port, t.card
	}
	return mars.BroadcastPortAddr, mars.BroadcastScannerAddr
}

func (g *App) applyBrightnessAndGamma(save bool) {
	c := g.requireClient()
	if c == nil {
		return
	}
	port, card := g.selectedPortCard()
	bi := mars.BrightnessInfo{
		Global: byte(g.globalSlider.Value),
		Red:    byte(g.redSlider.Value),
		Green:  byte(g.greenSlider.Value),
		Blue:   byte(g.blueSlider.Value),
		VRed:   byte(g.vredSlider.Value),
	}
	gamma := g.gammaSlider.Value

	ctx := context.Background()
	if err := c.SetBrightness(ctx, 0, port, card, bi); err != nil {
		fyne.Do(func() { dialog.ShowError(err, g.win) })
		return
	}
	if err := c.SetGamma(ctx, 0, port, card, gamma); err != nil {
		fyne.Do(func() { dialog.ShowError(err, g.win) })
		return
	}
	if save {
		if err := c.SaveScannerParams(ctx, 0, port, card); err != nil {
			fyne.Do(func() { dialog.ShowError(err, g.win) })
			return
		}
	}
	g.refreshAll()
}

func (g *App) setControlMode(mode mars.ControlMode) {
	c := g.requireClient()
	if c == nil {
		return
	}
	port, card := g.selectedPortCard()
	if err := c.SetControlMode(context.Background(), 0, port, card, mode); err != nil {
		fyne.Do(func() { dialog.ShowError(err, g.win) })
		return
	}
	fyne.Do(func() {
		g.screenModeLbl.SetText(i18n.Tf("control.current_mode", mode.String()))
		g.syncControlModeCards(mode)
	})
	g.refreshAll()
}

func (g *App) setTestMode(mode mars.TestMode) {
	c := g.requireClient()
	if c == nil {
		return
	}
	port, card := g.selectedPortCard()
	if err := c.SetTestMode(context.Background(), 0, port, card, mode); err != nil {
		fyne.Do(func() { dialog.ShowError(err, g.win) })
		return
	}
	fyne.Do(func() {
		g.testModeLbl.SetText(i18n.Tf("control.current_test", mode.String()))
		g.syncTestPatternBtns(mode)
	})
	g.refreshAll()
}

func (g *App) saveHardware(sender, scanner bool) {
	c := g.requireClient()
	if c == nil {
		return
	}
	ctx := context.Background()
	if sender {
		if err := c.SaveSenderParams(ctx, 0); err != nil {
			fyne.Do(func() { dialog.ShowError(err, g.win) })
			return
		}
	}
	g.mu.Lock()
	hasScanners := len(g.scanners) > 0
	g.mu.Unlock()
	if scanner && hasScanners {
		port, card := g.selectedPortCard()
		if err := c.SaveScannerParams(ctx, 0, port, card); err != nil {
			fyne.Do(func() { dialog.ShowError(err, g.win) })
			return
		}
	}
	fyne.Do(func() {
		dialog.ShowInformation(i18n.T("common.saved_flash_title"), i18n.T("common.saved_flash_msg"), g.win)
	})
}

func (g *App) toggleAPIServer() {
	g.mu.Lock()
	srv := g.apiSrv
	g.mu.Unlock()

	if srv != nil {
		g.stopAPIServer()
		return
	}

	newSrv := api.NewServer(api.DefaultListenAddr, cli.Version, func() (*mars.Client, transport.Endpoint) {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.client, g.endpoint
	})
	bound, err := newSrv.Start()
	if err != nil {
		dialog.ShowError(err, g.win)
		return
	}
	g.mu.Lock()
	g.apiSrv = newSrv
	g.apiBound = bound
	g.mu.Unlock()

	port := bound
	if parts := strings.Split(bound, ":"); len(parts) > 1 {
		port = parts[len(parts)-1]
	}
	g.apiBtn.SetText(i18n.Tf("top.api_on", port))
	g.apiBtn.SetIcon(icAPI.onLight())
	g.apiBtn.Importance = widget.SuccessImportance
	g.apiBtn.Refresh()
	if g.topChrome != nil {
		g.topChrome.Refresh()
	}
	g.statusLbl.SetText(i18n.Tf("status.api_listen", bound, bound))
}

func (g *App) stopAPIServer() {
	g.mu.Lock()
	srv := g.apiSrv
	g.apiSrv = nil
	g.apiBound = ""
	g.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = srv.Stop(ctx)
		cancel()
	}
	fyne.Do(func() {
		if g.apiBtn != nil {
			g.apiBtn.SetText(i18n.T("top.api_off"))
			g.apiBtn.SetIcon(icAPI.secondary())
			g.apiBtn.Importance = widget.MediumImportance
			g.apiBtn.Refresh()
			if g.topChrome != nil {
				g.topChrome.Refresh()
			}
		}
	})
}

func (g *App) startMonitorLoop() {
	g.stopMonitorLoop()
	stop := make(chan struct{})
	g.mu.Lock()
	g.stopMon = stop
	g.autoPollOn = true
	g.mu.Unlock()

	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if g.isConnected() {
					g.refreshAll()
				}
			}
		}
	}()
}

func (g *App) stopMonitorLoop() {
	g.mu.Lock()
	if g.stopMon != nil {
		close(g.stopMon)
		g.stopMon = nil
	}
	g.autoPollOn = false
	g.mu.Unlock()
}

func (g *App) appendTrace(ev mars.TraceEvent) {
	line := fmt.Sprintf("[%s] %s (%2dB) % X", ev.Timestamp.Format("15:04:05.000"), ev.Direction, len(ev.Raw), ev.Raw)
	g.logMu.Lock()
	g.logLines = append(g.logLines, line)
	if len(g.logLines) > 120 {
		g.logLines = g.logLines[len(g.logLines)-120:]
	}
	text := strings.Join(g.logLines, "\n")
	g.logMu.Unlock()

	g.mu.Lock()
	srv := g.apiSrv
	g.mu.Unlock()
	if srv != nil {
		srv.BroadcastEvent("trace", map[string]any{
			"direction": ev.Direction,
			"hex":       fmt.Sprintf("% X", ev.Raw),
		})
	}

	fyne.Do(func() {
		if g.logEntry != nil {
			g.logEntry.SetText(text)
		}
	})
}
