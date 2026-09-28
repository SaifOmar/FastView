// Headless end-to-end test harness (P6).
//
// This exists because the test suite had a structural hole: every test covered a
// pure function or the data layer, and not one constructed an App or rendered a
// frame. So "the context menu opens on its own", "Delete does nothing" and
// "there is no field to type into" were all reachable with a fully green suite.
//
// The probe drives the real App — real widgets, real layout, real input router,
// real GPU render — and hands back pixels. Two Gio facts make this work:
//
//   - A zero-value gioapp.Window is a safe sink. Invalidate guards on
//     mayInvalidate (window.go:283) and Option on driver == nil (window.go:294),
//     so both are no-ops. Only Run() needs a real window and it is never called,
//     which is why the harness needs no interface change on App.
//   - A mouse press with no Buttons set is silently dropped
//     (gesture/gesture.go:214), so every synthetic press must carry
//     ButtonPrimary — or ButtonSecondary for a right-click.
package app

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fastview/internal/db"
	"fastview/internal/ui/theme"
	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	xdraw "golang.org/x/image/draw"

	gioapp "gioui.org/app"
	"gioui.org/gpu/headless"
)

// probeID is the pointer identity used by the click helpers. gesture.Click
// matches a release to its press by PointerID, so both must agree.
const probeID = pointer.ID(1)

// probe drives an App headlessly.
type probe struct {
	t      *testing.T
	app    *App
	win    *headless.Window
	router input.Router
	ops    op.Ops
	gtx    layout.Context
	img    *image.RGBA
	start  time.Time
	// w, h are this probe's window size. The geometry helpers default to
	// p.w/p.h but read these, so a test can render at the declared minimum
	// without a second set of constants.
	w, h int
	// conn is the fake connection the fixture installed, for tests that need to
	// steer the adapter itself — holding paging open, for instance — or to
	// connect the App without selecting a table.
	conn    *theme.FakeConn
	catalog []db.Node
	// frames counts rendered frames, which some assertions use as a cheap
	// "nothing changed" signal.
	frames int
}

// newProbe builds a probe at the given size with a hermetic HOME, so neither
// New()'s recents load (app.go:99) nor exportCSV's $HOME write (export_flow.go)
// can touch the developer's real files. Tests that click Export are therefore
// safe to run.
func newProbe(t *testing.T, w, h int) *probe {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	win, err := headless.NewWindow(w, h)
	if err != nil {
		t.Skipf("headless rendering unavailable on this machine: %v", err)
	}
	t.Cleanup(win.Release)

	p := &probe{
		t:     t,
		win:   win,
		img:   image.NewRGBA(image.Rect(0, 0, w, h)),
		w:     w,
		h:     h,
		start: time.Now(),
	}
	p.ops.Reset()
	p.gtx = layout.Context{
		Ops:    &p.ops,
		Source: p.router.Source(),
		// A 1:1 metric keeps dp and px identical, so test coordinates are the
		// same numbers as the layout maths.
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(w, h)),
		Now:         p.start,
	}
	// New() rather than a hand-built App, so the harness exercises the same
	// construction path main() uses. The zero window is the sink described above.
	p.app = New(new(gioapp.Window), "")
	// The theme's shaper is already pinned to Gio's embedded collection by
	// newTheme (P6 phase 0), so rendering here matches the shipped app and is
	// deterministic across machines — which is what the goldens require.
	return p
}

// frame is Run()'s FrameEvent body (app.go:141-145) with the platform window
// replaced by headless.
//
// The order is load-bearing and was the third bug this harness found:
// ops.Reset first (app.NewContext does this at the top), then drainActions so
// posted work lands, then layoutShell, then router.Frame to commit this frame's
// input areas for the NEXT queued event, and only then win.Frame on the SAME
// ops. Resetting before win.Frame renders a blank image.
func (p *probe) frame() {
	p.t.Helper()
	p.ops.Reset()
	p.app.drainActions()
	// Refresh the event source every frame. router.Source() hands back a value
	// that tracks the router, and the router rebinds its queues when the window
	// queues a frame — so a snapshot taken once at setup goes stale. Left stale,
	// p.gtx.Focused keeps reporting the focus from the first frame, and every
	// typing test silently types nothing.
	p.gtx.Source = p.router.Source()
	p.gtx.Now = p.gtx.Now.Add(4 * time.Millisecond)
	p.app.layoutShell(p.gtx)
	p.router.Frame(&p.ops)
	if err := p.win.Frame(&p.ops); err != nil {
		p.t.Fatalf("headless Frame: %v", err)
	}
	if err := p.win.Screenshot(p.img); err != nil {
		p.t.Fatalf("headless Screenshot: %v", err)
	}
	p.frames++
}

