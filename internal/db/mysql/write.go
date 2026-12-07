package mysql

import (
	"context"
	"errors"
	"fastview/internal/db"
	"fmt"
	"strings"
)

var ErrNotEditable = errors.New("write: table has no single-column primary key")

func (c *Conn) editableColumns(ctx context.Context, table string) ([]db.Column, string, error) {
	cols, pk, e := c.pageSchema(ctx, table)
	if e != nil {
		return nil, "", e
	}
	if len(pk) != 1 {
		return nil, "", ErrNotEditable
	}
	return cols, pk[0], nil
}
func require(cols []db.Column, n string) (db.Column, error) {
	for _, c := range cols {
		if strings.EqualFold(c.Name, n) {
			return c, nil
		}
	}
	return db.Column{}, fmt.Errorf("column %q is not a catalog column", n)
}
func arg(v []byte) any {
	if v == nil {
		return nil
	}
	return v
}
func (c *Conn) UpdateCell(ctx context.Context, table, pk string, key []byte, col string, val []byte) error {
	cols, actual, e := c.editableColumns(ctx, table)
	if e != nil {
		return e
	}
	if !strings.EqualFold(actual, pk) {
		return ErrNotEditable
	}
	p, e := require(cols, pk)
	if e != nil {
		return e
	}
	v, e := require(cols, col)
	if e != nil {
		return e
	}
	return c.one(ctx, "UPDATE "+quoteTable(table)+" SET "+QuoteIdent(v.Name)+"=? WHERE "+QuoteIdent(p.Name)+"=?", arg(val), arg(key))
}
func (c *Conn) InsertRow(ctx context.Context, table string, cols []string, vals [][]byte) error {
	if len(cols) != len(vals) || len(cols) == 0 {
		return fmt.Errorf("insert: invalid columns and values")
	}
	known, _, e := c.pageSchema(ctx, table)
	if e != nil {
		return e
	}
	names := make([]string, len(cols))
	args := make([]any, len(vals))
	for i, n := range cols {
		x, e := require(known, n)
		if e != nil {
			return e
		}
		names[i] = QuoteIdent(x.Name)
		args[i] = arg(vals[i])
	}
	return c.exec(ctx, "INSERT INTO "+quoteTable(table)+" ("+strings.Join(names, ",")+") VALUES ("+strings.TrimSuffix(strings.Repeat("?,", len(cols)), ",")+")", args...)
}
func (c *Conn) DeleteRow(ctx context.Context, table, pk string, key []byte) error {
	cols, actual, e := c.editableColumns(ctx, table)
	if e != nil {
		return e
	}
	if !strings.EqualFold(actual, pk) {
		return ErrNotEditable
	}
	p, e := require(cols, pk)
	if e != nil {
		return e
	}
	return c.one(ctx, "DELETE FROM "+quoteTable(table)+" WHERE "+QuoteIdent(p.Name)+"=?", arg(key))
}
func quoteTable(t string) string {
	s, n, e := splitTable(t)
	if e != nil {
		return QuoteIdent(t)
	}
	if s == "" {
		return QuoteIdent(n)
	}
	return QuoteIdent(s) + "." + QuoteIdent(n)
}
func (c *Conn) exec(ctx context.Context, q string, args ...any) error {
	_, e := c.sq.ExecContext(ctx, q, args...)
	return e
}
func (c *Conn) one(ctx context.Context, q string, args ...any) error {
	r, e := c.sq.ExecContext(ctx, q, args...)
	if e != nil {
		return e
	}
	n, e := r.RowsAffected()
	if e == nil && n != 1 {
		return fmt.Errorf("write matched %d rows, want exactly 1", n)
	}
	return e
}
