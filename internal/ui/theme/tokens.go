// Package theme holds FastView's design tokens: colors, metrics, faces.
// Palette: warm dark walnut + honey + parchment. Deep near-black surfaces,
// warm white text, and the signature honey-gold accent.
package theme

import (
	"image/color"

	"gioui.org/font"
	"gioui.org/unit"
)

var (
	Bg        = color.NRGBA{R: 0x12, G: 0x11, B: 0x10, A: 0xFF} // window background (warm black)
	Surface   = color.NRGBA{R: 0x1A, G: 0x18, B: 0x15, A: 0xFF} // panels, sidebar, toolbar (dark charcoal)
	SurfaceHi = color.NRGBA{R: 0x24, G: 0x21, B: 0x1D, A: 0xFF} // hover, selected tint (warm gray)
	Border    = color.NRGBA{R: 0x39, G: 0x34, B: 0x2D, A: 0xFF} // hairlines, input outlines (brown gray)
	Text      = color.NRGBA{R: 0xF3, G: 0xEE, B: 0xE5, A: 0xFF} // primary text (warm white)
	TextDim   = color.NRGBA{R: 0xB8, G: 0xAE, B: 0xA0, A: 0xFF} // secondary text (sand)
	TextFaint = color.NRGBA{R: 0x7A, G: 0x70, B: 0x68, A: 0xFF} // disabled, placeholders, NULL
	Accent    = color.NRGBA{R: 0xF4, G: 0xC9, B: 0x5D, A: 0xFF} // selection, focus, sort active (honey gold)
	Error     = color.NRGBA{R: 0xD8, G: 0x75, B: 0x5F, A: 0xFF} // muted coral
	Warn      = color.NRGBA{R: 0xFF, G: 0xD6, B: 0x6B, A: 0xFF} // golden yellow
	Ok        = color.NRGBA{R: 0x6F, G: 0xA6, B: 0x6A, A: 0xFF} // warm green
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
