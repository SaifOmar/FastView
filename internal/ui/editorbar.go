// EditorBar is the cell-editing footer (P5-C4). It replaces the inline editor
// as the primary editing surface: a real input field with Save, Revert and
// Delete for the selected row, which is the shape a web table or a spreadsheet
// row form uses, and the one that makes the available actions visible instead
// of hidden behind a keystroke.
//
// It appears whenever a row and column are selected, so it is always in the
// same place — a control that jumps around is one the user has to hunt for.
package ui

import (
	"image"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"fastview/internal/ui/theme"
)

// EditorBarProps describes the editor's state for one frame.
type EditorBarProps struct {
	// Table and RowLabel identify the row being edited, e.g. "artists · row 4".
	Table    string
	RowLabel string
	Column   string
	// Value is the current cell: nil is SQL NULL, shown as the NULL token so
	// the field is never silently empty.
	Value    []byte
	Nullable bool
	// Editable is false for a BLOB column or a table with no writable identity.
	// The bar still renders, greyed, and says why — a control that disappears
	// leaves the user wondering whether the app can write at all.
	Editable bool
	// DisabledReason is shown when Editable is false.
	DisabledReason string
	// Dirty marks the field as changed but unsaved.
	Dirty bool
	// Busy shows "Saving…" and blocks a second submit.
	Busy bool
	// Error is a rejected value from the last save; the field keeps the text so
	// it can be corrected rather than retyped.
	Error string

	OnSubmit func()
	OnRevert func()
	OnDelete func()
}

// EditorBar is the footer editor. One instance per app.
type EditorBar struct {
	editor widget.Editor

	save   widget.Clickable
	revert widget.Clickable
	del    widget.Clickable
	clear  widget.Clickable

	// hoverBtn is the label of the button the pointer is over this frame, "" for
	// none. Read by HoveredButton, which exists for the headless end-to-end tests.
	hoverBtn string

	// fieldBox and buttonBoxes are this frame's layout in bar-local coordinates.
	// The headless tests use them to assert the field is not covered by the
	// buttons, which is the invariant that scanning for a clickable spot cannot
	// establish honestly — a click on the grid focuses the field too.
	fieldBox    image.Rectangle
	buttonBoxes map[string]image.Rectangle

	// syncing guards SetText against re-entering while the editor is being
	// written to, so adopting a new row does not fight the caret.
	syncing bool

	// lastSynced is the value the field was last set to, so an external change
	// (the user picked a different cell) is detected instead of being fought.
	lastSynced string
	// err is the last rejected value's message, shown against the field.
	err string
}

func NewEditorBar() *EditorBar {
	e := &EditorBar{}
	e.editor.SingleLine = true
	e.editor.Submit = true
	return e
}

// SetValue adopts a new cell for editing, resetting the caret to the end. Called
// when the selection moves, so the field always matches the selected cell.
func (e *EditorBar) SetValue(val []byte) {
	text := string(val)
	if text == e.lastSynced {
		return
	}
	e.lastSynced = text
	e.syncing = true
	e.editor.SetText(text)
	// Put the caret at the end so typing appends, which is the least surprising
	// behaviour for a value the user did not just type themselves.
	e.editor.SetCaret(e.editor.Len(), e.editor.Len())
	e.syncing = false
}

// Restore puts a cell's value back into the field, even when it is the very
// value the field was last synced to. That case is the whole point of Revert:
// the user typed over a cell, so the text differs from the cell but the cell
// still equals lastSynced, and SetValue's guard would treat that as "nothing to
// do" and leave the edit on screen. Revert has to be unconditional.
func (e *EditorBar) Restore(val []byte) {
	text := string(val)
	e.lastSynced = text
	e.syncing = true
	e.editor.SetText(text)
	e.editor.SetCaret(e.editor.Len(), e.editor.Len())
	e.syncing = false
}

// MarkSynced declares the field's current text the clean baseline. A save does
// this: the text in the field is what was just written, so the bar must read as
// clean or Save stays armed and the next repaint has no value to re-sync from.
// If the write is rejected, the reload brings the cell's real value back and the
// bar re-syncs from that.
func (e *EditorBar) MarkSynced() { e.lastSynced = e.editor.Text() }