// warm renders two frames: one to register the input areas and settle state, one
// to consume anything the first triggered. Tests that assert on a settled screen
// should call this rather than a bare frame.
func (p *probe) warm() {
	p.frame()
	p.frame()
}

// snap returns the app's state snapshot.
func (p *probe) snap() Snapshot { return p.app.state.Snapshot() }

// at reports whether the pixel at x,y is within tolerance of want. A tolerance
// is needed because the renderer antialiases glyph and shape edges.
func (p *probe) at(x, y int) color.RGBA { return p.img.RGBAAt(x, y) }

// assertPixel fails unless the pixel at x,y is close to want. Used for the
// background, panel fills and Accent rings — cheap, robust, and enough to catch
// "this region was never painted" and "the ring is missing" without the
// brittleness of a whole-frame comparison.
func (p *probe) assertPixel(x, y int, want color.RGBA, what string) {
	p.t.Helper()
	got := p.at(x, y)
	if !colorsClose(got, want) {
		p.t.Errorf("%s: pixel at (%d,%d) = %v, want close to %v", what, x, y, got, want)
	}
}

// litCount returns how many pixels in a rectangle differ from the background.
// It answers "is anything drawn here" without caring what, which is the right
// question for a region that should contain a control.
func (p *probe) litCount(rect image.Rectangle) int {
	p.t.Helper()
	r := rect.Intersect(p.img.Bounds())
	if r.Empty() {
		p.t.Fatalf("probe region %v is outside the window %v", rect, p.img.Bounds())
	}
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if p.at(x, y) != p.at(r.Min.X, r.Min.Y) {
				n++
			}
		}
	}
	return n
}

// clickAt sends a full primary click at x,y: press, a frame, release, a frame.
func (p *probe) clickAt(x, y int) {
	p.t.Helper()
	p.press(x, y, pointer.ButtonPrimary)
	p.frame()
	p.release(x, y, pointer.ButtonPrimary)
	p.frame()
}

// rightClickAt sends a full secondary click, which is what opens the context
// menu.
func (p *probe) rightClickAt(x, y int) {
	p.t.Helper()
	p.press(x, y, pointer.ButtonSecondary)
	p.frame()
	p.release(x, y, pointer.ButtonSecondary)
	p.frame()
}

// dragFromTo presses at one point, moves through the intermediate points, and
// releases, which is what a column-resize drag is. The intermediate moves matter:
// a drag is a stream, and a single jump does not exercise the same path.
func (p *probe) dragFromTo(x0, y0, x1, y1 int) {
	p.t.Helper()
	p.press(x0, y0, pointer.ButtonPrimary)
	p.frame()
	steps := 8
	for i := 1; i <= steps; i++ {
		x := x0 + (x1-x0)*i/steps
		y := y0 + (y1-y0)*i/steps
		// Move, not Drag: Gio rejects a queued Drag outright and synthesises
		// drags itself from moves that arrive while a button is held
		// (io/input/pointer.go:754). A harness that queued Drag directly would
		// panic rather than exercise the drag.
		p.router.Queue(pointer.Event{
			Position:  f32.Pt(float32(x), float32(y)),
			Buttons:   pointer.ButtonPrimary,
			Source:    pointer.Mouse,
			Kind:      pointer.Move,
			PointerID: probeID,
			Time:      p.gtx.Now.Sub(p.start),
		})
		p.frame()
	}
	p.release(x1, y1, pointer.ButtonPrimary)
	p.frame()
}

func (p *probe) press(x, y int, b pointer.Buttons) {
	p.router.Queue(pointer.Event{
		Position:  f32.Pt(float32(x), float32(y)),
		Buttons:   b,
		Source:    pointer.Mouse,
		Kind:      pointer.Press,
		PointerID: probeID,
		Time:      p.gtx.Now.Sub(p.start),
	})
}

