package gui

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"github.com/novalct-linux/novalct/internal/i18n"
	"github.com/novalct-linux/novalct/pkg/mars"
	"github.com/novalct-linux/novalct/pkg/transport"
)

func TestGUIShellAndLanguageSwitch(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	initFyneLocales()
	a.Settings().SetTheme(newStudioTheme())
	i18n.Set(i18n.LangRU)

	w := a.NewWindow("test")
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

	// Connect to built-in Demo MSD300 simulator to test populated state.
	rwc, ep, err := transport.OpenURI("demo://msd300")
	if err != nil {
		t.Fatalf("open demo: %v", err)
	}
	client := mars.NewClient(rwc)
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	sender, err := client.ProbeSender(ctx, 0)
	if err != nil {
		t.Fatalf("probe demo sender: %v", err)
	}
	scanners := client.DiscoverScanners(ctx, 0, sender.PortCount, 16)
	diags := make([]*mars.ScannerDiagnostics, 0, len(scanners))
	for _, sc := range scanners {
		if d, err := client.ReadScannerDiagnostics(ctx, 0, sc.PortAddr, sc.ScanBoardAddr); err == nil {
			d.ModelName = sc.ModelName
			diags = append(diags, d)
		}
	}
	topo, err := client.ReadScreenTopology(ctx, 0)
	if err != nil {
		t.Fatalf("read topology: %v", err)
	}

	g.mu.Lock()
	g.client = client
	g.endpoint = ep
	g.endpoints = []transport.Endpoint{ep}
	g.currentURI = ep.URI
	g.sender = sender
	g.scanners = scanners
	g.diags = diags
	g.topo = topo
	g.mu.Unlock()

	g.restoreUIState()
	if g.syncTopoUI != nil {
		g.syncTopoUI(0)
	}

	allPages := []pageID{
		pageDevices, pageMonitoring, pagePeripherals, pageScreen,
		pageRCFGX, pageDVI, pageSmartSet, pageChipLib,
		pageBrightness, pageControl, pageCalibration, pageFirmware, pageDebugger,
	}

	shotDir := os.Getenv("NOVALCT_DUMP_SHOTS")
	dump := func(name string) {
		if shotDir == "" {
			return
		}
		_ = os.MkdirAll(shotDir, 0o755)
		img := w.Canvas().Capture()
		f, err := os.Create(filepath.Join(shotDir, name+".png"))
		if err != nil {
			t.Fatalf("create shot %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode shot %s: %v", name, err)
		}
	}

	for _, pid := range allPages {
		g.selectPage(pid)
		if g.activePage != pid {
			t.Fatalf("expected active page %s, got %s", pid, g.activePage)
		}
		if ms := w.Content().MinSize(); ms.Width > 1280 {
			t.Errorf("RU page %s min width %.0f exceeds 1280px", pid, ms.Width)
		}
	}

	// Capture representative Russian screens at 1280x820.
	for _, pid := range []pageID{pageDevices, pageScreen, pageRCFGX, pageBrightness, pageControl, pageCalibration, pageSmartSet, pageMonitoring, pageFirmware, pagePeripherals} {
		g.selectPage(pid)
		dump("ru_" + string(pid))
	}

	// Live switch to English and verify state preservation.
	g.selectPage(pageDevices)
	g.switchLanguage(i18n.LangEN)
	if i18n.Current() != i18n.LangEN {
		t.Fatalf("expected EN after switch, got %s", i18n.Current())
	}
	if !g.isConnected() {
		t.Fatalf("connection lost after language switch")
	}
	if g.activePage != pageDevices {
		t.Fatalf("active page lost after switch: %s", g.activePage)
	}
	for _, pid := range allPages {
		g.selectPage(pid)
		if ms := w.Content().MinSize(); ms.Width > 1280 {
			t.Errorf("EN page %s min width %.0f exceeds 1280px", pid, ms.Width)
		}
	}
	for _, pid := range []pageID{pageDevices, pageScreen, pageControl, pageCalibration} {
		g.selectPage(pid)
		dump("en_" + string(pid))
	}
}
