// Filter row per .docs/ui.md §4.5: single-line editor above the grid.
// Enter applies the fragment via OnFilter; Esc reverts+clears; ✕ clears.
// Invalid fragments get an Error border (message surfacing is statusbar's job).
package ui

import (
	"image"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"fastview/internal/ui/theme"
)

const filterPlaceholder = "WHERE fragment — e.g. price > 10 AND name LIKE 'a%'"

// FilterRowProps carries per-frame state from the shell.
type FilterRowProps struct {
	Invalid bool   // last applied fragment was rejected
	ErrMsg  string // inline rejection reason shown right of the editor
}

// FilterRow holds the editor and interaction state.
type FilterRow struct {
	editor widget.Editor

	clearTag struct{}

	applied string // last fragment passed to OnFilter (Esc reverts to it)
	Invalid bool   // set by SetInvalid; cleared by ClearInvalid/Esc/clear
	ErrMsg  string
}

// SetInvalid marks the row as showing a rejected fragment with reason msg.
func (f *FilterRow) SetInvalid(msg string) { f.Invalid, f.ErrMsg = true, msg }

// ClearInvalid resets the invalid flag after a successful apply.
func (f *FilterRow) ClearInvalid() { f.Invalid, f.ErrMsg = false, "" }

func NewFilterRow() *FilterRow {
	f := &FilterRow{}
	f.editor.SingleLine = true
	f.editor.Submit = true
	return f
}

// Text returns the editor's current contents.
func (f *FilterRow) Text() string { return f.editor.Text() }

// SetText overwrites the editor contents (e.g. Ctrl+F prefill).
func (f *FilterRow) SetText(s string) { f.editor.SetText(s) }

func (f *FilterRow) Layout(gtx layout.Context, mt *material.Theme, p FilterRowProps, onFilter func(fragment string)) layout.Dimensions {
	h := gtx.Dp(theme.SidebarItemH)
	gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))

	border := theme.Border
	if p.Invalid {
		border = theme.Error // invalid fragment ⇒ Error border (ui.md §4.5)
	}

	stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(gtx.Constraints.Max.X, h)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
	paintRect(gtx, image.Pt(gtx.Constraints.Max.X, h), theme.Bg)

	borderPath := clip.UniformRRect(image.Rectangle{Max: image.Pt(gtx.Constraints.Max.X, h)}, gtx.Dp(theme.Radius)).Path(gtx.Ops)
	borderStack := clip.Stroke{Path: borderPath, Width: float32(gtx.Dp(unit.Dp(1)))}.Op().Push(gtx.Ops)
	paint.ColorOp{Color: border}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	borderStack.Pop()

	op.Offset(image.Pt(gtx.Dp(unit.Dp(8)), 0)).Add(gtx.Ops)
	textW := gtx.Constraints.Max.X - gtx.Dp(unit.Dp(32))

	// Placeholder when empty and unfocused.
	if f.editor.Len() == 0 && !gtx.Focused(&f.editor) {
		drawClippedLabel(gtx, mt, labelOpts{
			txt: filterPlaceholder, face: font.Font{}, size: theme.SizeCaption,
			color: theme.TextFaint, w: textW, h: h,
		})
	} else {
		material.Editor(mt, &f.editor, " ").Layout(gtx)
	}

	// ✕ clear button on the right.
	btnW := gtx.Dp(unit.Dp(24))
	clearStack := op.Offset(image.Pt(textW+gtx.Dp(unit.Dp(4)), 0)).Push(gtx.Ops)
	hit := clip.Rect{Max: image.Pt(btnW, h)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &f.clearTag)
	pointer.CursorPointer.Add(gtx.Ops)
	hit.Pop()
	if f.editor.Len() > 0 {
		drawClippedLabel(gtx, mt, labelOpts{
			txt: "✕", face: font.Font{}, size: theme.SizeBody,
			color: theme.TextDim, w: btnW, h: h,
		})
	}
	clearStack.Pop()

	// Inline rejection reason, right of the ✕ (keeps the grid untouched).
	if p.Invalid && p.ErrMsg != "" {
		op.Offset(image.Pt(textW+btnW+gtx.Dp(unit.Dp(8)), 0)).Add(gtx.Ops)
		w := gtx.Constraints.Max.X - textW - btnW - gtx.Dp(unit.Dp(12))
		if w > 40 {
			drawClippedLabel(gtx, mt, labelOpts{
				txt: TruncateMiddle(p.ErrMsg, 60), face: font.Font{}, size: theme.SizeCaption,
				color: theme.Error, w: w, h: h,
			})
		}
	}

	// Events: Enter submits, Esc reverts+clears, ✕ clears.
	for {
		ev, ok := f.editor.Update(gtx)
		if !ok {
			break
		}
		if sub, isSubmit := ev.(widget.SubmitEvent); isSubmit && onFilter != nil {
			f.applied = sub.Text
			onFilter(sub.Text)
		}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &f.editor, Name: key.NameEscape})
		if !ok {
			break
		}
		_ = ev
		f.editor.SetText("")
		f.applied = ""
		f.ClearInvalid()
	}
	for {
		_, ok := gtx.Event(pointer.Filter{Target: &f.clearTag, Kinds: pointer.Press})
		if !ok {
			break
		}
		f.editor.SetText("")
		f.applied = ""
		f.ClearInvalid()
	}

	stack.Pop()
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
}
