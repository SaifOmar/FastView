package postgres

import (
	"strings"
	"testing"

	"fastview/internal/db"
)

var pgCols = []db.Column{
	{Name: "id"},
	{Name: "name"},
	{Name: "created_at"},
}

func TestBuildPagePlanOffset(t *testing.T) {
	got, err := buildPagePlan(db.PageQuery{
		Table: "public.users", Offset: 1000, Limit: 500,
		SortCol: "name", SortDir: db.SortDesc,
	}, pgCols, nil, "")
	if err != nil {
		t.Fatalf("buildPagePlan: %v", err)
	}
	want := `SELECT * FROM "public"."users" ORDER BY "name" DESC LIMIT $1`
	if got.SQL != want {
		t.Fatalf("sql:\n got %q\nwant %q", got.SQL, want)
	}
	if got.Keyset || got.Limit != 500 {
		t.Fatalf("plan = %+v", got)
	}
}

func TestBuildPagePlanKeyset(t *testing.T) {
	got, err := buildPagePlan(db.PageQuery{
		Table: "users", Limit: 500, SortCol: "", SortDir: db.SortAsc,
	}, pgCols, []string{"id"}, "42")
	if err != nil {
		t.Fatalf("buildPagePlan: %v", err)
	}
	want := `SELECT * FROM "users" WHERE "id" > $1 ORDER BY "id" ASC LIMIT $2`
	if got.SQL != want {
		t.Fatalf("sql:\n got %q\nwant %q", got.SQL, want)
	}
	if !got.Keyset || got.Cursor != "42" || got.Limit != 500 {
		t.Fatalf("plan = %+v", got)
	}
}

func TestBuildPagePlanKeysetDescAndFilter(t *testing.T) {
	got, err := buildPagePlan(db.PageQuery{
		Table: "t", Limit: 10, SortCol: "id", SortDir: db.SortDesc,
		Filter: `name LIKE '%a%'`,
	}, pgCols, []string{"id"}, "7")
	if err != nil {
		t.Fatalf("buildPagePlan: %v", err)
	}
	want := `SELECT * FROM "t" WHERE (name LIKE '%a%') AND "id" < $1 ORDER BY "id" DESC LIMIT $2`
	if got.SQL != want {
		t.Fatalf("sql:\n got %q\nwant %q", got.SQL, want)
	}
}

func TestBuildPagePlanRejects(t *testing.T) {
	tests := []struct {
		name   string
		q      db.PageQuery
		pk     []string
		cursor string
		errHas string
	}{
		{
			name:   "sort column injection via whitelist",
			q:      db.PageQuery{Table: "t", Limit: 5, SortCol: `id; DROP TABLE t`},
			errHas: "not a catalog column",
		},
		{
			name:   "filter statement terminator",
			q:      db.PageQuery{Table: "t", Limit: 5, SortCol: "id", Filter: `1=1; DELETE FROM t`},
			errHas: "unknown identifier",
		},
		{
			name:   "cursor without pk",
			q:      db.PageQuery{Table: "t", Limit: 5, SortCol: "id"},
			cursor: "x",
			errHas: "no primary key",
		},
		{
			name: "cursor on non-pk sort column",
			q:    db.PageQuery{Table: "t", Limit: 5, SortCol: "name"},
			pk:   []string{"id"}, cursor: "x",
			errHas: "cursor applies to PK",
		},
		{
			name:   "malformed qualified table",
			q:      db.PageQuery{Table: "schema.", Limit: 5},
			errHas: "malformed table",
		},
		{
			name:   "zero limit",
			q:      db.PageQuery{Table: "t", Limit: 0},
			errHas: "limit",
		},
		{
			name:   "negative offset",
			q:      db.PageQuery{Table: "t", Limit: 5, Offset: -3},
			errHas: "offset",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := buildPagePlan(tt.q, pgCols, tt.pk, tt.cursor); err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.errHas)
			} else if !strings.Contains(err.Error(), tt.errHas) {
				t.Fatalf("error %q missing %q", err, tt.errHas)
			}
		})
	}
}

func TestTimeoutStatementShape(t *testing.T) {
	s := TimeoutStatement()
	if !strings.HasPrefix(s, "SET LOCAL statement_timeout = '") || !strings.HasSuffix(s, "ms'") {
		t.Fatalf("unexpected timeout statement %q", s)
	}
}

func TestQuoteIdentDoubling(t *testing.T) {
	if got := QuoteIdent(`we"ird`); got != `"we""ird"` {
		t.Fatalf("QuoteIdent = %q", got)
	}
}
