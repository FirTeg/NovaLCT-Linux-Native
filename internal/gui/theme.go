package gui

import (
	"image/color"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// Pure graphite neutral ramp + NovaStar cobalt brand accent + toned semantic colors.
var (
	colDeepest       = color.NRGBA{R: 15, G: 15, B: 16, A: 255}    // #0F0F10 sidebar, top bar, status bar
	colCanvas        = color.NRGBA{R: 20, G: 20, B: 21, A: 255}    // #141415 page background
	colSurface       = color.NRGBA{R: 25, G: 25, B: 27, A: 255}    // #19191B cards & panels
	colRaised        = color.NRGBA{R: 35, G: 35, B: 37, A: 255}    // #232325 active nav row, inputs, buttons
	colWell          = color.NRGBA{R: 17, G: 17, B: 18, A: 255}    // #111112 recessed canvas & console wells
	colRowHeader     = color.NRGBA{R: 30, G: 30, B: 33, A: 255}    // #1E1E21 table header surface
	colHover         = color.NRGBA{R: 42, G: 42, B: 45, A: 255}    // #2A2A2D hover lift
	colPressed       = color.NRGBA{R: 50, G: 50, B: 54, A: 255}    // #323236 pressed step
	colDisabledBtn   = color.NRGBA{R: 28, G: 28, B: 30, A: 255}    // #1C1C1E disabled control
	colBorder        = color.NRGBA{R: 237, G: 237, B: 237, A: 21}  // primary text @ 8% hairline
	colBorderStrong  = color.NRGBA{R: 237, G: 237, B: 237, A: 36}  // active row / highlight hairline @ 14%
	colTextPrimary   = color.NRGBA{R: 237, G: 237, B: 237, A: 255} // #EDEDED primary ink
	colTextSecondary = color.NRGBA{R: 161, G: 161, B: 166, A: 255} // #A1A1A6 secondary ink
	colTextMuted     = color.NRGBA{R: 133, G: 133, B: 139, A: 255} // #85858B muted meta & icons
	colPrimaryFill   = color.NRGBA{R: 237, G: 237, B: 237, A: 255} // #EDEDED off-white primary CTA
	colOnPrimary     = color.NRGBA{R: 17, G: 17, B: 19, A: 255}    // #111113 dark ink on off-white CTA
	colAccent        = color.NRGBA{R: 59, G: 130, B: 246, A: 255}  // #3B82F6 NovaStar brand cobalt accent
	colAccentSoft    = color.NRGBA{R: 59, G: 130, B: 246, A: 42}   // subtle accent selection tint
	colSuccess       = color.NRGBA{R: 76, G: 195, B: 138, A: 255}  // #4CC38A live signal / OK tally
	colWarning       = color.NRGBA{R: 229, G: 161, B: 36, A: 255}  // #E5A124 freeze / caution tally
	colDanger        = color.NRGBA{R: 229, G: 72, B: 77, A: 255}   // #E5484D blackout / alarm tally
	colOnDarkBtn     = color.NRGBA{R: 12, G: 24, B: 18, A: 255}
	colOnWarnBtn     = color.NRGBA{R: 28, G: 19, B: 4, A: 255}
	colScrollBar     = color.NRGBA{R: 237, G: 237, B: 237, A: 46}
	colScrollTrack   = color.NRGBA{R: 15, G: 15, B: 16, A: 120}
	colShadow        = color.NRGBA{R: 0, G: 0, B: 0, A: 140}
)

type fontSet struct {
	regular  fyne.Resource
	medium   fyne.Resource
	mono     fyne.Resource
	monoBold fyne.Resource
}

var (
	fontsOnce sync.Once
	sysFonts  fontSet
)

func loadSystemFonts() fontSet {
	fontsOnce.Do(func() {
		targets := map[string]*fyne.Resource{
			"inter-regular.ttf":         &sysFonts.regular,
			"inter-medium.ttf":          &sysFonts.medium,
			"jetbrainsmono-regular.ttf": &sysFonts.mono,
			"jetbrainsmono-medium.ttf":  &sysFonts.monoBold,
		}
		var dirs []string
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			dirs = append(dirs, filepath.Join(home, ".local", "share", "fonts"))
		}
		dirs = append(dirs, "/usr/local/share/fonts", "/usr/share/fonts")

		remaining := len(targets)
		for _, root := range dirs {
			if remaining == 0 {
				break
			}
			_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d == nil || d.IsDir() {
					return nil
				}
				slot, ok := targets[strings.ToLower(d.Name())]
				if !ok || *slot != nil {
					return nil
				}
				if data, rerr := os.ReadFile(p); rerr == nil && len(data) > 0 {
					*slot = fyne.NewStaticResource(d.Name(), data)
					remaining--
				}
				if remaining == 0 {
					return filepath.SkipAll
				}
				return nil
			})
		}
	})
	return sysFonts
}

