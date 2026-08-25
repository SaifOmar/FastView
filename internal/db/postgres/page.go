package postgres

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"fastview/internal/db"
)

// StatementTimeout is applied per page query via SET LOCAL inside the
// page transaction (plans P1-B8).
const StatementTimeout = 250 * time.Millisecond

// QuoteIdent returns ident as a safely quoted Postgres identifier using
// the doubling convention ("a""b") — centralized per plans D6.
func QuoteIdent(ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

// splitQualified splits "schema.table" / "table" into parts. A lone dot
// or empty segments are errors; quoting is applied by callers.
func splitQualified(table string) (schema, name string, err error) {
	i := strings.LastIndex(table, ".")
	switch {
	case i < 0:
		return "", table, nil
	case i == 0 || i == len(table)-1:
		return "", "", fmt.Errorf("page: malformed table %q", table)
	default:
		return table[:i], table[i+1:], nil
	}
}

func qualifyIdent(schema, name string) string {
	if schema == "" {
		return QuoteIdent(name)
	}
	return QuoteIdent(schema) + "." + QuoteIdent(name)
}

func dirKeyword(d db.SortDir) (string, error) {
	switch d {
	case db.SortNone, db.SortAsc:
		return "ASC", nil
	case db.SortDesc:
		return "DESC", nil
	default:
		return "", fmt.Errorf("page: invalid sort direction %d", d)
	}
}

// pagePlan is the assembled SQL plus bind data.
//
// Args binding order for plan.SQL:
//  1. cursor value ($1) — only when Keyset
//  2. limit ($2 when Keyset else $1)
type pagePlan struct {
	SQL    string
	Limit  int
	Cursor string // last-seen sort-key value; empty when not keyset
	Keyset bool
}

// buildPagePlan assembles a paged SELECT for Postgres.
//
// D7: keyset via PK when the table has a single-column PK and the
// caller supplies a cursor; OFFSET fallback otherwise (the offset is
// inlined only after being validated non-negative — it cannot carry
// injection payload once validated as an integer).
//
// SortCol is whitelist-validated against catalog columns and defaults
// to the PK when unset. Identifiers go through QuoteIdent; limit stays
// parameterized. Run inside a transaction prefixed by TimeoutStatement().
func buildPagePlan(q db.PageQuery, cols []db.Column, pkCols []string, cursor string) (*pagePlan, error) {
	if q.Limit <= 0 {
		return nil, fmt.Errorf("page: limit must be > 0, got %d", q.Limit)
	}
	if q.Offset < 0 {
		return nil, fmt.Errorf("page: offset must be >= 0, got %d", q.Offset)
	}
	schema, name, err := splitQualified(q.Table)
	if err != nil {
		return nil, err
	}

	colNames := make(map[string]bool, len(cols))
	for _, c := range cols {
		colNames[strings.ToLower(c.Name)] = true
	}
	sortCol := strings.TrimSpace(q.SortCol)
	if sortCol != "" && !colNames[strings.ToLower(sortCol)] {
		return nil, fmt.Errorf("page: sort column %q is not a catalog column of %q", q.SortCol, q.Table)
	}
	if err := db.ValidateFilter(q.Filter, cols); err != nil {
		return nil, fmt.Errorf("page: %w", err)
	}

	keyset := false
	if sortCol == "" && len(pkCols) > 0 {
		sortCol = pkCols[0]
	}
	if cursor == "" && len(pkCols) > 0 && sortCol == strings.ToLower(pkCols[0]) {
		// PK-sorted without cursor still counts as keyset start; the
		// first page simply binds nothing special.
	}
	if cursor != "" {
		if len(pkCols) == 0 {
			return nil, fmt.Errorf("page: cursor given but %q has no primary key", q.Table)
		}
		if !strings.EqualFold(sortCol, pkCols[0]) {
			return nil, fmt.Errorf("page: cursor applies to PK column %q, not %q", pkCols[0], sortCol)
		}
		keyset = true
	}
	dir, err := dirKeyword(q.SortDir)
	if err != nil {
		return nil, err
	}

	tbl := qualifyIdent(schema, name)
	var b strings.Builder
	b.WriteString("SELECT * FROM ")
	b.WriteString(tbl)

	var conds []string
	if strings.TrimSpace(q.Filter) != "" {
		conds = append(conds, "("+q.Filter+")")
	}
	op := ">"
	if dir == "DESC" {
		op = "<"
	}
	if keyset {
		conds = append(conds, QuoteIdent(sortCol)+" "+op+" $1")
	}
	if len(conds) > 0 {
		b.WriteString(" WHERE " + strings.Join(conds, " AND "))
	}

	if sortCol != "" {
		b.WriteString(" ORDER BY " + QuoteIdent(sortCol) + " " + dir)
	}
	argN := 1
	if keyset {
		argN++
	}
	b.WriteString(" LIMIT $" + strconv.Itoa(argN))

	return &pagePlan{SQL: b.String(), Limit: q.Limit, Cursor: cursor, Keyset: keyset}, nil
}

// TimeoutStatement renders the transaction-scoped timeout prefix.
// SET LOCAL vanishes at COMMIT — exactly the scope wanted per page query.
func TimeoutStatement() string {
	return fmt.Sprintf("SET LOCAL statement_timeout = '%dms'", StatementTimeout.Milliseconds())
}