func (p *probe) release(x, y int, b pointer.Buttons) {
	p.router.Queue(pointer.Event{
		Position:  f32.Pt(float32(x), float32(y)),
		Buttons:   b,
		Source:    pointer.Mouse,
		Kind:      pointer.Release,
		PointerID: probeID,
	})
}

// typeIn appends text at the end of whatever is focused. It must queue
// key.EditEvent, not key.Event: Gio's Editor does not synthesise text from key
// events — that is the OS input layer's job — so a key.Event-based "typing" test
// would silently type nothing.
func (p *probe) typeIn(s string) {
	p.t.Helper()
	// Replace the field's contents in a single edit, the way typing over a
	// selection does. Going through select-all would make every typing test also
	// depend on the editor's Ctrl+A, which is a separate behaviour from "the text
	// the user typed reaches the field".
	n := len([]rune(p.app.editorBar.Value()))
	p.router.Queue(key.EditEvent{Text: s, Range: key.Range{Start: 0, End: n}})
	p.frame()
}

// clearFocused empties the focused editor, by selecting all and replacing with
// nothing.
func (p *probe) clearFocused() {
	p.t.Helper()
	n := len([]rune(p.focusedText()))
	p.router.Queue(key.EditEvent{
		Text:  "",
		Range: key.Range{Start: 0, End: n},
	})
	p.frame()
}

// focusedText returns the text of the editor that currently has focus, whichever
// widget owns it. The editor bar is the one the shell focuses for cell editing.
func (p *probe) focusedText() string {
	if p.app.editorBar != nil && p.gtx.Focused(p.app.editorBar.EditorTag()) {
		return p.app.editorBar.Value()
	}
	return ""
}

// releaseFieldToGrid hands the keyboard back to the grid.
//
// Clicking a cell focuses the editor bar, which is the whole point of the
// always-visible field: you click a cell and type. While it holds focus the
// arrow keys act on the caret rather than moving the selection, so a test that
// wants to drive the grid from the keyboard has to leave the field first —
// exactly as a user does with Escape.
func (p *probe) releaseFieldToGrid() {
	p.t.Helper()
	p.keyPress(key.NameEscape, 0)
}

// keyPress sends one key press then one key release, each in its own frame.
func (p *probe) keyPress(k key.Name, m key.Modifiers) {
	p.t.Helper()
	// The press and the release must land in *different* frames. Queueing both
	// at once lets the key router coalesce them, and the app then never sees the
	// press: alternating presses were silently dropped, which looks exactly like
	// a broken key map but is a harness artefact.
	p.router.Queue(key.Event{Name: k, Modifiers: m, State: key.Press})
	p.frame()
	p.router.Queue(key.Event{Name: k, Modifiers: m, State: key.Release})
	p.frame()
}

// pump renders frames until cond is true or the budget runs out, yielding between
// frames so the app's worker goroutines actually get scheduled.
//
// A write takes three goroutine hops (runWrite → post → loadPages → post), so
// without the sleep the loop spins through its whole budget in microseconds and
// the workers never run.
func (p *probe) pump(what string, cond func() bool, budget int) {
	p.t.Helper()
	for i := 0; i < budget; i++ {
		if cond() {
			return
		}
		p.frame()
		time.Sleep(500 * time.Microsecond)
	}
	if !cond() {
		p.t.Fatalf("timed out after %d frames waiting for %s", budget, what)
	}
}

// pumpRow waits for a specific cell to reach a value. Asserting on the value
// rather than on Loading is deliberate: Loading is stale-true between hops, so
// pumping on it returns instantly and proves nothing.
func (p *probe) pumpCell(what string, row, col int, want string) {
	p.t.Helper()
	p.pump(what, func() bool {
		sn := p.snap()
		if row < 0 || row >= len(sn.Rows) || col >= len(sn.Rows[row]) {
			return false
		}
		return string(sn.Rows[row][col]) == want
	}, 400)
}

// --- image comparison ------------------------------------------------------
//
// Gated on GOLDEN_UPDATE=1 to regenerate, so a deliberate visual change is a
// reviewed act rather than an accident.

