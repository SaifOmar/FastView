package ui

import (
	"testing"

	uitest "github.com/egoist/mygo/ui"

	"fastview/internal/core"
)

func TestPostgresConnectionURLPasteAndHostPaste(t *testing.T) {
	u := New(&testService{theme: "system"})
	tester := uitest.NewTester(u.View, 1100, 800)
	tester.SetClipboard("postgres://alice:secret@db.example:5544/music?sslmode=require")
	if err := tester.Click("Connection URL"); err != nil {
		t.Fatal(err)
	}
	tester.Key(uitest.Cmd, uitest.KeyV)
	tab := u.activeTab()
	f := &tab.connect
	if f.pgHost != "db.example" || f.pgPort != "5544" || f.pgDatabase != "music" || f.pgUser != "alice" || f.pgPassword != "secret" || f.pgSSLMode != "require" {
		t.Fatalf("pasting connection URL populated form as %+v", *f)
	}

	if err := tester.Click("Host"); err != nil {
		t.Fatal(err)
	}
	tester.SetClipboard("postgresql://bob:pw@other.example/app")
	tester.Key(uitest.Cmd, uitest.KeyV)
	if f.pgHost != "other.example" || f.pgPort != "5432" || f.pgDatabase != "app" || f.pgUser != "bob" || f.pgPassword != "pw" || f.pgSSLMode != "prefer" {
		t.Fatalf("pasting URL into Host populated form as %+v", *f)
	}
}

func TestForeignKeyJumpFiltersReferencedTable(t *testing.T) {
	var generation int
	var appliedFilter string
	svc := &testService{theme: "system", startupArg: "/tmp/test.db"}
	svc.openSQLite = func(string) (core.OpenResult, error) {
		return core.OpenResult{ID: "s1", Kind: "sqlite", Label: "test.db", Catalog: []core.WireNode{
			{Kind: "table", Name: "tracks", Key: "tracks", Columns: []core.WireColumn{
				{Name: "track_id", DBType: "INTEGER", IsPK: true, Encoding: core.EncText},
				{Name: "album_id", DBType: "INTEGER", Encoding: core.EncText},
				{Name: "title", DBType: "TEXT", Encoding: core.EncText},
			}},
			{Kind: "table", Name: "albums", Key: "albums", Columns: []core.WireColumn{
				{Name: "album_id", DBType: "INTEGER", IsPK: true, Encoding: core.EncText},
				{Name: "title", DBType: "TEXT", Encoding: core.EncText},
			}},
		}}, nil
	}
	svc.tableStructure = func(_, _, name string) (core.TableStructure, error) {
		if name == "tracks" {
			return core.TableStructure{ForeignKeys: []core.ForeignKeyInfo{{Column: "album_id", RefTable: "albums", RefColumn: "album_id"}}}, nil
		}
		return core.TableStructure{}, nil
	}
	svc.selectTable = func(id, _, name string) error {
		generation++
		svc.onEvent(core.EventStream, core.WireStream{Session: id, Gen: generation, Replace: true})
		if name == "tracks" {
			svc.onEvent(core.EventPage, core.WirePage{Session: id, Gen: generation, Rows: [][]*string{{strptr("1"), strptr("7"), strptr("Track one")}}, Final: true})
		} else {
			svc.onEvent(core.EventPage, core.WirePage{Session: id, Gen: generation, Rows: [][]*string{{strptr("7"), strptr("Album seven")}}, Final: true})
		}
		return nil
	}
	svc.setFilter = func(id, where string) error {
		appliedFilter = where
		generation++
		svc.onEvent(core.EventStream, core.WireStream{Session: id, Gen: generation, Replace: true})
		svc.onEvent(core.EventPage, core.WirePage{Session: id, Gen: generation, Rows: [][]*string{{strptr("7"), strptr("Album seven")}}, Final: true})
		return nil
	}
	u := New(svc)
	tester := uitest.NewTester(u.View, 1100, 760)
	if err := tester.Click("tracks"); err != nil {
		t.Fatal(err)
	}
	waitForUI(t, tester, func() bool { return u.activeTab().structureKey == "tracks" && tester.HasText("7") })
	if err := tester.RightClick("7"); err != nil {
		t.Fatal(err)
	}
	if err := tester.ChooseMenuItem("Go to albums (album_id = 7)"); err != nil {
		t.Fatal(err)
	}
	waitForUI(t, tester, func() bool { return u.activeTab().activeKey == "albums" && tester.HasText("Album seven") })
	if appliedFilter != `"album_id" = 7` || u.activeTab().filter != appliedFilter {
		t.Fatalf("foreign key filter = %q, state = %q", appliedFilter, u.activeTab().filter)
	}
}

func TestHiddenColumnsKeepGridIndexesAndCanBeRestored(t *testing.T) {
	var updatedColumn string
	svc := &testService{updateCell: func(_ string, _ string, _ *string, col string, value *string) (*core.WriteResult, error) {
		updatedColumn = col
		return &core.WriteResult{Verified: true, Row: []*string{strptr("1"), strptr("Ada"), value}}, nil
	}}
	svc.theme = "system"
	svc.startupArg = "/tmp/test.db"
	svc.openSQLite = func(string) (core.OpenResult, error) {
		return core.OpenResult{ID: "s1", Kind: "sqlite", Label: "test.db", Catalog: []core.WireNode{{
			Kind: "table", Name: "users", Key: "users", EstRows: 1, Writable: true, PKCol: "id",
			Columns: []core.WireColumn{
				{Name: "id", DBType: "INTEGER", IsPK: true, Editable: true, Encoding: core.EncText},
				{Name: "name", DBType: "TEXT", Nullable: true, Editable: true, Encoding: core.EncText},
				{Name: "score", DBType: "INTEGER", Nullable: true, Editable: true, Encoding: core.EncText},
			},
		}}}, nil
	}
	svc.selectTable = func(id, _, _ string) error {
		svc.onEvent(core.EventStream, core.WireStream{Session: id, Gen: 1, Replace: true})
		svc.onEvent(core.EventPage, core.WirePage{Session: id, Gen: 1, Rows: [][]*string{{strptr("1"), strptr("Ada"), strptr("10")}}, Final: true})
		return nil
	}
	u := New(svc)
	tester := uitest.NewTester(u.View, 1100, 720)
	if err := tester.Click("users"); err != nil {
		t.Fatal(err)
	}
	if err := tester.RightClick("name · TEXT"); err != nil {
		t.Fatal(err)
	}
	if err := tester.ChooseMenuItem(`Hide "name"`); err != nil {
		t.Fatal(err)
	}
	if tester.HasText("Ada") || !tester.HasText("1 hidden") {
		t.Fatalf("hidden column state did not update: %v", tester.Texts())
	}
	if err := tester.Click("10"); err != nil {
		t.Fatal(err)
	}
	tester.Key(uitest.Cmd, uitest.KeyC)
	if tester.Clipboard() != "10" {
		t.Fatalf("copy focused visible cell = %q, want 10", tester.Clipboard())
	}
	tester.Key(0, uitest.KeyF2)
	tester.Key(uitest.Cmd, uitest.KeyA)
	tester.Type("11")
	tester.Key(0, uitest.KeyEnter)
	if updatedColumn != "score" {
		t.Fatalf("editing visible second column updated %q, want score", updatedColumn)
	}
	if err := tester.RightClick("score · INTEGER"); err != nil {
		t.Fatal(err)
	}
	if err := tester.ChooseMenuItem(`Show "name"`); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("Ada") || tester.HasText("1 hidden") {
		t.Fatalf("hidden column was not restored: %v", tester.Texts())
	}
}
