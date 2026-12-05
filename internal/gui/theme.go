package gui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// Calibrated low-glare studio palette for LED control rooms.
var (
	colCanvas        = color.NRGBA{R: 16, G: 18, B: 22, A: 255}    // #101216
	colChrome        = color.NRGBA{R: 21, G: 24, B: 31, A: 255}    // #15181F
	colSurface       = color.NRGBA{R: 27, G: 31, B: 40, A: 255}    // #1B1F28
	colWell          = color.NRGBA{R: 12, G: 14, B: 18, A: 255}    // #0C0E12
	colBorder        = color.NRGBA{R: 40, G: 46, B: 58, A: 255}    // #282E3A
	colButton        = color.NRGBA{R: 34, G: 39, B: 51, A: 255}    // #222733
	colDisabledBtn   = color.NRGBA{R: 26, G: 30, B: 38, A: 255}    // #1A1E26
	colHover         = color.NRGBA{R: 42, G: 49, B: 64, A: 255}    // #2A3140
	colPressed       = color.NRGBA{R: 50, G: 59, B: 77, A: 255}    // #323B4D
	colTextPrimary   = color.NRGBA{R: 236, G: 239, B: 244, A: 255} // #ECEFF4
	colTextSecondary = color.NRGBA{R: 154, G: 164, B: 181, A: 255} // #9AA4B5
	colTextMuted     = color.NRGBA{R: 138, G: 149, B: 168, A: 255} // #8A95A8
	colTextDisabled  = color.NRGBA{R: 128, G: 140, B: 162, A: 255} // #808CA2 (>=4.6:1 AA on surfaces)
	colAccent        = color.NRGBA{R: 43, G: 138, B: 226, A: 255}  // #2B8AE2
	colFocus         = color.NRGBA{R: 82, G: 168, B: 255, A: 255}  // #52A8FF
	colSelection     = color.NRGBA{R: 43, G: 138, B: 226, A: 72}
	colSuccess       = color.NRGBA{R: 46, G: 189, B: 118, A: 255} // #2EBD76
	colWarning       = color.NRGBA{R: 229, G: 161, B: 36, A: 255} // #E5A124
	colDanger        = color.NRGBA{R: 224, G: 79, B: 95, A: 255}  // #E04F5F
	colOnDarkBtn     = color.NRGBA{R: 10, G: 22, B: 16, A: 255}
	colOnWarnBtn     = color.NRGBA{R: 28, G: 19, B: 4, A: 255}
	colScrollBar     = color.NRGBA{R: 62, G: 72, B: 90, A: 190}
	colScrollTrack   = color.NRGBA{R: 16, G: 18, B: 22, A: 140}
	colShadow        = color.NRGBA{R: 0, G: 0, B: 0, A: 120}
)

type studioTheme struct {
	base fyne.Theme
}

func newStudioTheme() fyne.Theme {
	return studioTheme{base: theme.DefaultTheme()}
}

func (t studioTheme) Color(name fyne.ThemeColorName, _ fyne.ThemeVariant) color.Color {
	switch name {
	case theme.ColorNameBackground:
		return colCanvas
	case theme.ColorNameHeaderBackground:
		return colChrome
	case theme.ColorNameMenuBackground, theme.ColorNameOverlayBackground:
		return colSurface
	case theme.ColorNameInputBackground:
		return colWell
	case theme.ColorNameInputBorder, theme.ColorNameSeparator,
		theme.ColorNameInnerWindowBorder, theme.ColorNameInnerWindowBorderInactive:
		return colBorder
	case theme.ColorNameButton:
		return colButton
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
		return colTextDisabled
	case theme.ColorNamePrimary, theme.ColorNameHyperlink:
		return colAccent
	case theme.ColorNameFocus:
		return colFocus
	case theme.ColorNameSelection:
		return colSelection
	case theme.ColorNameSuccess:
		return colSuccess
	case theme.ColorNameWarning:
		return colWarning
	case theme.ColorNameError:
		return colDanger
	case theme.ColorNameForegroundOnPrimary, theme.ColorNameForegroundOnError:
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

func (t studioTheme) Font(style fyne.TextStyle) fyne.Resource {
	return t.base.Font(style)
}

func (t studioTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return t.base.Icon(name)
}

func (t studioTheme) Size(name fyne.ThemeSizeName) float32 {
	switch name {
	case theme.SizeNamePadding:
		return 6
	case theme.SizeNameInnerPadding:
		return 9
	case theme.SizeNameText:
		return 13.5
	case theme.SizeNameHeadingText:
		return 19
	case theme.SizeNameSubHeadingText:
		return 14.5
	case theme.SizeNameCaptionText:
		return 11.5
	case theme.SizeNameInlineIcon:
		return 18
	case theme.SizeNameLineSpacing:
		return 4
	case theme.SizeNameButtonRadius, theme.SizeNameInputRadius, theme.SizeNameSelectionRadius:
		return 6
	case theme.SizeNameCardRadius, theme.SizeNameMenuRadius, theme.SizeNamePopupRadius:
		return 8
	case theme.SizeNameDialogRadius:
		return 10
	case theme.SizeNameSeparatorThickness, theme.SizeNameInputBorder:
		return 1
	case theme.SizeNameSplitThickness:
		return 4
	case theme.SizeNameScrollBar:
		return 10
	case theme.SizeNameScrollBarSmall:
		return 4
	case theme.SizeNameScrollBarRadius:
		return 5
	default:
		return t.base.Size(name)
	}
}