// goldenPath is where baseline PNGs live.
func goldenPath(name string) string { return filepath.Join("testdata", "golden", name+".png") }

// assertGolden compares the current frame against a baseline. With
// GOLDEN_UPDATE=1 it writes the baseline instead, so a deliberate visual change
// is explicit.
//
// The comparison is Gio's own YIQ perceptual distance (from
// gpu/internal/rendertest), not an RGB sum: a raw threshold flakes on every
// antialiased glyph edge, which is most of this UI.
func (p *probe) assertGolden(name string) {
	p.t.Helper()
	ref := goldenPath(name)
	if os.Getenv("GOLDEN_UPDATE") == "1" {
		if err := os.MkdirAll(filepath.Dir(ref), 0o755); err != nil {
			p.t.Fatalf("mkdir goldens: %v", err)
		}
		if err := png.Encode(p.fileWriter(ref), p.img); err != nil {
			p.t.Fatalf("write golden %s: %v", ref, err)
		}
		p.t.Logf("wrote golden %s", ref)
		return
	}
	want, err := loadGolden(ref)
	if err != nil {
		p.t.Fatalf("%v\n  regenerate with: GOLDEN_UPDATE=1 go test ./internal/app/ -run %s", err, name)
	}
	if diff, total := compareRGBA(p.img, want); diff != 0 {
		frac := float64(diff) / float64(total)
		if frac <= goldenBudget {
			// Within the rasteriser's jitter. Say so rather than passing in
			// silence, so a suite that has quietly started comparing almost
			// nothing is visible.
			p.t.Logf("golden %s: %d/%d samples differ (%.4f%%), within the %.2f%% rasteriser budget",
				name, diff, total, frac*100, goldenBudget*100)
			return
		}
		p.t.Errorf("golden %s: %d of %d samples differ (%.3f%%, budget %.2f%%)\n  regenerate with: GOLDEN_UPDATE=1 go test ./internal/app/ -run %s",
			name, diff, total, frac*100, goldenBudget*100, name)
		// Always leave a copy of what was actually rendered: a diff count alone
		// does not tell you what moved.
		if out := os.Getenv("GOLDEN_DUMP_DIR"); out != "" {
			dst := filepath.Join(out, name+".png")
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
				_ = png.Encode(p.fileWriter(dst), p.img)
				p.t.Logf("wrote actual frame to %s", dst)
			}
		}
	}
}

// goldenScale is the factor goldens are compared at.
//
// The headless rasteriser's glyph placement is not bit-stable: the same frame
// renders one glyph a pixel to the left under `-race` than without it, which
// showed up as 55 differing pixels out of 960,000 in a single label. Comparing
// every pixel exactly therefore makes the suite depend on machine speed, and
// loosening the colour threshold until a shifted glyph passes would throw away
// the thing a golden is for.
//
// Halving the resolution is the honest middle: a one-pixel displacement averages
// away inside a 2x2 block, while anything structural — a moved panel, a changed
// palette, a missing control — still differs loudly. This is deliberately the
// only tolerance in the harness. Targeted probes assert one exact colour at one
// exact pixel with colorsClose and get none of it, so exactness is covered
// there and the goldens are left to answer "does this still look right".
const goldenScale = 2

// goldenThreshold is the YIQ distance allowed between two samples.
const goldenThreshold = 0.02

// goldenBudget is the fraction of samples allowed to differ before a golden
// fails.
//
// This is a measured allowance, not a guess. Rasteriser jitter — the same frame
// rendering one glyph a pixel off under `-race` — measures at 0.01% of samples.
// The smallest change worth catching, shifting a panel colour by 6 of 255,
// measures at 35%. The budget sits three orders of magnitude above the noise and
// two below the signal, and the exact counts are in the failure message, so a
// regression that creeps toward the budget is visible rather than silent.
const goldenBudget = 0.005