// Value returns the field's current text.
func (e *EditorBar) Value() string { return e.editor.Text() }

// EditorTag is the focus tag, so the shell can move Gio focus into the field
// without the user having to click it.
func (e *EditorBar) EditorTag() event.Tag { return &e.editor }

// ClearField puts the caret at the end and empties the field, for inserting a
// new row.
func (e *EditorBar) ClearField() {
	e.lastSynced = ""
	e.syncing = true
	e.editor.SetText("")
	e.syncing = false
}

// SyncError shows or clears a rejected value. The text is left alone so it can
// be corrected.
func (e *EditorBar) SyncError(msg string) { e.err = msg }

// Layout draws the bar and reports which button was pressed, by name. Buttons
// are plain Clickables and their clicks are read from Clicked(gtx) — calling
// Update after Layout would find the event already consumed.
func (e *EditorBar) Layout(gtx layout.Context, mt *material.Theme, p EditorBarProps) (string, layout.Dimensions) {
	rowH := gtx.Dp(unit.Dp(28))
	padX := gtx.Dp(theme.Sp12)
	gapX := gtx.Dp(theme.Sp8)
	barH := gtx.Dp(EditorBarH)
	inner := gtx.Constraints.Max.X - padX*2

	// Trailing buttons, measured first so the field gets what is left. Save and
	// Revert only make sense once something has changed, so they are disabled
	// until then rather than accepting a no-op.
	btnW := gtx.Dp(unit.Dp(80))
	buttons := []struct {
		c      *widget.Clickable
		label  string
		on     bool
		danger bool
	}{
		{&e.save, "Save", p.Dirty && p.Editable && !p.Busy, false},
		{&e.revert, "Revert", p.Dirty && !p.Busy, false},
		{&e.del, "Delete", p.Editable && !p.Busy, true},
	}
	btnTotal := btnW*len(buttons) + gapX*(len(buttons)-1)

	// Left: the row identity and the column name, so the field is never an
	// unlabelled box — the user has to know what they are about to overwrite.
	labelW := min(gtx.Dp(unit.Dp(220)), inner*2/5)
	rowLabel := p.RowLabel
	if p.Column != "" {
		rowLabel += " · " + p.Column
	}

	// One row if the field can be given a usable width clear of the buttons,
	// otherwise two: the field across the top, the buttons beneath it.
	//
	// The single row used to clamp the field to a 120dp *minimum* and then draw
	// it anyway, which put it under the buttons: with the row-detail pane open at
	// the app's own 1024x640 floor the field spanned 180..300 while the buttons
	// spanned 156..412, so the only input for a value was completely unreachable.
	// A field that cannot be clicked is worse than a taller bar.
	minField := gtx.Dp(unit.Dp(160))
	oneRowFieldW := inner - labelW - btnTotal - gapX*2
	wrap := oneRowFieldW < minField

	// Reset before anything reads them: hoverBtn and the boxes are reported to
	// the headless tests, and a value carried over from last frame would describe
	// a layout that is no longer on screen.
	e.hoverBtn = ""
	e.buttonBoxes = make(map[string]image.Rectangle, len(buttons))

	if wrap {
		barH += rowH + gapX
	}
	gtx.Constraints.Min.Y = barH
	gtx.Constraints.Max.Y = barH
	paintRect(gtx, gtx.Constraints.Max, theme.Surface)

	// 1px hairline on top separates it from the grid, the same way the filter
	// row has one below.
	line := op.Offset(image.Pt(0, 0)).Push(gtx.Ops)
	hr := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, 1)}.Push(gtx.Ops)
	paintRect(gtx, image.Pt(gtx.Constraints.Max.X, 1), theme.Border)
	hr.Pop()
	line.Pop()

	// Geometry for the chosen mode.
	fieldY, fieldX, fieldW := (barH-rowH)/2, 0, 0
	btnY, btnX := (barH-rowH)/2, padX
	if wrap {
		fieldY = 0
		fieldX = padX
		fieldW = inner
		btnY = rowH + gapX
	} else {
		fieldX = padX + labelW + gapX
		fieldW = max(oneRowFieldW, gtx.Dp(unit.Dp(120)))
		btnX = padX + inner - btnTotal
	}

	// The label sits on the field's row, whether that is the top or the bottom.
	lab := op.Offset(image.Pt(padX, fieldY)).Push(gtx.Ops)
	if wrap {
		// The field needs the full width on its own row, so the label moves above
		// it rather than stealing any.
		drawClippedLabel(gtx, mt, labelOpts{
			txt: rowLabel, face: font.Font{}, size: theme.SizeCaption,
			color: theme.TextDim, w: inner, h: 0,
		})
	} else {
		drawClippedLabel(gtx, mt, labelOpts{
			txt: rowLabel, face: font.Font{}, size: theme.SizeCaption,
			color: theme.TextDim, w: labelW, h: rowH,
		})
	}
	lab.Pop()

	// Middle: the input field. It takes all remaining width, so it is the
	// obvious primary target.
	field := op.Offset(image.Pt(fieldX, fieldY)).Push(gtx.Ops)
	e.fieldBox = image.Rect(fieldX, fieldY, fieldX+fieldW, fieldY+rowH)
	e.input(gtx, mt, p, fieldW, rowH)
	field.Pop()

	// The actions.
	for _, b := range buttons {
		off := op.Offset(image.Pt(btnX, btnY)).Push(gtx.Ops)
		clicked := e.button(gtx, mt, b.c, b.label, btnW, rowH, b.on, b.danger)
		if b.c.Hovered() {
			e.hoverBtn = b.label
		}
		e.buttonBoxes[b.label] = image.Rect(btnX, btnY, btnX+btnW, btnY+rowH)
		off.Pop()
		if clicked && b.on {
			switch b.label {
			case "Save":
				return "save", layout.Dimensions{Size: gtx.Constraints.Max}
			case "Revert":
				return "revert", layout.Dimensions{Size: gtx.Constraints.Max}
			case "Delete":
				return "delete", layout.Dimensions{Size: gtx.Constraints.Max}
			}
		}
		btnX += btnW + gapX
	}

	// Enter submits, so the field behaves like a form field rather than a text
	// box that swallows the key.
	if _, submitted := e.editor.Update(gtx); submitted && p.Dirty && p.Editable && !p.Busy {
		return "save", layout.Dimensions{Size: gtx.Constraints.Max}
	}

	return "", layout.Dimensions{Size: gtx.Constraints.Max}
}

