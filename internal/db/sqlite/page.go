package sqlite

import (
	"fmt"
	"strings"

	"fastview/internal/db"
)

// buildPageSQL assembles the paged SELECT for SQLite. SortCol must be a
// catalog-known column (whitelist); table and sort identifiers go
// through QuoteIdent; limit/offset stay parameterized.
func buildPageSQL(table string, q db.PageQuery, cols []db.Column) (string, error) {
	if q.Limit <= 0 {
		return "", fmt.Errorf("page: limit must be > 0, got %d", q.Limit)
	}
	if q.Offset < 0 {
		return "", fmt.Errorf("page: offset must be >= 0, got %d", q.Offset)
	}

	colNames := make(map[string]bool, len(cols))
	for _, c := range cols {
		colNames[strings.ToLower(c.Name)] = true
	}
	hasSort := q.SortCol != "" || q.SortDir != db.SortNone
	if hasSort && !colNames[strings.ToLower(q.SortCol)] {
		return "", fmt.Errorf("page: sort column %q is not a catalog column of %q", q.SortCol, table)
	}
	if err := db.ValidateFilter(q.Filter, cols); err != nil {
		return "", fmt.Errorf("page: %w", err)
	}

	sqlStr := "SELECT * FROM " + QuoteIdent(table)
	if strings.TrimSpace(q.Filter) != "" {
		sqlStr += " WHERE " + q.Filter
	}

	if hasSort {
		dir := "ASC"
		if q.SortDir == db.SortDesc {
			dir = "DESC"
		}
		sqlStr += " ORDER BY " + QuoteIdent(q.SortCol) + " " + dir
	}
	sqlStr += " LIMIT ? OFFSET ?"
	return sqlStr, nil
}