// compareRGBA counts the sampled positions that differ perceptibly between two
// frames, after downscaling both by goldenScale.
//
// There is deliberately no "are these the same image" shortcut. An earlier
// version hashed a downscaled copy and returned "no difference" on a hash match,
// which is a false pass: downscaling averages away exactly the small differences
// a golden is supposed to catch, and a hash can only ever prove two images are
// equal, never that they are not. Every sample is compared.
func compareRGBA(got, want *image.RGBA) (diff, total int) {
	if got.Bounds() != want.Bounds() {
		return -1, 0 // size mismatch; -1 is always non-zero, so it fails
	}
	gs, ws := downscale(got), downscale(want)
	for y := 0; y < gs.Bounds().Dy(); y++ {
		for x := 0; x < gs.Bounds().Dx(); x++ {
			g, w := gs.RGBAAt(x, y), ws.RGBAAt(x, y)
			if !yiqEqApprox(g, w, goldenThreshold) || !alphaClose(g, w) {
				diff++
			}
			total++
		}
	}
	return diff, total
}

// downscale halves an image for comparison. CatmullRom is the filter the
// renderer uses when it scales, so a downscale and an upscale agree.
func downscale(img *image.RGBA) *image.RGBA {
	b := img.Bounds()
	w, h := max(1, b.Dx()/goldenScale), max(1, b.Dy()/goldenScale)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(out, out.Bounds(), img, b, xdraw.Over, nil)
	return out
}

func loadGolden(path string) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(out, out.Bounds(), src, b.Min, xdraw.Src)
	return out, nil
}

func (p *probe) fileWriter(path string) *os.File {
	p.t.Helper()
	f, err := os.Create(path)
	if err != nil {
		p.t.Fatalf("create %s: %v", path, err)
	}
	p.t.Cleanup(func() { f.Close() })
	return f
}

// yiqEqApprox and alphaClose are copied from Gio's own render tests
// (gpu/internal/rendertest/util_test.go), which is the reference for golden
// comparison in this ecosystem. A naive RGB sum flakes on antialiasing.
func yiqEqApprox(c1, c2 color.RGBA, threshold float64) bool {
	// Constants from Gio.
	const (
		rY  = 0.29889531
		gY  = 0.58662247
		bY  = 0.11448223
		rI  = 0.59597799
		gI  = -0.27417610
		bI  = -0.32180189
		rQ  = 0.21147017
		gQ  = 0.52261711
		bQ  = 0.31114694
		thY = 0.5053 * 35215.0
		thI = 0.299 * 35215.0
		thQ = 0.1957 * 35215.0
	)
	r1, g1, b1 := float64(c1.R), float64(c1.G), float64(c1.B)
	r2, g2, b2 := float64(c2.R), float64(c2.G), float64(c2.B)

	y1 := rY*r1 + gY*g1 + bY*b1
	i1 := rI*r1 + gI*g1 + bI*b1
	q1 := rQ*r1 + gQ*g1 + bQ*b1
	y2 := rY*r2 + gY*g2 + bY*b2
	i2 := rI*r2 + gI*g2 + bI*b2
	q2 := rQ*r2 + gQ*g2 + bQ*b2

	dy, di, dq := y1-y2, i1-i2, q1-q2
	return dy*dy/thY+di*di/thI+dq*dq/thQ <= threshold*threshold
}

func alphaClose(c1, c2 color.RGBA) bool {
	delta := int(c1.A) - int(c2.A)
	return delta > -8 && delta < 8
}

func colorsClose(c1, c2 color.RGBA) bool {
	const delta = 0.01
	return yiqEqApprox(c1, c2, delta) && alphaClose(c1, c2)
}

// --- geometry -------------------------------------------------------------
//
// The E2E tests need window coordinates, and hardcoding raw pixel numbers makes
// them silently click the wrong thing the moment the layout changes. So the
// coordinates are derived from the same tokens the layout is built from, and
// TestProbeGeometryIsCurrent verifies the derivation against a real render — if
// the shell's layout shifts, that test fails rather than the click tests
// mysteriously missing their target.

const (
	// probeW / probeH are the default window the geometry helpers are calibrated
	// for. The helpers read the probe's own size, so a test may render at another
	// size — the app's declared minimum, say — without a second set of constants.
	probeW, probeH = 1200, 800
	// Sidebar occupies the left 280dp; the grid body starts to its right.
	probeSidebarW = 280
)

// gridRowY is the window y at the centre of data row n. The first data row sits
// at probeGridBodyTop, which the shell derives from the toolbar, the filter row,
// the grid's horizontal scrollbar and its sticky header.
const probeGridBodyTop = 104