type studioTheme struct {
	base  fyne.Theme
	fonts fontSet
}

func newStudioTheme() fyne.Theme {
	return studioTheme{
		base:  theme.DefaultTheme(),
		fonts: loadSystemFonts(),
	}
}

func (t studioTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameBackground:
		return colCanvas
	case theme.ColorNameHeaderBackground:
		return colDeepest
	case theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground:
		return colSurface
	case theme.ColorNameInputBackground:
		return colWell
	case theme.ColorNameInputBorder:
		return colBorderStrong
	case theme.ColorNameSeparator,
		theme.ColorNameInnerWindowBorder, theme.ColorNameInnerWindowBorderInactive:
		return colBorder
	case theme.ColorNameButton:
		return colRaised
	case theme.ColorNameDisabledButton:
		return colDisabledBtn
	case theme.ColorNameHover:
		return colHover
	case theme.ColorNamePressed:
		return colPressed
	case theme.ColorNameForeground:
		return colTextPrimary
	case theme.ColorNamePlaceHolder:
		return colTextMuted
	case theme.ColorNameDisabled:
		return colTextMuted
	case theme.ColorNamePrimary:
		return colPrimaryFill
	case theme.ColorNameHyperlink, theme.ColorNameFocus:
		return colAccent
	case theme.ColorNameSelection:
		return colAccentSoft
	case theme.ColorNameSuccess:
		return colSuccess
	case theme.ColorNameWarning:
		return colWarning
	case theme.ColorNameError:
		return colDanger
	case theme.ColorNameForegroundOnPrimary:
		return colOnPrimary
	case theme.ColorNameForegroundOnError:
		return color.White
	case theme.ColorNameForegroundOnSuccess:
		return colOnDarkBtn
	case theme.ColorNameForegroundOnWarning:
		return colOnWarnBtn
	case theme.ColorNameScrollBar:
		return colScrollBar
	case theme.ColorNameScrollBarBackground:
		return colScrollTrack
	case theme.ColorNameShadow:
		return colShadow
	default:
		return t.base.Color(name, theme.VariantDark)
	}
}

// Font maps Bold to weight 500 (Inter Medium / JetBrains Mono Medium) so hierarchy
// comes from size and contrast rather than heavy 700-900 strokes.
func (t studioTheme) Font(style fyne.TextStyle) fyne.Resource {
	if style.Monospace {
		if style.Bold && t.fonts.monoBold != nil {
			return t.fonts.monoBold
		}
		if t.fonts.mono != nil {
			return t.fonts.mono
		}
		return t.base.Font(style)
	}
	if style.Bold && t.fonts.medium != nil {
		return t.fonts.medium
	}
	if !style.Italic && t.fonts.regular != nil {
		return t.fonts.regular
	}
	return t.base.Font(style)
}

func (t studioTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return t.base.Icon(name)
}

func (t studioTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNamePadding:
		return 4
	case theme.SizeNameInnerPadding:
		return 8
	case theme.SizeNameText:
		return 13
	case theme.SizeNameHeadingText:
		return 22
	case theme.SizeNameSubHeadingText:
		return 14
	case theme.SizeNameCaptionText:
		return 12
	case theme.SizeNameInlineIcon:
		return 16
	case theme.SizeNameLineSpacing:
		return 4
	case theme.SizeNameButtonRadius, theme.SizeNameInputRadius, theme.SizeNameSelectionRadius:
		return 8
	case theme.SizeNameCardRadius, theme.SizeNameMenuRadius, theme.SizeNamePopupRadius:
		return 12
	case theme.SizeNameDialogRadius:
		return 16
	case theme.SizeNameSeparatorThickness, theme.SizeNameInputBorder:
		return 1
	case theme.SizeNameSplitThickness:
		return 4
	case theme.SizeNameScrollBar:
		return 8
	case theme.SizeNameScrollBarSmall:
		return 4
	case theme.SizeNameScrollBarRadius:
		return 4
	default:
		return t.base.Size(name)
	}
}
