package gui

import (
	_ "embed"
	"fmt"

	"fyne.io/fyne/v2"
)

//go:embed assets/novalct-logo.png
var logoPNGBytes []byte

var appLogoRes = fyne.NewStaticResource("novalct-logo.png", logoPNGBytes)

// lineIcon stores SVG path primitives on a 24x24 grid drawn with a uniform 1.5px stroke.
type lineIcon struct {
	name string
	body string
}

func (ic lineIcon) tinted(hex string) fyne.Resource {
	svg := fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="%s" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">%s</svg>`,
		hex, ic.body,
	)
	return fyne.NewStaticResource(ic.name+"_"+hex+".svg", []byte(svg))
}

func (ic lineIcon) muted() fyne.Resource     { return ic.tinted("#85858b") }
func (ic lineIcon) secondary() fyne.Resource { return ic.tinted("#a1a1a6") }
func (ic lineIcon) primary() fyne.Resource   { return ic.tinted("#ededed") }
func (ic lineIcon) onLight() fyne.Resource   { return ic.tinted("#111113") }

var (
	// Navigation icons (16px optical, uniform 1.5px stroke)
	icDevices = lineIcon{
		name: "devices",
		body: `<rect x="2" y="3" width="20" height="14" rx="2"/><path d="M8 21h8M12 17v4"/>`,
	}
	icMonitoring = lineIcon{
		name: "monitoring",
		body: `<path d="M22 12h-4l-3 9L9 3l-3 9H2"/>`,
	}
	icPeripherals = lineIcon{
		name: "peripherals",
		body: `<rect x="4" y="4" width="16" height="16" rx="2"/><rect x="9" y="9" width="6" height="6"/><path d="M9 1v3M15 1v3M9 20v3M15 20v3M20 9h3M20 14h3M1 9h3M1 14h3"/>`,
	}
	icScreen = lineIcon{
		name: "screen",
		body: `<rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/>`,
	}
	icRCFGX = lineIcon{
		name: "rcfgx",
		body: `<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6M8 13h8M8 17h5"/>`,
	}
	icDVI = lineIcon{
		name: "dvi",
		body: `<rect x="2" y="6" width="20" height="12" rx="2"/><path d="M6 10h2M10 10h2M14 10h2M6 14h2M10 14h2M14 14h2M18 10v4"/>`,
	}
	icSmartSet = lineIcon{
		name: "smartset",
		body: `<path d="M4 21v-7M4 10V3M12 21v-9M12 8V3M20 21v-5M20 12V3M1 14h6M9 8h6M17 16h6"/>`,
	}
	icChipLib = lineIcon{
		name: "chiplib",
		body: `<path d="M12 2L2 7l10 5 10-5-10-5zM2 17l10 5 10-5M2 12l10 5 10-5"/>`,
	}
	icBrightness = lineIcon{
		name: "brightness",
		body: `<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41"/>`,
	}
	icControl = lineIcon{
		name: "control",
		body: `<rect x="2" y="4" width="20" height="16" rx="2"/><path d="M10 9l5 3-5 3V9z"/>`,
	}
	icCalibration = lineIcon{
		name: "calibration",
		body: `<circle cx="12" cy="12" r="9"/><path d="M22 12h-4M6 12H2M12 6V2M12 22v-4"/>`,
	}
	icFirmware = lineIcon{
		name: "firmware",
		body: `<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M17 8l-5-5-5 5M12 3v12"/>`,
	}
	icDebugger = lineIcon{
		name: "debugger",
		body: `<path d="M4 17l6-6-6-6M12 19h8"/>`,
	}

	// Utility & action icons
	icScan = lineIcon{
		name: "scan",
		body: `<circle cx="11" cy="11" r="7"/><path d="M21 21l-4.35-4.35"/>`,
	}
	icPlug = lineIcon{
		name: "plug",
		body: `<path d="M12 22v-5M9 8V2M15 8V2M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8z"/>`,
	}
	icUnplug = lineIcon{
		name: "unplug",
		body: `<path d="M18.36 6.64a9 9 0 1 1-12.73 0M12 2v10"/>`,
	}
	icRefresh = lineIcon{
		name: "refresh",
		body: `<path d="M23 4v6h-6M1 20v-6h6M3.51 9a9 9 0 0 1 14.85-3.36L23 10M1 14l4.64 4.36A9 9 0 0 0 20.49 15"/>`,
	}
	icSave = lineIcon{
		name: "save",
		body: `<path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2z"/><path d="M17 21v-8H7v8M7 3v5h8"/>`,
	}
	icTestTool = lineIcon{
		name: "testtool",
		body: `<path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7"/>`,
	}
	icAPI = lineIcon{
		name: "api",
		body: `<circle cx="12" cy="12" r="2"/><path d="M16.24 7.76a6 6 0 0 1 0 8.49M7.76 16.24a6 6 0 0 1 0-8.49M19.07 4.93a10 10 0 0 1 0 14.14M4.93 19.07a10 10 0 0 1 0-14.14"/>`,
	}
	icPlay = lineIcon{
		name: "play",
		body: `<path d="M6 4l14 8-14 8V4z"/>`,
	}
	icPause = lineIcon{
		name: "pause",
		body: `<rect x="6" y="4" width="4" height="16" rx="1"/><rect x="14" y="4" width="4" height="16" rx="1"/>`,
	}
	icStop = lineIcon{
		name: "stop",
		body: `<rect x="5" y="5" width="14" height="14" rx="2"/>`,
	}
	icDownload = lineIcon{
		name: "download",
		body: `<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M7 10l5 5 5-5M12 15V3"/>`,
	}
	icUpload = lineIcon{
		name: "upload",
		body: `<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4M17 8l-5-5-5 5M12 3v12"/>`,
	}
	icFolder = lineIcon{
		name: "folder",
		body: `<path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z"/>`,
	}
	icCheck = lineIcon{
		name: "check",
		body: `<path d="M20 6L9 17l-5-5"/>`,
	}
	icTrash = lineIcon{
		name: "trash",
		body: `<path d="M3 6h18M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>`,
	}
)