func gridRowY(n int) int { return probeGridBodyTop + 28*n + 14 }

// headerRowY is the window y at the centre of the column header, directly above
// the first data row and 28dp tall.
func headerRowY() int { return probeGridBodyTop - 28/2 }

// gridColX is the window x at the centre of grid column i. Default widths are
// 120dp for every column of the fake tables, and the grid starts at the
// sidebar's right edge.
func gridColX(i int) int { return probeSidebarW + 120*i + 60 }

// hoverAt moves the pointer without pressing. Gio's pointer router needs a Move
// to update which widget is under the cursor, which is what drives the sidebar's
// hover highlight.
func (p *probe) hoverAt(x, y int) {
	p.t.Helper()
	p.router.Queue(pointer.Event{
		Position:  f32.Pt(float32(x), float32(y)),
		Kind:      pointer.Move,
		Buttons:   0,
		Source:    pointer.Mouse,
		PointerID: probeID,
		Time:      p.gtx.Now.Sub(p.start),
	})
	p.frame()
}

// sidebarRowY returns a window y that lands on the named sidebar row, found by
// hovering. Scanning is safe because hover does not mutate catalog state, and
// looking the row up by name is what keeps the tests honest: a click on a table
// row toggles its children and shifts the rows beneath it, so any fixed offset
// would be testing the wrong row after the first click.
func (p *probe) sidebarRowY(label string) int {
	p.t.Helper()
	for y := 0; y < 600; y += 2 {
		p.hoverAt(120, y)
		if p.app.sidebar.HoverKey() == label {
			return y
		}
	}
	p.t.Fatalf("no sidebar row named %q is visible at 1200x800; the catalog layout changed", label)
	return -1
}

// clickSidebarRow clicks the named sidebar row.
func (p *probe) clickSidebarRow(label string) {
	p.t.Helper()
	p.clickAt(120, p.sidebarRowY(label))
}

// newProbeWithFake builds a probe already browsing the in-memory fake database,
// so tests that need data do not each repeat the connect dance.
func newProbeWithFake(t *testing.T, w, h int) *probe {
	t.Helper()
	p := newProbe(t, w, h)
	fc := theme.NewFakeConn(20)
	nodes, err := fc.Catalog(context.Background())
	if err != nil {
		t.Fatalf("fake catalog: %v", err)
	}
	p.app.state.OpenConn(fc, "fake", "fake.db", nodes)
	p.app.state.SetView(viewBrowse)
	// Select the first editable table and wait for its rows, so a test can
	// interact with the grid rather than the "Select a table" hint.
	p.conn, p.catalog = fc, nodes
	first := firstEditable(nodes)
	if first.Name == "" {
		t.Fatal("the fake catalog has no editable table")
	}
	p.app.selectNode(first)
	p.warm()
	p.pump("the fake table's rows", func() bool { return len(p.snap().Rows) > 0 }, 400)
	return p
}

// cellText is the value the grid currently holds at row, col, or "" when the
// cell is not loaded. Reading the reloaded grid is the only honest check that a
// write landed: the editor field still shows what the user typed whether or not
// the database ever saw it.
func (p *probe) cellText(row, col int) string {
	sn := p.snap()
	if row < 0 || row >= len(sn.Rows) || col < 0 || col >= len(sn.Rows[row]) {
		return ""
	}
	return string(sn.Rows[row][col])
}

// state is the app's state, for assertions about it directly.
func (p *probe) state() *State { return &p.app.state }

// pumpFieldFocused renders until the editor bar's field holds focus. The one
// condition worth pumping on for anything that opens an edit: the focus command
// is issued on the frame *after* the click that asked for it, so a test that
// pumps on some already-true condition would render nothing and then find the
// field unfocused.
func (p *probe) pumpFieldFocused(what string) {
	p.t.Helper()
	p.pump(what, func() bool {
		return p.gtx.Focused(p.app.editorBar.EditorTag())
	}, 200)
}

