package ui

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	uitest "github.com/egoist/mygo/ui"

	"fastview/internal/core"
)

func editableTester(t *testing.T, svc *testService, rows [][]*string) (*UI, *uitest.Tester) {
	t.Helper()
	svc.theme = "system"
	svc.startupArg = "/tmp/test.db"
	svc.openSQLite = func(string) (core.OpenResult, error) {
		return core.OpenResult{
			ID: "s1", Kind: "sqlite", Label: "test.db",
			Catalog: []core.WireNode{{
				Kind: "table", Name: "users", Key: "users", EstRows: int64(len(rows)),
				Writable: true, PKCol: "id",
				Columns: []core.WireColumn{
					{Name: "id", DBType: "INTEGER", IsPK: true, Editable: true, Encoding: core.EncText},
					{Name: "name", DBType: "TEXT", Nullable: true, Editable: true, Encoding: core.EncText},
					{Name: "meta", DBType: "TEXT", Nullable: true, Editable: true, Encoding: core.EncText},
					{Name: "raw", DBType: "BLOB", Nullable: true, Editable: false, Encoding: core.EncBase64},
				},
			}},
		}, nil
	}
	prevSelect := svc.selectTable
	svc.selectTable = func(id, schema, name string) error {
		if prevSelect != nil {
			if err := prevSelect(id, schema, name); err != nil {
				return err
			}
		}
		svc.onEvent(core.EventStream, core.WireStream{Session: id, Gen: 1, Replace: true})
		svc.onEvent(core.EventPage, core.WirePage{Session: id, Gen: 1, Rows: rows, Final: true})
		return nil
	}
	u := New(svc)
	tester := uitest.NewTester(u.View, 1100, 720)
	if err := tester.Click("users"); err != nil {
		t.Fatalf("select users table: %v", err)
	}
	return u, tester
}

func TestFormattingHelpers(t *testing.T) {
	if got := formatHexDump([]byte("Hello, Go!\x00\xff")); !strings.Contains(got, "48 65 6c 6c 6f 2c 20 47") || !strings.Contains(got, "|Hello, Go!..|") {
		t.Fatalf("unexpected hex dump:\n%s", got)
	}
	if got := formatHexDump(nil); got != "(empty)" {
		t.Fatalf("empty hex dump = %q, want (empty)", got)
	}

	pretty, ok := formatPrettyJSON(`{"b":1,"a":[2,3]}`)
	if !ok || !strings.Contains(pretty, "{\n  \"b\": 1,") {
		t.Fatalf("unexpected pretty JSON: ok=%v, got=%q", ok, pretty)
	}
	if _, ok := formatPrettyJSON(`not json`); ok {
		t.Fatal("non-JSON string should not format as JSON")
	}
	if _, ok := formatPrettyJSON(`42`); ok {
		t.Fatal("bare number should not format as JSON")
	}

	tsv := formatTSVRows([][]*string{
		{strptr("1"), nil, strptr("a\tb\nc"), strptr("=SUM(A1)")},
		{strptr("2"), strptr(""), strptr("ok"), strptr("val")},
	})
	want := "1\t\ta b c\t'=SUM(A1)\n2\t\tok\tval"
	if tsv != want {
		t.Fatalf("formatTSVRows = %q, want %q", tsv, want)
	}
}

