// SQLite connect card per .docs/ui.md §4.3: mono path editor, inline
// validation, recents list (cap/dedupe owned by app.Recents), Open gating.
// Card sits centered vertically, max-width 480px, on Bg.
package ui

import (
	"errors"
	"fmt"
	"image"
	"os"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"fastview/internal/ui/theme"
)

// RecentEntry mirrors app.Recents entries structurally: the shell adapts
// (ui must not import app — it would cycle once app imports ui at G1).
type RecentEntry struct {
	Kind string // "sqlite" | "postgres"
	Path string
}

// ConnectProps wires the card to app state.
type ConnectProps struct {
	Recents        []RecentEntry           // already capped/deduped by the store
	Validate       func(path string) error // nil → built-in file checks
	OnOpen         func(path string)
	OnSelectRecent func(path string) // click on a recent row prefills the editor
}

// Connect holds the screen's persistent state.
type Connect struct {
	editor widget.Editor
	open   widget.Clickable

	errMsg string
}

func NewConnect() *Connect {
	c := &Connect{}
	c.editor.SingleLine = true
	return c
}

// Path returns the current editor contents.
func (c *Connect) Path() string { return c.editor.Text() }

// SetPath overwrites the editor (e.g. recent selected).
func (c *Connect) SetPath(p string) { c.editor.SetText(p) }

// ValidateSQLitePath is the built-in validation used when Props.Validate is nil.
func ValidateSQLitePath(path string) error {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("file not found: %s", path)
	case err != nil:
		return fmt.Errorf("cannot access path: %w", err)
	case info.IsDir():
		return fmt.Errorf("path is a directory, not a database file")
	default:
		return nil
	}
}

// applyValidation maps a fragment+validator to an inline message ("" = ok).
func applyValidation(validator func(string) error, path string) string {
	if path == "" {
		return ""
	}
	if err := validator(path); err != nil {
		return err.Error()
	}
	return ""
}

type recentTag string

func (c *Connect) Layout(gtx layout.Context, mt *material.Theme, p ConnectProps) layout.Dimensions {
	validator := p.Validate
	if validator == nil {
		validator = ValidateSQLitePath
	}

	for {
		ev, ok := c.editor.Update(gtx)
		if !ok {
			break
		}
		if _, changed := ev.(widget.ChangeEvent); changed {
			c.errMsg = applyValidation(validator, c.editor.Text())
		}
		if sub, isSubmit := ev.(widget.SubmitEvent); isSubmit {
			c.submit(p, sub.Text)
		}
	}

	cardW := min(gtx.Constraints.Max.X-gtx.Dp(unit.Dp(32)), gtx.Dp(unit.Dp(480)))
	x := max((gtx.Constraints.Max.X-cardW)/2, 0)
	y := gtx.Constraints.Max.Y / 5

	center := op.Offset(image.Pt(x, y)).Push(gtx.Ops)

	drawClippedLabel(gtx, mt, labelOpts{
		txt: "Open SQLite database", face: theme.FaceTitle, size: theme.SizeTitle,
		color: theme.Text, w: cardW, h: gtx.Dp(theme.GridHeaderH),
	})

	editorH := gtx.Dp(theme.SidebarItemH) * 2
	op.Offset(image.Pt(0, editorH)).Add(gtx.Ops)
	boxStack := clip.UniformRRect(image.Rectangle{Max: image.Pt(cardW, editorH)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
	paintRect(gtx, image.Pt(cardW, editorH), theme.Bg)
	op.Offset(image.Pt(gtx.Dp(unit.Dp(8)), (editorH-gtx.Sp(theme.SizeBody))/2)).Add(gtx.Ops)
	material.Editor(mt, &c.editor, "/path/to/database.db").Layout(gtx)
	boxStack.Pop()

	msgY := editorH + gtx.Dp(theme.SidebarItemH)/2
	if c.errMsg != "" {
		op.Offset(image.Pt(0, msgY)).Add(gtx.Ops)
		drawClippedLabel(gtx, mt, labelOpts{
			txt: TruncateMiddle(c.errMsg, 60), face: font.Font{}, size: theme.SizeCaption,
			color: theme.Error, w: cardW, h: gtx.Dp(theme.SidebarItemH),
		})
	}

	y0 := msgY + gtx.Dp(theme.SidebarItemH)
	for _, r := range p.Recents {
		op.Offset(image.Pt(0, y0)).Add(gtx.Ops)
		y0 += c.recentRow(gtx, mt, r, p)
	}

	btnW, btnH := gtx.Dp(unit.Dp(120)), gtx.Dp(theme.SidebarItemH)*2
	op.Offset(image.Pt(0, y0+gtx.Dp(theme.SidebarItemH))).Add(gtx.Ops)
	enabled := c.editor.Text() != "" && c.errMsg == ""
	bg, labelColor := theme.Border, theme.TextFaint // disabled look
	if enabled {
		bg, labelColor = theme.Accent, theme.Bg
	}
	c.open.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(btnW, btnH)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
		paintRect(gtx, image.Pt(btnW, btnH), bg)
		stack.Pop()
		drawClippedLabel(gtx, mt, labelOpts{
			txt: "Open", face: font.Font{}, size: theme.SizeBody,
			color: labelColor, w: btnW, h: btnH,
		})
		return layout.Dimensions{Size: image.Pt(btnW, btnH)}
	})
	if _, clicked := c.open.Update(gtx); clicked {
		c.submit(p, c.editor.Text())
	}

	center.Pop()
	return layout.Dimensions{Size: gtx.Constraints.Max}
}

// submit fires OnOpen only when gating passes (non-empty, valid).
func (c *Connect) submit(p ConnectProps, text string) {
	if text == "" || c.errMsg != "" || p.OnOpen == nil {
		return
	}
	p.OnOpen(text)
}

func (c *Connect) recentRow(gtx layout.Context, mt *material.Theme, r RecentEntry, p ConnectProps) int {
	h := gtx.Dp(theme.SidebarItemH)
	gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
	stack := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Push(gtx.Ops)

	tag := recentTag(r.Path)
	event.Op(gtx.Ops, tag)
	pointer.CursorPointer.Add(gtx.Ops)
	pressed := false
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, isP := ev.(pointer.Event); isP && e.Kind == pointer.Press {
			pressed = true
		}
	}

	drawClippedLabel(gtx, mt, labelOpts{
		txt: r.Path, face: theme.FaceMono, size: theme.SizeCaption,
		color: theme.TextDim, w: gtx.Constraints.Max.X - gtx.Dp(unit.Dp(64)), h: h,
	})
	op.Offset(image.Pt(gtx.Constraints.Max.X-gtx.Dp(unit.Dp(60)), 0)).Add(gtx.Ops)
	drawClippedLabel(gtx, mt, labelOpts{
		txt: r.Kind, face: font.Font{}, size: theme.SizeCaption,
		color: theme.TextFaint, w: gtx.Dp(unit.Dp(56)), h: h,
	})
	stack.Pop()

	if pressed && p.OnSelectRecent != nil {
		p.OnSelectRecent(r.Path)
	}
	return h
}