// connectNoSelection connects the App to the fake catalog without selecting a
// table, for the paths that must behave when nothing is chosen.
func (p *probe) connectNoSelection() {
	p.t.Helper()
	fc := theme.NewFakeConn(20)
	nodes, err := fc.Catalog(context.Background())
	if err != nil {
		p.t.Fatalf("fake catalog: %v", err)
	}
	p.conn, p.catalog = fc, nodes
	p.app.state.OpenConn(fc, "fake", "fake.db", nodes)
	p.app.state.SetView(viewBrowse)
	p.warm()
}

// clickEditorBarButton clicks the named editor-bar button, found by hovering for
// it. The bar lays its buttons out from the right edge using token-derived
// offsets, so a hardcoded pixel would break the moment a spacing token changed.
func (p *probe) clickEditorBarButton(name string) {
	p.t.Helper()
	x, y := p.editorBarButtonAt(name)
	p.clickAt(x, y)
}

// editorBarButtonAt finds the named button in the bar's bottom strip.
//
// The bar is 28dp tall and the buttons sit on its vertical centre, so the search
// is one pass down the right-hand edge to find the strip and one pass along it to
// find the button. Scanning the whole rectangle instead would cost thousands of
// frames per click, because every hover is a full render.
func (p *probe) editorBarButtonAt(name string) (int, int) {
	p.t.Helper()
	// Sweep down the right-hand edge: the first strip that reports a button is
	// the bar's. The window is walked from the bottom because the bar is the last
	// element of the body pane, above the status bar.
	y := -1
	for yy := p.h - 2; yy > p.h-80; yy -= 2 {
		p.hoverAt(p.w-30, yy)
		if p.app.editorBar.HoveredButton() != "" {
			y = yy
			break
		}
	}
	if y < 0 {
		p.t.Fatalf("the editor bar's button strip is not at the bottom of a %dx%d window", p.w, p.h)
	}
	for x := p.w - 2; x > probeSidebarW; x -= 3 {
		p.hoverAt(x, y)
		if p.app.editorBar.HoveredButton() == name {
			return x, y
		}
	}
	p.t.Fatalf("no editor-bar button named %q is visible at %dx%d", name, p.w, p.h)
	return 0, 0
}

// clickDialogButton clicks Confirm or Cancel on the confirmation dialog.
//
// Two passes: one down the card's centre line to find the button strip, then one
// along it. A flat sweep of the rectangle would be tens of thousands of frames,
// because every hover is a full render.
func (p *probe) clickDialogButton(name string) {
	p.t.Helper()
	// The card's button pair sits on one row near its lower right, but the card's
	// width depends on its text, so probe a few x positions rather than betting on
	// one: walk down looking for any row that reports a button, then walk along it.
	y := -1
	for yy := p.h / 4; yy < p.h && y < 0; yy += 4 {
		for _, xx := range []int{p.w - 100, p.w - 140, p.w - 180, p.w - 220, p.w - 260} {
			p.hoverAt(xx, yy)
			if p.app.confirm.HoveredButton() != "" {
				y = yy
				break
			}
		}
	}
	if y < 0 {
		p.t.Fatalf("the confirmation dialog has no button strip at %dx%d", p.w, p.h)
	}
	for x := p.w - 2; x > p.w/3; x -= 3 {
		p.hoverAt(x, y)
		if p.app.confirm.HoveredButton() == name {
			p.clickAt(x, y)
			return
		}
	}
	p.t.Fatalf("no dialog button named %q is visible at %dx%d", name, p.w, p.h)
}

// saveEdit clicks Save and waits for the write to land, which is the property
// that matters: the reload has to bring the new value back into the grid.
func (p *probe) saveEdit(want string) {
	p.t.Helper()
	p.clickEditorBarButton("Save")
	p.pump("the write to land in the grid", func() bool { return p.cellText(0, 0) == want }, 400)
}

// clickToolbarButton clicks the named toolbar button, found by hovering for it.
func (p *probe) clickToolbarButton(name string) {
	p.t.Helper()
	x, y := p.toolbarButtonAt(name)
	p.clickAt(x, y)
}

