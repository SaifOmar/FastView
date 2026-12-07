package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"fastview/internal/db"
)

// seedCatalogDB creates a temp database exercising every Catalog branch.
func seedCatalogDB(t *testing.T) string {
	t.Helper()
	path := t.TempDir() + "/catalog.db"
	s, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("seed open: %v", err)
	}
	defer s.Close()
	stmts := []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL, bio TEXT)`,
		`CREATE TABLE "weird ""table""" (a TEXT, b TEXT)`,
		`CREATE INDEX idx_users_name ON users (name)`,
		`CREATE UNIQUE INDEX idx_weird_a ON "weird ""table""" (a)`,
		`CREATE VIEW user_names AS SELECT name FROM users`,
		`INSERT INTO users VALUES (1, 'ada', NULL)`,
		`ANALYZE`,
	}
	for _, q := range stmts {
		if _, err := s.Exec(q); err != nil {
			t.Fatalf("seed exec %q: %v", q, err)
		}
	}
	return path
}

func findNode(nodes []db.Node, kind db.NodeKind, name string) *db.Node {
	for i := range nodes {
		if nodes[i].Kind == kind && nodes[i].Name == name {
			return &nodes[i]
		}
	}
	return nil
}

func TestCatalogTablesViewsIndexes(t *testing.T) {
	path := seedCatalogDB(t)
	c, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer c.Close()

	nodes, err := c.Catalog(context.Background())
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}

	users := findNode(nodes, db.KindTable, "users")
	if users == nil {
		t.Fatalf("users table missing; nodes=%+v", nodes)
	}
	if users.Schema != "" {
		t.Errorf("sqlite schema must be empty, got %q", users.Schema)
	}
	wantCols := []db.Column{
		{Name: "id", DBType: "INTEGER", Nullable: false, IsPK: true},
		{Name: "name", DBType: "TEXT", Nullable: false, IsPK: false},
		{Name: "bio", DBType: "", Nullable: true, IsPK: false},
	}
	if len(users.Columns) != len(wantCols) {
		t.Fatalf("users columns = %+v, want %+v", users.Columns, wantCols)
	}
	for i, w := range wantCols {
		got := users.Columns[i]
		if got.Name != w.Name || got.Nullable != w.Nullable || got.IsPK != w.IsPK {
			t.Errorf("col %d = %+v, want %+v", i, got, w)
		}
	}
	if users.EstRows <= 0 {
		t.Errorf("EstRows from sqlite_stat1 = %d, want > 0", users.EstRows)
	}

	// The stored name is `weird "table"`; the doubled quote is SQL-literal syntax only.
	if findNode(nodes, db.KindTable, `weird "table"`) == nil {
		t.Errorf("quoted-name table missing from catalog")
	}
	if findNode(nodes, db.KindView, "user_names") == nil {
		t.Errorf("view missing from catalog")
	}
	if n := findNode(nodes, db.KindIndex, "idx_users_name"); n == nil {
		t.Errorf("explicit index missing from catalog")
	} else if len(n.Columns) != 0 {
		t.Errorf("index node should carry no columns, got %+v", n.Columns)
	}
	for _, nd := range nodes {
		if nd.Kind == db.KindIndex && (nd.Name == "sqlite_autoindex_users_1" || stringsHasPrefix(nd.Name, "sqlite_autoindex")) {
			t.Errorf("internal auto-index leaked into catalog: %s", nd.Name)
		}
		if stringsHasPrefix(nd.Name, "sqlite_") {
			t.Errorf("internal object leaked into catalog: %s", nd.Name)
		}
	}
}

func stringsHasPrefix(s, p string) bool {
	return len(s) >= len(p) && s[:len(p)] == p
}

func TestQuoteIdentDoubling(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{`users`, `"users"`},
		{`we"ird`, `"we""ird"`},
		{`a"b"c`, `"a""b""c"`},
	}
	for _, tt := range tests {
		if got := QuoteIdent(tt.in); got != tt.want {
			t.Errorf("QuoteIdent(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestTableStructure(t *testing.T) {
	path := t.TempDir() + "/structure.db"
	s, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT NOT NULL DEFAULT 'anon', email TEXT, account_id INTEGER REFERENCES accounts(id) ON DELETE CASCADE ON UPDATE RESTRICT)`,
		`CREATE TABLE accounts (id INTEGER PRIMARY KEY)`,
		`CREATE UNIQUE INDEX idx_users_email ON users(email)`,
	} {
		if _, err := s.Exec(stmt); err != nil {
			t.Fatalf("seed database: %v", err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	c, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	structure, err := c.TableStructure(context.Background(), "", "users")
	if err != nil {
		t.Fatalf("TableStructure: %v", err)
	}
	if len(structure.Columns) != 4 {
		t.Fatalf("columns = %+v, want 4 columns", structure.Columns)
	}
	if got := structure.Columns[0]; got.Name != "id" || !got.PrimaryKey || got.Nullable {
		t.Errorf("primary key column = %+v", got)
	}
	if got := structure.Columns[1]; got.Name != "name" || got.Nullable || got.Default != "'anon'" {
		t.Errorf("defaulted column = %+v", got)
	}
	if len(structure.Indexes) != 1 || structure.Indexes[0].Name != "idx_users_email" || !structure.Indexes[0].Unique || strings.Join(structure.Indexes[0].Columns, ",") != "email" {
		t.Errorf("indexes = %+v", structure.Indexes)
	}
	if len(structure.ForeignKeys) != 1 {
		t.Fatalf("foreign keys = %+v, want one", structure.ForeignKeys)
	}
	if got := structure.ForeignKeys[0]; got.Column != "account_id" || got.RefTable != "accounts" || got.RefColumn != "id" || got.OnUpdate != "RESTRICT" || got.OnDelete != "CASCADE" {
		t.Errorf("foreign key = %+v", got)
	}
	if !strings.Contains(structure.DDL, "CREATE TABLE users") || !strings.Contains(structure.DDL, "DEFAULT 'anon'") {
		t.Errorf("DDL = %q", structure.DDL)
	}
	if !strings.Contains(structure.DDL, "CREATE TABLE users (\n  id INTEGER PRIMARY KEY,\n  name TEXT NOT NULL DEFAULT 'anon',") {
		t.Errorf("DDL was not formatted onto indented lines: %q", structure.DDL)
	}
}
