// Postgres connect card per .docs/ui.md §4.3: host, port (5432 default),
// database, user, masked password, sslmode cycler, Test button with inline
// result. Connect proceeds async at the shell (P3-C2).
package ui

import (
	"errors"
	"fmt"
	"image"
	"strconv"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"fastview/internal/ui/theme"
)

var sslModes = []string{"disable", "prefer", "require"}

const defaultPgPort = "5432"

// PgConnParams is the form snapshot handed to the shell on Test/Connect.
type PgConnParams struct {
	Host     string
	Port     string // empty → 5432 via Normalize
	Database string
	User     string
	Password string
	SSLMode  string
}

// Normalize fills defaults: empty port → 5432.
func (p PgConnParams) Normalize() PgConnParams {
	if p.Port == "" {
		p.Port = defaultPgPort
	}
	return p
}

// Validate checks the form: non-empty host/database and a numeric port in range.
func (p PgConnParams) Validate() error {
	n := p.Normalize()
	if n.Host == "" {
		return errors.New("host is required")
	}
	if n.Database == "" {
		return errors.New("database is required")
	}
	port, err := strconv.Atoi(n.Port)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("port must be a number between 1 and 65535")
	}
	return nil
}

// ConnectPgProps wires the card to the shell. OnTest/OnConnect receive a
// snapshot and must run async; report outcomes via SetTestResult /
// SetConnectError. CancelConnect is invoked when Connect is clicked while a
// connect attempt is in flight (shell drops its context).
type ConnectPgProps struct {
	OnTest        func(params PgConnParams)
	OnConnect     func(params PgConnParams)
	CancelConnect func()
}

// ConnectPg holds the Postgres card's state.
type ConnectPg struct {
	host, port, database, user, pass widget.Editor

	ssl      widget.Clickable
	sslIdx   int
	test     widget.Clickable
	testMsg  string
	testOk   bool
	testBusy bool

	connect   widget.Clickable
	connBusy  bool
	connErr   string
	spinnerAt int64 // ms timestamp of last spinner frame, drives repaint cadence
}

func NewConnectPg() *ConnectPg {
	c := &ConnectPg{}
	for _, e := range []*widget.Editor{&c.host, &c.port, &c.database, &c.user, &c.pass} {
		e.SingleLine = true
	}
	c.pass.Mask = '•'
	return c
}

// SetTestResult reports an async Test outcome; ok colors the message Ok vs Error.
func (c *ConnectPg) SetTestResult(msg string, ok bool) {
	c.testBusy = false
	c.testMsg, c.testOk = msg, ok
}

// SetConnectError surfaces a failed connect attempt; busy state clears.
func (c *ConnectPg) SetConnectError(msg string) {
	c.connBusy = false
	c.connErr = msg
}

// Form snapshots the current fields (normalized).
func (c *ConnectPg) Form() PgConnParams {
	return PgConnParams{
		Host:     c.host.Text(),
		Port:     c.port.Text(),
		Database: c.database.Text(),
		User:     c.user.Text(),
		Password: c.pass.Text(),
		SSLMode:  sslModes[c.sslIdx],
	}.Normalize()
}