// toolbarButtonAt finds the named toolbar button.
func (p *probe) toolbarButtonAt(name string) (int, int) {
	p.t.Helper()
	// The toolbar is the top strip of the window.
	// The toolbar is the top strip; its buttons are 28dp tall, so one pass down
	// the left edge finds the row and one pass along it finds the button.
	y := -1
	for yy := 4; yy < 44; yy++ {
		p.hoverAt(60, yy)
		if p.app.HoveredToolbarButton() != "" {
			y = yy
			break
		}
	}
	if y < 0 {
		p.t.Fatalf("the toolbar's button strip is not at the top of a %dx%d window", p.w, p.h)
	}
	for x := 0; x < p.w; x += 3 {
		p.hoverAt(x, y)
		if p.app.HoveredToolbarButton() == name {
			return x, y
		}
	}
	p.t.Fatalf("no toolbar button named %q is visible at %dx%d", name, p.w, p.h)
	return 0, 0
}

// gridContains reports whether any loaded cell holds s. For writes, "is the value
// in the grid" is the only honest check: the editor field keeps showing whatever
// was typed whether or not the statement ever ran.
func (p *probe) gridContains(s string) bool {
	for _, row := range p.snap().Rows {
		for _, cell := range row {
			if string(cell) == s {
				return true
			}
		}
	}
	return false
}

// statusCentre is the status bar's centre slot in window coordinates: the region
// between the connection pill and the right-hand timing. The message is the only
// thing that ever draws there, so "is anything in it" answers "can the user read
// the message" — which is not the same question as "is the string in the struct".
func (p *probe) statusCentre() image.Rectangle {
	return image.Rect(200, p.h-26, 600, p.h-2)
}

// statusMessagePainted is how many pixels the status bar's centre slot has. Zero
// means the message is invisible to the user no matter what Message() says.
func (p *probe) statusMessagePainted() int { return p.litCount(p.statusCentre()) }

// assertMessageVisible requires that `trigger` produces a message the user can
// actually see, not merely one that reached the struct.
//
// This distinction is not pedantic. A status bar whose message never fades in
// still returns the right string from Message(), so an assertion on the string
// passes while the screen shows nothing — which is exactly what happened here
// for every refusal the app reports.
func (p *probe) assertMessageVisible(what string, trigger func()) string {
	p.t.Helper()
	// The slot must start empty, or a leftover message would make this vacuous.
	p.app.statusbar.ClearMessage()
	p.frame()
	if n := p.statusMessagePainted(); n != 0 {
		p.t.Fatalf("%s: the status bar's centre slot already has %d pixels painted before %s, so the check would prove nothing", what, n, what)
	}

	trigger()
	// Wait for a settled message, not the "<verb>…" busy indicator that is posted
	// the moment a write starts. editBusy is the app's own "a write is in flight"
	// flag, so requiring it to clear is what makes this wait for the outcome
	// rather than the intent. For triggers that are not writes it is already
	// false and the condition reduces to "something was reported".
	p.pump(what+" to be reported", func() bool {
		return p.app.statusbar.Message() != "" && !p.app.editBusy
	}, 200)

	msg := p.app.statusbar.Message()
	if msg == "" {
		p.t.Fatalf("%s: nothing was reported at all", what)
	}
	if n := p.statusMessagePainted(); n == 0 {
		p.t.Fatalf("%s: the message %q is in the struct but nothing is painted — the user cannot see it", what, msg)
	}
	return msg
}

// clickErrorRetry clicks the error panel's Retry button, found by hovering for
// it. The card is centred in the grid panel and the button is centred in the
// card, so one pass down that line finds the row and one pass along it finds the
// button. Sweeping the whole card would cost tens of thousands of frames, since
// every hover is a full render.
func (p *probe) clickErrorRetry() {
	p.t.Helper()
	// The card is centred in the grid panel, which starts after the sidebar.
	midX := (probeSidebarW + p.w) / 2
	y := -1
	for yy := probeGridBodyTop; yy < p.h && y < 0; yy += 4 {
		p.hoverAt(midX, yy)
		if p.app.errPanel.RetryHovered() {
			y = yy
			break
		}
	}
	if y < 0 {
		p.t.Fatal("the error panel has no Retry button on screen")
	}
	for x := midX - 140; x < midX+140; x += 4 {
		p.hoverAt(x, y)
		if p.app.errPanel.RetryHovered() {
			p.clickAt(x, y)
			return
		}
	}
	p.t.Fatal("the Retry button appeared then disappeared while scanning it")
}
