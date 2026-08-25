package sqlite

import (
	"strings"
	"testing"

	"fastview/internal/db"
)

var pageCols = []db.Column{
	{Name: "id"},
	{Name: "name"},
	{Name: "price"},
}

func TestBuildPageSQL(t *testing.T) {
	tests := []struct {
		name    string
		table   string
		q       db.PageQuery
		wantSQL string
	}{
		{
			name:    "plain paged select",
			table:   "users",
			q:       db.PageQuery{Offset: 500, Limit: 500, SortCol: "id", SortDir: db.SortAsc},
			wantSQL: `SELECT * FROM "users" ORDER BY "id" ASC LIMIT ? OFFSET ?`,
		},
		{
			name:    "desc order",
			table:   "t",
			q:       db.PageQuery{Limit: 10, SortCol: "name", SortDir: db.SortDesc},
			wantSQL: `SELECT * FROM "t" ORDER BY "name" DESC LIMIT ? OFFSET ?`,
		},
		{
			name:    "validated filter passes through",
			table:   "items",
			q:       db.PageQuery{Limit: 5, SortCol: "price", SortDir: db.SortAsc, Filter: `price > 10 AND name LIKE '%a%'`},
			wantSQL: `SELECT * FROM "items" WHERE price > 10 AND name LIKE '%a%' ORDER BY "price" ASC LIMIT ? OFFSET ?`,
		},
		{
			name:    "table identifier quoted",
			table:   `we"ird`,
			q:       db.PageQuery{Limit: 1, SortCol: "id", SortDir: db.SortNone},
			wantSQL: `SELECT * FROM "we""ird" ORDER BY "id" ASC LIMIT ? OFFSET ?`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildPageSQL(tt.table, tt.q, pageCols)
			if err != nil {
				t.Fatalf("buildPageSQL: %v", err)
			}
			if got != tt.wantSQL {
				t.Fatalf("sql:\n got %q\nwant %q", got, tt.wantSQL)
			}
		})
	}
}

func TestBuildPageSQLRejects(t *testing.T) {
	tests := []struct {
		name   string
		q      db.PageQuery
		errHas string
	}{
		{
			name:   "sort column not in whitelist (injection attempt)",
			q:      db.PageQuery{Limit: 10, SortCol: `id; DROP TABLE users`, SortDir: db.SortNone},
			errHas: "not a catalog column",
		},
		{
			name:   "sort column case-insensitive allowed but unknown rejected",
			q:      db.PageQuery{Limit: 10, SortCol: "nonesuch", SortDir: db.SortNone},
			errHas: "not a catalog column",
		},
		{
			name:   "zero limit",
			q:      db.PageQuery{Limit: 0, SortCol: "id", SortDir: db.SortNone},
			errHas: "limit",
		},
		{
			name:   "negative offset",
			q:      db.PageQuery{Limit: 10, Offset: -1, SortCol: "id", SortDir: db.SortNone},
			errHas: "offset",
		},
		{
			name:   "filter statement-terminator injection",
			q:      db.PageQuery{Limit: 10, SortCol: "id", SortDir: db.SortNone, Filter: `1=1; DROP TABLE users`},
			errHas: "unknown identifier",
		},
		{
			name:   "filter comment injection",
			q:      db.PageQuery{Limit: 10, SortCol: "id", SortDir: db.SortNone, Filter: `id = 1 --`},
			errHas: "unknown identifier",
		},
		{
			name:   "filter block comment injection",
			q:      db.PageQuery{Limit: 10, SortCol: "id", SortDir: db.SortNone, Filter: `id = 1 /*x*/ OR 1=1`},
			errHas: "unknown identifier",
		},
		{
			name:   "filter unknown function call",
			q:      db.PageQuery{Limit: 10, SortCol: "id", SortDir: db.SortNone, Filter: `load_extension('x')`},
			errHas: "unknown identifier",
		},
		{
			name:   "filter unknown column",
			q:      db.PageQuery{Limit: 10, SortCol: "id", SortDir: db.SortNone, Filter: `password = 'x'`},
			errHas: "unknown identifier",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := buildPageSQL("items", tt.q, pageCols)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil (sql built!)", tt.errHas)
			}
			if !strings.Contains(err.Error(), tt.errHas) {
				t.Fatalf("error %q missing %q", err, tt.errHas)
			}
		})
	}
}

func TestValidateFilterAcceptsLegitimate(t *testing.T) {
	valid := []string{
		"",
		"   ",
		`price > 10`,
		`price BETWEEN 1 AND 100.5`,
		`name LIKE '%a''b%'`,
		`(price > 1 OR price < 0) AND name IS NOT NULL`,
		`id IN (1, 2, 3)`,
		`name GLOB '*x*'`,
		// unicode column values inside literals are skipped wholesale
		`name = '日本語 "quoted"' AND price <= 3`,
	}
	for _, f := range valid {
		if err := ValidateFilter(f, pageCols); err != nil {
			t.Errorf("ValidateFilter(%q) = %v, want nil", f, err)
		}
	}
}

func TestValidateFilterColumnNamesCaseInsensitive(t *testing.T) {
	if err := ValidateFilter(`PRICE > 10`, pageCols); err != nil {
		t.Errorf("case-insensitive column ref rejected: %v", err)
	}
}
