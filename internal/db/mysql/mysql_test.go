package mysql

import (
	"fastview/internal/db"
	"strings"
	"testing"
)

func TestBuildDSNAndTLS(t *testing.T) {
	base := Params{Host: "db", Database: "app", User: "a b", Password: "p@ss", Port: 3307}
	dsn := BuildDSN(base)
	for _, want := range []string{"a b:p@ss@tcp(db:3307)/app"} {
		if !strings.Contains(dsn, want) {
			t.Fatalf("DSN %q missing %q", dsn, want)
		}
	}
	for _, mode := range []string{"preferred", "true", "skip-verify", "false"} {
		if !strings.Contains(BuildDSN(Params{Host: "h", TLS: mode}), "tls="+mode) {
			t.Fatalf("TLS mode %q missing: %s", mode, BuildDSN(Params{Host: "h", TLS: mode}))
		}
	}
	if !strings.Contains(BuildDSN(Params{Host: "h"}), "tcp(h:3306)") {
		t.Fatal("default port missing")
	}
}
func TestQuoteAndPagePlan(t *testing.T) {
	if got := QuoteIdent("a`b"); got != "`a``b`" {
		t.Fatalf("quote = %q", got)
	}
	cols := []db.Column{{Name: "id", DBType: "int", IsPK: true}, {Name: "name", DBType: "varchar"}}
	p, e := buildPagePlan(db.PageQuery{Table: "app.items", Limit: 25, SortCol: "id", SortDir: db.SortAsc, CursorValue: "8"}, cols, []string{"id"})
	if e != nil {
		t.Fatal(e)
	}
	if p.SQL != "SELECT * FROM `app`.`items` WHERE `id` > ? ORDER BY `id` ASC LIMIT ?" || len(p.Args) != 2 || !p.Keyset {
		t.Fatalf("keyset plan = %+v", p)
	}
	p, e = buildPagePlan(db.PageQuery{Table: "items", Offset: 50, Limit: 25}, cols, []string{"id"})
	if e != nil {
		t.Fatal(e)
	}
	if p.SQL != "SELECT * FROM `items` ORDER BY `id` ASC LIMIT ? OFFSET ?" {
		t.Fatalf("offset plan = %+v", p)
	}
}