func TestInlineCellEditCommitAndRevert(t *testing.T) {
	var calls int
	var gotPK, gotCol, gotVal string
	var gotNil bool
	svc := &testService{
		updateCell: func(_ string, pkCol string, pkVal *string, col string, val *string) (*core.WriteResult, error) {
			calls++
			if pkVal != nil {
				gotPK = *pkVal
			}
			gotCol = col
			if val == nil {
				gotNil = true
			} else {
				gotNil = false
				gotVal = *val
			}
			return &core.WriteResult{
				Verified: true,
				Row:      []*string{pkVal, val, strptr(`{"role":"admin"}`), nil},
			}, nil
		},
	}
	u, tester := editableTester(t, svc, [][]*string{
		{strptr("1"), strptr("Ada"), strptr(`{"role":"admin"}`), nil},
		{strptr("2"), strptr("Bob"), strptr(`plain`), nil},
	})

	if err := tester.Click("Ada"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, uitest.KeyF2)
	if !u.activeTab().edit.active {
		t.Fatal("F2 did not open inline editor")
	}
	tester.Key(uitest.Cmd, uitest.KeyA)
	tester.Type("Grace")
	tester.Key(0, uitest.KeyEscape)
	if u.activeTab().edit.active {
		t.Fatal("Escape did not cancel inline edit")
	}
	if calls != 0 {
		t.Fatalf("Escape called UpdateCell %d times, want 0", calls)
	}
	if !tester.HasText("Ada") {
		t.Fatalf("Escape mutated cell text: %v", tester.Texts())
	}

	// Double-click Ada to edit and commit with Enter.
	r, ok := tester.Find("Ada")
	if !ok {
		t.Fatal("could not find Ada cell")
	}
	tester.ClickAt(r.X+2, r.Y+2)
	tester.ClickAt(r.X+2, r.Y+2)
	if !u.activeTab().edit.active {
		t.Fatal("double-click did not open inline editor")
	}
	tester.Key(uitest.Cmd, uitest.KeyA)
	tester.Type("Grace")
	tester.Key(0, uitest.KeyEnter)
	if calls != 1 || gotPK != "1" || gotCol != "name" || gotNil || gotVal != "Grace" {
		t.Fatalf("UpdateCell call = (%d, pk=%q, col=%q, nil=%v, val=%q)", calls, gotPK, gotCol, gotNil, gotVal)
	}
	if u.activeTab().edit.active {
		t.Fatal("Enter did not close inline editor")
	}
	if !tester.HasText("Grace") {
		t.Fatalf("committed cell value not shown: %v", tester.Texts())
	}
	if u.activeTab().selected != 1 {
		t.Fatalf("selected row after commit = %d, want 1 (stepped down)", u.activeTab().selected)
	}
}

func TestInlineEditNullAndBinaryRefusal(t *testing.T) {
	var gotVal *string
	called := false
	svc := &testService{
		updateCell: func(_ string, _ string, _ *string, _ string, val *string) (*core.WriteResult, error) {
			called = true
			gotVal = val
			return &core.WriteResult{}, nil
		},
	}
	blob := base64.StdEncoding.EncodeToString([]byte{0x01, 0x02, 0x03})
	u, tester := editableTester(t, svc, [][]*string{
		{strptr("1"), strptr("Ada"), strptr("note"), strptr(blob)},
	})

	// Binary cell cannot be edited with F2.
	if err := tester.Click("<BLOB 3 bytes>"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, uitest.KeyF2)
	if u.activeTab().edit.active {
		t.Fatal("binary/BLOB cell should not enter inline edit")
	}

	// Edit nullable text cell and set to NULL via checkbox.
	if err := tester.Click("Ada"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, uitest.KeyF2)
	if err := tester.Click("NULL"); err != nil {
		t.Fatalf("click NULL checkbox: %v", err)
	}
	tester.Key(0, uitest.KeyEnter)
	if !called || gotVal != nil {
		t.Fatalf("expected UpdateCell with nil (SQL NULL), called=%v val=%v", called, gotVal)
	}
	if !tester.HasText("NULL") {
		t.Fatalf("cell should display NULL after committing NULL: %v", tester.Texts())
	}
}

