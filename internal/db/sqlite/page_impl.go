package sqlite

import (
	"context"
	"fmt"

	"fastview/internal/db"
)

// Count returns the exact row count of table. It can be slow on huge
// tables; callers decide (contract comment in db.go).
func (c *Conn) Count(ctx context.Context, table string) (int64, error) {
	if c == nil || c.sq == nil {
		return 0, fmt.Errorf("count: connection closed")
	}
	var n int64
	err := c.sq.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM "+QuoteIdent(table)).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count %s: %w", table, err)
	}
	return n, nil
}

// Page returns one page of rows under the query's sort/filter.
// SortCol is whitelist-validated against the catalog; the filter goes
// through the shared D6 validator. Cells are returned as raw driver
// text bytes; SQL NULL becomes a nil cell.
func (c *Conn) Page(ctx context.Context, q db.PageQuery) (*db.Page, error) {
	if c == nil || c.sq == nil {
		return nil, fmt.Errorf("page: connection closed")
	}
	cols, err := c.columnsFor(ctx, q.Table)
	if err != nil {
		return nil, err
	}
	sqlStr, err := buildPageSQL(q.Table, q, cols)
	if err != nil {
		return nil, err
	}
	rows, err := c.sq.QueryContext(ctx, sqlStr, q.Limit, q.Offset)
	if err != nil {
		return nil, fmt.Errorf("page %s: %w", q.Table, err)
	}
	defer rows.Close()

	page := &db.Page{Offset: q.Offset}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("page %s: scan row: %w", q.Table, err)
		}
		row := make([][]byte, len(vals))
		for i, v := range vals {
			cell, ok := v.([]byte)
			if !ok {
				// Driver may hand back non-slice types for some affinities;
				// normalize through fmt for safety rather than panic at paint.
				if v == nil {
					continue // NULL => nil cell
				}
				row[i] = []byte(fmt.Sprintf("%v", v))
				continue
			}
			row[i] = cell
		}
		page.Rows = append(page.Rows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("page %s: iterate: %w", q.Table, err)
	}
	return page, nil
}

// columnsFor resolves and caches the column list used for validation.
func (c *Conn) columnsFor(ctx context.Context, table string) ([]db.Column, error) {
	c.colsMu.Lock()
	cols, ok := c.colsCache[table]
	c.colsMu.Unlock()
	if ok {
		return cols, nil
	}
	cols, err := c.tableColumns(ctx, table)
	if err != nil {
		return nil, err
	}
	c.colsMu.Lock()
	c.colsCache[table] = cols
	c.colsMu.Unlock()
	return cols, nil
}
