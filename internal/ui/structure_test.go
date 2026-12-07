package ui

import (
	"strings"
	"testing"
	"time"

	"fastview/internal/core"
)

func TestStructureModeRendersAndCopiesDDL(t *testing.T) {
	ddl := "CREATE TABLE users (\n  id INTEGER PRIMARY KEY,\n  name TEXT NOT NULL DEFAULT 'anon'\n);"
	loaded := make(chan struct{}, 1)
	svc := &testService{tableStructure: func(id, schema, name string) (core.TableStructure, error) {
		if id != "s1" || name != "users" {
			t.Errorf("TableStructure(%q, %q, %q)", id, schema, name)
		}
		loaded <- struct{}{}
		return core.TableStructure{
			Columns: []core.ColumnInfo{
				{Name: "id", Type: "INTEGER", PrimaryKey: true},
				{Name: "name", Type: "TEXT", Default: "'anon'"},
			},
			Indexes:     []core.IndexInfo{{Name: "idx_users_name", Unique: true, Columns: []string{"name"}}},
			ForeignKeys: []core.ForeignKeyInfo{{Column: "account_id", RefTable: "accounts", RefColumn: "id", OnDelete: "CASCADE"}},
			DDL:         ddl,
		}, nil
	}}
	u, tester := connectedTester(t, svc)
	if err := tester.Click("users"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("Structure"); err != nil {
		t.Fatalf("switch to Structure: %v", err)
	}
	select {
	case <-loaded:
	case <-time.After(time.Second):
		t.Fatal("TableStructure was not requested")
	}
	deadline := time.Now().Add(time.Second)
	for u.activeTab().structureKey != "users" && time.Now().Before(deadline) {
		tester.Frame()
		time.Sleep(time.Millisecond)
	}
	tester.Frame()
	if u.activeTab().mode != 2 {
		t.Fatalf("mode = %d, want Structure (2)", u.activeTab().mode)
	}
	for _, want := range []string{"Columns", "id", "INTEGER", "PK", "name", "'anon'", "Indexes", "idx_users_name", "UNIQUE", "Foreign Keys", "account_id -> accounts(id)", "ON DELETE CASCADE", "DDL"} {
		if !tester.HasText(want) {
			t.Errorf("Structure view missing %q; texts=%v", want, tester.Texts())
		}
	}
	if got := u.activeTab().structureEditor.Buffer.String(); got != ddl {
		t.Errorf("DDL editor content = %q, want %q", got, ddl)
	}
	if err := tester.Click("Copy DDL"); err != nil {
		t.Fatalf("click Copy DDL: %v", err)
	}
	if got := tester.Clipboard(); !strings.Contains(got, "CREATE TABLE users") || !strings.Contains(got, "DEFAULT 'anon'") {
		t.Errorf("clipboard = %q, want DDL", got)
	}
}