func TestInsertRowModal(t *testing.T) {
	var gotCols []string
	var gotVals []*string
	var svc *testService
	svc = &testService{
		insertRow: func(id string, cols []string, vals []*string) error {
			gotCols = append([]string(nil), cols...)
			gotVals = append([]*string(nil), vals...)
			svc.onEvent(core.EventPage, core.WirePage{
				Session: id, Gen: 1, Replace: true, Final: true,
				Rows: [][]*string{
					{strptr("1"), strptr("Ada"), strptr("hi"), nil},
					{strptr("2"), strptr("Linus"), nil, nil},
				},
			})
			return nil
		},
	}
	u, tester := editableTester(t, svc, [][]*string{
		{strptr("1"), strptr("Ada"), strptr("hi"), nil},
	})

	tester.Key(uitest.Cmd, uitest.KeyI)
	if !u.activeTab().insert.open {
		t.Fatal("Cmd+I did not open Insert modal")
	}
	tester.Type("Linus")
	if err := tester.Click("Insert Row"); err != nil {
		t.Fatalf("click Insert Row: %v", err)
	}
	if u.activeTab().insert.open {
		t.Fatal("Insert modal remained open after submit")
	}
	if len(gotCols) != 2 || gotCols[0] != "name" || gotCols[1] != "meta" {
		t.Fatalf("inserted cols = %v, want [name meta]", gotCols)
	}
	if gotVals[0] == nil || *gotVals[0] != "Linus" {
		t.Fatalf("inserted name = %v, want Linus", gotVals[0])
	}
	if !tester.HasText("Linus") {
		t.Fatalf("inserted row not rendered: %v", tester.Texts())
	}
}

func TestDeleteConfirmationAndErrorReconciliation(t *testing.T) {
	var deleteCalls int
	var refreshCalls int
	var failDelete bool
	var svc *testService
	svc = &testService{
		deleteRows: func(_ string, refs []core.RowRef) (int, error) {
			deleteCalls++
			if failDelete {
				return 0, errors.New("foreign key constraint failed")
			}
			return len(refs), nil
		},
		refresh: func(id string) error {
			refreshCalls++
			svc.onEvent(core.EventStream, core.WireStream{Session: id, Gen: 2, Replace: true})
			svc.onEvent(core.EventPage, core.WirePage{
				Session: id, Gen: 2, Replace: true, Final: true,
				Rows: [][]*string{
					{strptr("1"), strptr("Ada"), strptr("hi"), nil},
					{strptr("2"), strptr("Bob"), strptr("ok"), nil},
				},
			})
			return nil
		},
	}
	failDelete = true
	u, tester := editableTester(t, svc, [][]*string{
		{strptr("1"), strptr("Ada"), strptr("hi"), nil},
		{strptr("2"), strptr("Bob"), strptr("ok"), nil},
	})

	if err := tester.Click("Ada"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, uitest.KeyDelete)
	if !u.activeTab().deleteConfirm.open {
		t.Fatal("Delete key did not open confirmation dialog")
	}
	if err := tester.Click("Delete"); err != nil {
		t.Fatalf("confirm Delete: %v", err)
	}
	if deleteCalls != 1 || refreshCalls != 1 {
		t.Fatalf("deleteCalls=%d refreshCalls=%d, want 1 and 1", deleteCalls, refreshCalls)
	}
	if !tester.HasText("foreign key constraint failed") {
		t.Fatalf("expected delete error surfaced in UI, got: %v", tester.Texts())
	}
	if !tester.HasText("Ada") || u.activeTab().totalRows != 2 {
		t.Fatalf("rows were optimistically dropped or not reconciled: totalRows=%d texts=%v", u.activeTab().totalRows, tester.Texts())
	}

	// Now succeed and verify row is removed.
	failDelete = false
	if err := tester.Click("Ada"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, uitest.KeyDelete)
	if err := tester.Click("Delete"); err != nil {
		t.Fatalf("confirm successful Delete: %v", err)
	}
	if u.activeTab().totalRows != 1 || tester.HasText("Ada") || !tester.HasText("Bob") {
		t.Fatalf("successful delete did not update grid cleanly: totalRows=%d texts=%v", u.activeTab().totalRows, tester.Texts())
	}
}

