// Filter row per .docs/ui.md §4.5: single-line editor above the grid.
// Enter applies the fragment via OnFilter; Esc reverts the pending edit back
// to the last applied fragment; ✕ clears input AND the active filter.
// Invalid fragments get an Error border; the rejection message surfaces in
// the statusbar center (ui.md §4.5) — the shell wires that up.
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
// Focused added 2026-09-27 for the P4-C1 keyboard map (plans.md §6).
type FilterRowProps struct {
	Invalid bool // last applied fragment was rejected → Error border
	Focused bool // filter zone holds focus → Accent ring (ui.md §2)
}

// FilterRow holds the editor and interaction state.
type FilterRow struct {
	editor widget.Editor

	clearTag   struct{}
	clearHover bool

	// fieldTag is the fragment editor's own hit area. Gio's Editor does not take
	// focus when clicked, so without this the filter could only be reached by
	// Ctrl+F or the Tab ring — on an app whose premise is that everything is
	// reachable with the mouse, clicking the box did nothing at all.
	fieldTag   struct{}
	FieldClick bool // test-only: the field was clicked this frame

	applied string // last fragment passed to OnFilter (Esc reverts to it)
	Invalid bool   // set by SetInvalid; cleared by ClearInvalid/Esc/clear
	ErrMsg  string
}

// SetInvalid marks the row as showing a rejected fragment with reason msg.
// The shell is responsible for surfacing msg in the statusbar.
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

// FieldClicked reports whether the fragment field was clicked this frame. The
// shell turns that into a focus command; Gio has no way to focus an editor by
// itself, and the alternative — a keyboard-only route in — makes the box
// unreachable with the mouse.
func (f *FilterRow) FieldClicked() bool { return f.FieldClick }

// Reset clears the field and the applied baseline, for when the active table
// changes. State.Select clears the filter itself, so without this the box kept
// showing the previous table's fragment while the grid showed every row: a WHERE
// clause on screen that was not in effect. Esc would then "revert" to that stale
// fragment, and Enter would re-apply it to a table it may not even fit.
func (f *FilterRow) Reset() {
	f.applied = ""
	f.ClearInvalid()
	f.editor.SetText("")
}

// EditorTag is the focus tag for the fragment editor. The shell hands it to
// Gio via key.FocusCmd when the filter zone takes focus, and clears focus with
// a nil tag when it leaves, so grid arrow keys are not swallowed as text input.
func (f *FilterRow) EditorTag() event.Tag { return &f.editor }