func (c *ConnectPg) Layout(gtx layout.Context, mt *material.Theme, p ConnectPgProps) layout.Dimensions {
	cardW := min(gtx.Constraints.Max.X-gtx.Dp(unit.Dp(32)), gtx.Dp(unit.Dp(480)))
	x := max((gtx.Constraints.Max.X-cardW)/2, 0)
	center := op.Offset(image.Pt(x, gtx.Constraints.Max.Y/10)).Push(gtx.Ops)

	drawClippedLabel(gtx, mt, labelOpts{
		txt: "Connect to PostgreSQL", face: theme.FaceTitle, size: theme.SizeTitle,
		color: theme.Text, w: cardW, h: gtx.Dp(theme.GridHeaderH),
	})

	y := gtx.Dp(theme.SidebarItemH)
	field := func(label string, e *widget.Editor, placeholder string) {
		h := gtx.Dp(theme.SidebarItemH)
		op.Offset(image.Pt(0, y)).Add(gtx.Ops)
		drawClippedLabel(gtx, mt, labelOpts{
			txt: label, face: font.Font{}, size: theme.SizeCaption,
			color: theme.TextDim, w: gtx.Dp(unit.Dp(80)), h: h,
		})
		op.Offset(image.Pt(gtx.Dp(unit.Dp(88)), 0)).Add(gtx.Ops)
		w := cardW - gtx.Dp(unit.Dp(96))
		stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
		paintRect(gtx, image.Pt(w, h), theme.Bg)
		material.Editor(mt, e, placeholder).Layout(gtx)
		stack.Pop()
		y += h + gtx.Dp(unit.Dp(4))
	}

	field("host", &c.host, "localhost")
	field("port", &c.port, defaultPgPort)
	field("database", &c.database, "")
	field("user", &c.user, "")
	field("password", &c.pass, "")

	// SSL mode cycler (MVP dropdown substitute: click cycles the three modes).
	h := gtx.Dp(theme.SidebarItemH)
	op.Offset(image.Pt(0, y)).Add(gtx.Ops)
	drawClippedLabel(gtx, mt, labelOpts{
		txt: "sslmode", face: font.Font{}, size: theme.SizeCaption,
		color: theme.TextDim, w: gtx.Dp(unit.Dp(80)), h: h,
	})
	op.Offset(image.Pt(gtx.Dp(unit.Dp(88)), 0)).Add(gtx.Ops)
	modeStack := clip.UniformRRect(image.Rectangle{Max: image.Pt(gtx.Dp(unit.Dp(120)), h)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
	paintRect(gtx, image.Pt(gtx.Dp(unit.Dp(120)), h), theme.SurfaceHi)
	modeStack.Pop()
	c.ssl.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		stack := op.Offset(image.Pt(gtx.Dp(unit.Dp(8)), 0)).Push(gtx.Ops)
		drawClippedLabel(gtx, mt, labelOpts{
			txt: "▾ " + sslModes[c.sslIdx], face: font.Font{}, size: theme.SizeCaption,
			color: theme.Text, w: gtx.Dp(unit.Dp(104)), h: h,
		})
		stack.Pop()
		return layout.Dimensions{Size: image.Pt(gtx.Dp(unit.Dp(120)), h)}
	})
	if _, clicked := c.ssl.Update(gtx); clicked {
		c.sslIdx = (c.sslIdx + 1) % len(sslModes)
	}
	y += h

	// Test button + inline result message.
	btnW, btnH := gtx.Dp(unit.Dp(96)), gtx.Dp(theme.SidebarItemH)*2
	op.Offset(image.Pt(0, y+gtx.Dp(theme.SidebarItemH))).Add(gtx.Ops)
	label, bg := "Test", theme.SurfaceHi
	if c.testBusy {
		label = "Testing…"
		bg = theme.Border
	}
	c.test.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(btnW, btnH)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
		paintRect(gtx, image.Pt(btnW, btnH), bg)
		stack.Pop()
		drawClippedLabel(gtx, mt, labelOpts{
			txt: label, face: font.Font{}, size: theme.SizeBody,
			color: theme.Text, w: btnW, h: btnH,
		})
		return layout.Dimensions{Size: image.Pt(btnW, btnH)}
	})
	if _, clicked := c.test.Update(gtx); clicked && !c.testBusy && p.OnTest != nil {
		if err := c.Form().Validate(); err != nil {
			c.SetTestResult(err.Error(), false)
		} else {
			c.testBusy = true
			c.testMsg = ""
			p.OnTest(c.Form())
		}
	}

	msgColor := theme.Ok
	if !c.testOk {
		msgColor = theme.Error
	}
	if c.testMsg != "" {
		op.Offset(image.Pt(btnW+gtx.Dp(unit.Dp(12)), 0)).Add(gtx.Ops)
		drawClippedLabel(gtx, mt, labelOpts{
			txt: TruncateMiddle(c.testMsg, 40), face: font.Font{}, size: theme.SizeCaption,
			color: msgColor, w: cardW - btnW - gtx.Dp(unit.Dp(20)), h: btnH,
		})
	}

	// Connect / Cancel button (async UX, P3-C2).
	y += btnH + gtx.Dp(theme.SidebarItemH)
	op.Offset(image.Pt(0, y)).Add(gtx.Ops)
	connW := btnW
	connH := btnH
	cLabel, cBg := "Connect", theme.Accent
	cFg := theme.Bg
	if c.connBusy {
		cLabel = SpinnerChar(gtx.Now) + " Connecting… (cancel)"
		cBg = theme.SurfaceHi
		cFg = theme.Text
	}
	c.connect.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		stack := clip.UniformRRect(image.Rectangle{Max: image.Pt(connW*2, connH)}, gtx.Dp(theme.Radius)).Push(gtx.Ops)
		paintRect(gtx, image.Pt(connW*2, connH), cBg)
		stack.Pop()
		drawClippedLabel(gtx, mt, labelOpts{
			txt: cLabel, face: font.Font{}, size: theme.SizeBody,
			color: cFg, w: connW * 2, h: connH,
		})
		return layout.Dimensions{Size: image.Pt(connW*2, connH)}
	})
	if _, clicked := c.connect.Update(gtx); clicked {
		switch {
		case c.connBusy:
			if p.CancelConnect != nil {
				p.CancelConnect() // shell cancels the in-flight context
			}
			c.connBusy = false
			c.connErr = "connect cancelled"
		default:
			if err := c.Form().Validate(); err != nil {
				c.connErr = err.Error()
			} else if p.OnConnect != nil {
				c.connBusy = true
				c.connErr = ""
				p.OnConnect(c.Form())
			}
		}
	}
	if c.connErr != "" {
		op.Offset(image.Pt(connW*2+gtx.Dp(unit.Dp(12)), 0)).Add(gtx.Ops)
		drawClippedLabel(gtx, mt, labelOpts{
			txt: TruncateMiddle(c.connErr, 40), face: font.Font{}, size: theme.SizeCaption,
			color: theme.Error, w: cardW - connW*2 - gtx.Dp(unit.Dp(20)), h: connH,
		})
	}

	center.Pop()
	return layout.Dimensions{Size: gtx.Constraints.Max}
}