func TestInspectorAndCellViewerJSONAndBlob(t *testing.T) {
	blob := base64.StdEncoding.EncodeToString([]byte("ABCD\x00\x01"))
	u, tester := editableTester(t, &testService{}, [][]*string{
		{strptr("1"), strptr("Ada"), strptr(`{"hello":"world"}`), strptr(blob)},
	})

	if err := tester.Click("Ada"); err != nil {
		t.Fatal(err)
	}
	tester.Key(0, uitest.KeyEnter)
	if !u.activeTab().inspectorOpen {
		t.Fatal("Enter on non-editing row did not open Row Inspector")
	}
	if !tester.HasText("users · Row 1") || !tester.HasText("BLOB") {
		t.Fatalf("Inspector did not show row metadata: %v", tester.Texts())
	}

	// Click JSON column in inspector to open Cell Viewer.
	if err := tester.Click("Inspect meta"); err != nil {
		t.Fatalf("click meta in inspector: %v", err)
	}
	if !u.activeTab().viewer.open {
		t.Fatal("clicking cell in inspector did not open Cell Viewer")
	}
	if !tester.HasText("JSON") || !tester.HasText(`"hello": "world"`) {
		t.Fatalf("Cell Viewer did not indent JSON: %v", tester.Texts())
	}
	if err := tester.Click("Close"); err != nil {
		t.Fatalf("close Cell Viewer: %v", err)
	}

	// Click BLOB cell in inspector to open hex dump Cell Viewer.
	if err := tester.Click("Inspect raw"); err != nil {
		t.Fatalf("click raw in inspector: %v", err)
	}
	if !tester.HasText("BLOB · 6 bytes") || !tester.HasText("41 42 43 44 00 01") {
		t.Fatalf("Cell Viewer did not render BLOB hex dump: %v", tester.Texts())
	}
	if err := tester.Click("Close"); err != nil {
		t.Fatalf("close BLOB Cell Viewer: %v", err)
	}

	// Select NULL cell via inspector and verify NULL Cell Viewer.
	if err := tester.Click("Inspect name"); err != nil {
		t.Fatalf("click name in inspector: %v", err)
	}
	if !tester.HasText("Ada") {
		t.Fatalf("Cell Viewer did not render plain text: %v", tester.Texts())
	}
	if err := tester.Click("Close"); err != nil {
		t.Fatalf("close text Cell Viewer: %v", err)
	}

	// Toggle Inspector off via toolbar button and open View Cell on NULL cell.
	if err := tester.Click("Inspector"); err != nil {
		t.Fatalf("click Inspector toggle: %v", err)
	}
	if u.activeTab().inspectorOpen {
		t.Fatal("Inspector button did not close inspector")
	}
}

func TestViewCellNullAndEditToolbarButton(t *testing.T) {
	u, tester := editableTester(t, &testService{}, [][]*string{
		{strptr("1"), nil, strptr("plain"), nil},
	})
	if err := tester.Click("NULL"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("View Cell"); err != nil {
		t.Fatalf("click View Cell: %v", err)
	}
	if !u.activeTab().viewer.open || !tester.HasText("name") {
		t.Fatalf("View Cell did not open Cell Viewer for NULL cell: %v", tester.Texts())
	}
	if err := tester.Click("Close"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Edit"); err != nil {
		t.Fatalf("click Edit button: %v", err)
	}
	if !u.activeTab().edit.active {
		t.Fatal("Edit toolbar button did not start inline edit")
	}
}

func TestClipboardCopyCellAndRowTSV(t *testing.T) {
	_, tester := editableTester(t, &testService{}, [][]*string{
		{strptr("1"), strptr("Ada"), strptr("notes"), nil},
		{strptr("2"), strptr("Bob"), strptr("=SUM(1,2)"), nil},
	})

	if err := tester.Click("Ada"); err != nil {
		t.Fatal(err)
	}
	tester.Key(uitest.Cmd, uitest.KeyC)
	if got := tester.Clipboard(); got != "Ada" {
		t.Fatalf("Cmd+C clipboard = %q, want Ada", got)
	}

	if err := tester.ClickWith(uitest.Shift, "Bob"); err != nil {
		t.Fatal(err)
	}
	tester.Key(uitest.Shift|uitest.Cmd, uitest.KeyC)
	wantTSV := "1\tAda\tnotes\t\n2\tBob\t'=SUM(1,2)\t"
	if got := tester.Clipboard(); got != wantTSV {
		t.Fatalf("Shift+Cmd+C TSV clipboard = %q, want %q", got, wantTSV)
	}
}