// input paints the text field: a bordered box, the value, and a hint when the
// cell is NULL or the column cannot be written.
func (e *EditorBar) input(gtx layout.Context, mt *material.Theme, p EditorBarProps, w, h int) layout.Dimensions {
	radius := gtx.Dp(theme.Radius)
	border := theme.Border
	switch {
	case !p.Editable:
		border = theme.Border // unchanged: the reason text carries the message
	case p.Error != "":
		border = theme.Error
	case p.Dirty:
		border = theme.Accent
	}

	stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, radius).Push(gtx.Ops)
	paintRect(gtx, image.Pt(w, h), theme.Bg)
	stack.Pop()
	strokeRRect(gtx, w, h, radius, border)

	padX := gtx.Dp(theme.Sp8)
	inner := op.Offset(image.Pt(padX, 0)).Push(gtx.Ops)

	if !p.Editable {
		// Show why it cannot be edited, in place of the field: an empty
		// disabled box gives the user nothing to act on.
		drawClippedLabel(gtx, mt, labelOpts{
			txt: p.DisabledReason, face: font.Font{}, size: theme.SizeCaption,
			color: theme.TextFaint, w: w - padX*2, h: h,
		})
		inner.Pop()
		return layout.Dimensions{Size: image.Pt(w, h)}
	}

	if p.Busy {
		drawClippedLabel(gtx, mt, labelOpts{
			txt: "Saving…", face: font.Font{}, size: theme.SizeCaption,
			color: theme.TextDim, w: w - padX*2, h: h,
		})
		inner.Pop()
		return layout.Dimensions{Size: image.Pt(w, h)}
	}

	ed := material.Editor(mt, &e.editor, " ")
	ed.Font = theme.FaceMono
	ed.TextSize = theme.SizeBody
	// A NULL cell shows the NULL token rather than an empty box, so the field is
	// never ambiguous about what committing it unchanged would write.
	if e.editor.Len() == 0 && p.Value == nil {
		drawClippedLabel(gtx, mt, labelOpts{
			txt: nullToken, face: theme.FaceMono, size: theme.SizeBody,
			color: theme.TextFaint, italic: true, w: w - padX*2, h: h,
		})
	}
	vt := op.Offset(image.Pt(0, (h-gtx.Sp(theme.SizeBody))/2)).Push(gtx.Ops)
	ed.Layout(gtx)
	vt.Pop()
	inner.Pop()
	return layout.Dimensions{Size: image.Pt(w, h)}
}

