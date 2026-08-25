// Type scale per .docs/ui.md §3. Sizes are sp so system DPI/scale is honored.
package theme

import (
	"gioui.org/font"
	"gioui.org/unit"
)

// Type sizes. Grid cells and row detail are the only mono consumers.
const (
	SizeTitle   = unit.Sp(16) // window/connect headers
	SizeBody    = unit.Sp(14) // body, buttons
	SizeMono    = unit.Sp(13) // grid cells, row detail values
	SizeCaption = unit.Sp(11) // statusbar, captions, chips
)

// Type-scale faces. Use FaceSans (tokens.go) for Body/Caption roles;
// FaceTitle adds the spec'd semibold weight, FaceMono is declared in tokens.go.
var FaceTitle = font.Font{Weight: font.SemiBold}