func (f *FilterRow) Layout(gtx layout.Context, mt *material.Theme, p FilterRowProps, onFilter func(fragment string)) layout.Dimensions {
	h := gtx.Dp(theme.SidebarItemH)
	rowW := gtx.Constraints.Max.X
	gtx.Constraints = layout.Exact(image.Pt(rowW, h))

	border := theme.Border
	if p.Invalid || f.Invalid {
		border = theme.Error // invalid fragment ⇒ Error border (ui.md §4.5)
	}
	if p.Focused {
		// Focus outranks the invalid signal for the outline colour; the
		// rejection reason is already in the statusbar (ui.md §4.5) and the
		// field keeps its text, so losing the red here costs no information.
		border = theme.Accent
	}

	stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(rowW, h)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
	paintRect(gtx, image.Pt(rowW, h), theme.Surface)
	stack.Pop()
	strokeRRect(gtx, rowW, h, gtx.Dp(theme.Radius), border)

	clearW := gtx.Dp(unit.Dp(24))
	padL := gtx.Dp(theme.Sp8)
	padR := gtx.Dp(theme.Sp8)
	textW := rowW - padL - clearW - padR - gtx.Dp(theme.Sp4)

	apply := func(fragment string) {
		if onFilter == nil {
			return
		}
		f.applied = fragment
		onFilter(fragment)
	}
	revert := func() { // Esc: discard the pending edit, keep the applied filter
		f.editor.SetText(f.applied)
		f.ClearInvalid()
	}
	clearAll := func() { // ✕: empty input and lift the filter so rows match
		had := f.applied != ""
		f.editor.SetText("")
		f.applied = ""
		f.ClearInvalid()
		if had && onFilter != nil {
			onFilter("")
		}
	}

	for {
		ev, ok := f.editor.Update(gtx)
		if !ok {
			break
		}
		if sub, isSubmit := ev.(widget.SubmitEvent); isSubmit {
			apply(sub.Text)
		}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &f.editor, Name: key.NameEscape})
		if !ok {
			break
		}
		_ = ev
		revert()
	}
	for {
		_, ok := gtx.Event(pointer.Filter{Target: &f.clearTag, Kinds: pointer.Press})
		if !ok {
			break
		}
		clearAll()
	}

	// The editor's own hit area, spanning the text column. Update before any
	// Layout that would register an overlapping area, so the click is seen here.
	f.FieldClick = false
	in := op.Offset(image.Pt(padL, 0)).Push(gtx.Ops)
	fhit := clip.Rect{Max: image.Pt(textW, h)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &f.fieldTag)
	pointer.CursorText.Add(gtx.Ops)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &f.fieldTag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, isP := ev.(pointer.Event); isP && e.Kind == pointer.Press {
			f.FieldClick = true
		}
	}
	fhit.Pop()
	if f.editor.Len() == 0 && !gtx.Focused(&f.editor) {
		drawClippedLabel(gtx, mt, labelOpts{
			txt: filterPlaceholder, face: font.Font{}, size: theme.SizeCaption,
			color: theme.TextFaint, w: textW, h: h,
		})
	} else {
		ed := material.Editor(mt, &f.editor, " ")
		ed.Font = theme.FaceMono
		ed.TextSize = theme.SizeBody
		vt := op.Offset(image.Pt(0, (h-gtx.Sp(theme.SizeBody))/2)).Push(gtx.Ops)
		ed.Layout(gtx)
		vt.Pop()
	}
	in.Pop()

	// ✕ clear button on the right; glyph optically centered in its hit area.
	cb := op.Offset(image.Pt(rowW-padR-clearW, 0)).Push(gtx.Ops)
	hit := clip.Rect{Max: image.Pt(clearW, h)}.Push(gtx.Ops)
	event.Op(gtx.Ops, &f.clearTag)
	pointer.CursorPointer.Add(gtx.Ops)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &f.clearTag, Kinds: pointer.Enter | pointer.Leave})
		if !ok {
			break
		}
		e, isP := ev.(pointer.Event)
		if !isP {
			continue
		}
		switch e.Kind {
		case pointer.Enter:
			f.clearHover = true
		case pointer.Leave:
			f.clearHover = false
		}
	}
	hit.Pop()
	if f.editor.Len() > 0 {
		clearColor := theme.TextDim
		if f.clearHover {
			clearColor = theme.Text
		}
		// Draw clear X programmatically (Go fonts lack ✕ glyph).
		cx := rowW - padR - clearW/2
		cy := h / 2
		drawCloseX(gtx, cx, cy, 4, clearColor)
	}
	cb.Pop()

	return layout.Dimensions{Size: image.Pt(rowW, h)}
}

// LayoutWithSep draws the filter row with an optional bottom separator line
// that visually separates it from the grid below.
func (f *FilterRow) LayoutWithSep(gtx layout.Context, mt *material.Theme, p FilterRowProps, onFilter func(fragment string)) layout.Dimensions {
	dims := f.Layout(gtx, mt, p, onFilter)
	// 1px hairline at the bottom separates filter from grid.
	line := op.Offset(image.Pt(0, dims.Size.Y-1)).Push(gtx.Ops)
	hr := clip.Rect{Max: image.Pt(dims.Size.X, 1)}.Push(gtx.Ops)
	paint.ColorOp{Color: theme.Border}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	hr.Pop()
	line.Pop()
	return dims
}
