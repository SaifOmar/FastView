package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"fastview/internal/db"
)

// queryTxOpts makes the console's transaction read-only.
//
// Page needs no such guard because it only ever runs SQL this package built.
// A console statement is arbitrary text typed by a user on a pool FastView
// holds read-write, so read-only has to be the server's decision rather than
// something our parser believes.
var queryTxOpts = pgx.TxOptions{AccessMode: pgx.ReadOnly}

// Query runs one statement inside a read-only transaction under the same
// statement timeout as Page, returning the result set's columns and at most
// rowCap rows. Cells are raw bytes and SQL NULL is a nil cell, as in Page.
func (c *Conn) Query(ctx context.Context, stmt string, rowCap int) ([]db.Column, [][][]byte, error) {
	if c == nil || c.pool == nil {
		return nil, nil, fmt.Errorf("query: connection closed")
	}
	if rowCap <= 0 {
		rowCap = 1
	}
	tx, err := c.pool.BeginTx(ctx, queryTxOpts)
	if err != nil {
		return nil, nil, fmt.Errorf("query: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	if _, err := tx.Exec(ctx, TimeoutStatement()); err != nil {
		return nil, nil, fmt.Errorf("query: set timeout: %w", err)
	}
	rows, err := tx.Query(ctx, stmt)
	if err != nil {
		return nil, nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	fields := rows.FieldDescriptions()
	cols := make([]db.Column, len(fields))
	for i, f := range fields {
		cols[i] = db.Column{Name: f.Name, DBType: oidTypeName(f.DataTypeOID), Nullable: true}
	}

	out := make([][][]byte, 0, 64)
	for rows.Next() {
		vals := make([]any, len(fields))
		ptrs := make([]any, len(fields))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, fmt.Errorf("query: scan row: %w", err)
		}
		out = append(out, normalizeRow(vals))
		if len(out) >= rowCap {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("query: iterate: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, fmt.Errorf("query: commit: %w", err)
	}
	return cols, out, nil
}

func (c *Conn) ExecSQL(ctx context.Context, stmt string) (int64, error) {
	if c == nil || c.pool == nil {
		return 0, fmt.Errorf("exec: connection closed")
	}
	tag, err := c.pool.Exec(ctx, stmt)
	if err != nil {
		return 0, fmt.Errorf("exec: %w", err)
	}
	return tag.RowsAffected(), nil
}

// oidTypeName renders a type OID as the name the grid shows. An unknown OID
// keeps its number rather than becoming an empty header.
func oidTypeName(oid uint32) string {
	if t, ok := pgtype.NewMap().TypeForOID(oid); ok && t.Name != "" {
		return t.Name
	}
	return fmt.Sprintf("oid:%d", oid)
}

// normalizeRow converts scanned values into cell bytes: nil stays nil (SQL
// NULL), []byte passes through, anything else is rendered through fmt.
func normalizeRow(vals []any) [][]byte {
	row := make([][]byte, len(vals))
	for i, v := range vals {
		switch t := v.(type) {
		case nil:
			continue
		case []byte:
			row[i] = t
		default:
			row[i] = []byte(fmt.Sprintf("%v", v))
		}
	}
	return row
}