// button paints one bar button and reports whether it was clicked while enabled.
//
// Update comes before Layout for the same reason as ConfirmPanel.button: Layout
// registers the hit area and Update consumes the click, so the other order draws
// a button that never fires.
func (e *EditorBar) button(gtx layout.Context, mt *material.Theme, click *widget.Clickable, label string, w, h int, enabled, danger bool) bool {
	gtx.Constraints = layout.Exact(image.Pt(w, h))
	_, clicked := click.Update(gtx)
	clicked = clicked && enabled

	bg := theme.SurfaceHi
	fg := theme.Text
	if !enabled {
		fg = theme.TextFaint
	} else if danger {
		bg, fg = theme.Error, theme.Text
		if click.Hovered() {
			bg = theme.Accent
			fg = theme.Bg
		}
	} else if click.Hovered() {
		bg = theme.Border
	}
	if click.Pressed() && enabled {
		bg = theme.Border
	}

	radius := gtx.Dp(theme.Radius)
	click.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, radius).Push(gtx.Ops)
		paintRect(gtx, image.Pt(w, h), bg)
		stack.Pop()
		drawCenteredLabel(gtx, mt, labelOpts{
			txt: label, face: font.Font{}, size: theme.SizeBody, color: fg, w: w, h: h,
		})
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
	return clicked
}

// Dirty reports whether the field differs from the value it was synced to. The
// bar's buttons key off this, so a plain load does not offer a Save that would
// rewrite the row unchanged.
// FieldBox is the field's rectangle in bar-local coordinates, and ButtonBoxes
// the buttons'. Exported for the headless end-to-end tests: the field being
// covered by the buttons is a layout fact that no click-based test can establish,
// because a click on the grid focuses the field as well. Comparing the two
// rectangles is the direct check.
func (e *EditorBar) FieldBox() image.Rectangle { return e.fieldBox }

// ButtonBoxes maps each button label to its bar-local rectangle.
func (e *EditorBar) ButtonBoxes() map[string]image.Rectangle { return e.buttonBoxes }

// HoveredButton names the bar button the pointer is over, or "" when it is over
// none of them. Exported for the headless end-to-end tests: the buttons are laid
// out from the right edge using token-derived offsets, so a test hardcoding a
// pixel would break the moment a spacing token changed. Hovering is side-effect
// free, so scanning for a button with it is safe.
func (e *EditorBar) HoveredButton() string { return e.hoverBtn }

// Dirty reports whether the field differs from the cell it loaded.
func (e *EditorBar) Dirty() bool {
	if e.syncing {
		return false
	}
	return e.editor.Text() != e.lastSynced
}

// SetValueFor applies p.Value to the field if it is not already showing it.
// Called each frame so the bar follows a selection change.
func (e *EditorBar) SetValueFor(val []byte) { e.SetValue(val) }

// ParseFieldValue converts the field's text to a cell value, using the same
// NULL convention as the inline editor.
func ParseFieldValue(text string, nullable bool) (val []byte, notNull bool) {
	return parseEditValue(text, nullable)
}

// EditorBarH is the footer's height: one 28px row plus 8px of breathing room
// above and below.
const EditorBarH = unit.Dp(44)
