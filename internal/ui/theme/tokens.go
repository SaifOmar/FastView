// Package theme holds FastView's design tokens: colors, metrics, faces.
// Palette aligned with the Hermes agent harness dark scheme: deep blue-black
// surfaces, soft slate text, and the signature indigo/blue accent.
package theme

import (
	"image/color"

	"gioui.org/font"
	"gioui.org/unit"
)

var (
	Bg        = color.NRGBA{R: 0x0F, G: 0x11, B: 0x16, A: 0xFF} // window background (deepest)
	Surface   = color.NRGBA{R: 0x15, G: 0x18, B: 0x1F, A: 0xFF} // panels, sidebar, toolbar
	SurfaceHi = color.NRGBA{R: 0x1D, G: 0x22, B: 0x2D, A: 0xFF} // hover, selected tint
	Border    = color.NRGBA{R: 0x27, G: 0x2D, B: 0x3A, A: 0xFF} // hairlines, input outlines
	Text      = color.NRGBA{R: 0xE7, G: 0xEA, B: 0xF0, A: 0xFF} // primary text
	TextDim   = color.NRGBA{R: 0x9B, G: 0xA6, B: 0xBA, A: 0xFF} // secondary text
	TextFaint = color.NRGBA{R: 0x5A, G: 0x66, B: 0x7C, A: 0xFF} // disabled, placeholders, NULL
	Accent    = color.NRGBA{R: 0x5B, G: 0x8D, B: 0xF7, A: 0xFF} // selection, focus, sort active
	Error     = color.NRGBA{R: 0xF8, G: 0x71, B: 0x71, A: 0xFF}
	Warn      = color.NRGBA{R: 0xFB, G: 0xBF, B: 0x24, A: 0xFF}
	Ok        = color.NRGBA{R: 0x34, G: 0xD3, B: 0x99, A: 0xFF}
)

// Metrics: fixed region sizes per ui.md §1/§3. The grid flexes; these don't.
const (
	ToolbarH     = unit.Dp(48)
	SidebarW     = unit.Dp(280)
	StatusbarH   = unit.Dp(28)
	RowDetailW   = unit.Dp(320)
	GridRowH     = unit.Dp(28)
	GridHeaderH  = unit.Dp(28)
	SidebarItemH = unit.Dp(26)
	Radius       = unit.Dp(4) // inputs, buttons, modals — nothing else rounded
)

// Spacing grid: multiples of 4 only.
const (
	Sp4  = unit.Dp(4)
	Sp8  = unit.Dp(8)
	Sp12 = unit.Dp(12)
	Sp16 = unit.Dp(16)
	Sp24 = unit.Dp(24)
)

var (
	FaceSans = font.Font{}                    // zero value = theme default sans (Go Regular)
	FaceMono = font.Font{Typeface: "Go Mono"} // all data cells + row detail
)
