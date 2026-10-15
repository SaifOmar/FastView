package sqlite

import (
	"context"
	"fmt"
	"strings"

	"fastview/internal/db"
)

func (c *Conn) FetchRow(ctx context.Context, table, pkCol string, pkVal []byte) ([]db.Column, [][]byte, error) {
	if c == nil || c.sq == nil {
		return nil, nil, ErrNoConn
	}
	cols, err := c.editableColumns(ctx, table)
	if err != nil {
		return nil, nil, err
	}
	var pk db.Column
	found := false
	for _, col := range cols {
		if col.IsPK {
			pk, found = col, true
			break
		}
	}
	if !found || !strings.EqualFold(pkCol, pk.Name) {
		return nil, nil, fmt.Errorf("fetch row: %q is not the single-column primary key", pkCol)
	}
	rows, err := c.sq.QueryContext(ctx, "SELECT * FROM "+QuoteIdent(table)+" WHERE "+QuoteIdent(pk.Name)+" = ? LIMIT 1", valArg(pkVal))
	if err != nil {
		return nil, nil, fmt.Errorf("fetch row %s: %w", table, err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, nil, fmt.Errorf("fetch row %s: %w", table, err)
		}
		return nil, nil, fmt.Errorf("fetch row %s: no row matches the primary key", table)
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, nil, fmt.Errorf("fetch row %s: scan row: %w", table, err)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("fetch row %s: iterate: %w", table, err)
	}
	return cols, normalizeRow(vals), nil
}
