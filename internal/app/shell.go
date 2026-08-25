// Shell layout: toolbar(48) | sidebar(280) | main(flex) | statusbar(28).
// Placeholder widgets sized per ui.md §1; C's internal/ui/layout.go replaces
// this composition at gate G1.
package app

import (
	"image"
	"image/color"

	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"fastview/internal/ui/theme"
)

type shellWidgets struct {
	btnOpen    widget.Clickable
	btnExport  widget.Clickable
	btnRefresh widget.Clickable
}

func (a *App) layoutShell(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(a.layoutToolbar),
		layout.Flexed(1, a.layoutBody),
		layout.Rigid(a.layoutStatusbar),
	)
}

func (a *App) layoutToolbar(gtx layout.Context) layout.Dimensions {
	gtx.Constraints = layout.Exact(image.Pt(
		gtx.Constraints.Max.X, gtx.Metric.Dp(theme.ToolbarH)))
	fillRect(gtx, theme.Surface)
	return layout.UniformInset(theme.Sp12).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(material.Button(a.th, &a.w.btnOpen, "Open…").Layout),
			layout.Rigid(gap(theme.Sp8)),
			layout.Rigid(material.Button(a.th, &a.w.btnExport, "Export CSV").Layout),
			layout.Rigid(gap(theme.Sp8)),
			layout.Rigid(material.Button(a.th, &a.w.btnRefresh, "Refresh").Layout),
		)
	})
}

func (a *App) layoutBody(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Rigid(a.layoutSidebar),
		layout.Flexed(1, a.layoutMainEmpty),
	)
}

func (a *App) layoutSidebar(gtx layout.Context) layout.Dimensions {
	gtx.Constraints = layout.Exact(image.Pt(
		gtx.Metric.Dp(theme.SidebarW), gtx.Constraints.Max.Y))
	fillRect(gtx, theme.Surface)
	groups := []string{"Tables", "Views", "Indexes"}
	var children []layout.FlexChild
	for _, g := range groups {
		g := g
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Metric.Dp(theme.SidebarItemH)
			return layout.Inset{Left: theme.Sp12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(a.th, g)
				lbl.Color = theme.TextDim
				lbl.TextSize = unit.Sp(13)
				return lbl.Layout(gtx)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (a *App) layoutMainEmpty(gtx layout.Context) layout.Dimensions {
	fillRect(gtx, theme.Bg)
	msg := "Open a database…"
	if snap := a.state.Snapshot(); snap.Connected && !snap.HasSelection {
		msg = "Select a table"
	}
	return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lbl := material.Body1(a.th, msg)
		lbl.Color = theme.TextDim
		return lbl.Layout(gtx)
	})
}

func (a *App) layoutStatusbar(gtx layout.Context) layout.Dimensions {
	snap := a.state.Snapshot()
	gtx.Constraints = layout.Exact(image.Pt(
		gtx.Constraints.Max.X, gtx.Metric.Dp(theme.StatusbarH)))
	fillRect(gtx, theme.Surface)

	dotCol, label := theme.TextFaint, "No connection"
	if snap.Connected {
		dotCol, label = theme.Ok, snap.DSLabel
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: theme.Sp12, Right: theme.Sp4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return statusDot(gtx, dotCol)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			lbl := material.Caption(a.th, label)
			lbl.Color = theme.TextDim
			return lbl.Layout(gtx)
		}),
	)
}

func statusDot(gtx layout.Context, col color.NRGBA) layout.Dimensions {
	r := gtx.Metric.Dp(3)
	defer clip.Ellipse(image.Rect(0, 0, 2*r, 2*r)).Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, col)
	return layout.Dimensions{Size: image.Pt(2*r, 2*r)}
}

func fillRect(gtx layout.Context, col color.NRGBA) {
	defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
	paint.Fill(gtx.Ops, col)
}

func gap(d unit.Dp) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(gtx.Metric.Dp(d), 0)}
	}
}
