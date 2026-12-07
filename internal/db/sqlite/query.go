package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"

	"fastview/internal/db"
)

// BuildReadOnlyDSN renders the DSN for the query console's own handle.
//
// Two layers, both enforced by SQLite rather than by us: mode=ro refuses a
// write at the file level, and query_only(1) refuses it inside the engine.
// A toy console does not need a real sandbox, but it should not be one typo
// away from writing to the user's database.
func BuildReadOnlyDSN(path string) string {
	q := url.Values{}
	q.Set("mode", "ro")
	q.Set("_pragma", "query_only(1)")
	return fileURI(path, q)
}

// OpenReadOnly opens the console's handle on the same file. It is a second
// connection on purpose: query_only is a per-connection pragma, so putting it
// on the browsing handle would reject every edit in the grid.
func OpenReadOnly(ctx context.Context, path string) (*Conn, error) {
	if path == "" {
		return nil, fmt.Errorf("sqlite open read-only: empty path")
	}
	sq, err := sql.Open("sqlite", BuildReadOnlyDSN(path))
	if err != nil {
		return nil, fmt.Errorf("sqlite open read-only %s: %w", path, err)
	}
	sq.SetMaxOpenConns(1)
	sq.SetMaxIdleConns(1)

	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if err := sq.PingContext(pingCtx); err != nil {
		_ = sq.Close()
		return nil, fmt.Errorf("sqlite open read-only %s: %w", path, err)
	}
	return &Conn{sq: sq, colsCache: make(map[string][]db.Column)}, nil
}

// Query runs one statement and returns its result set: the column metadata the
// grid renders from, and at most rowCap rows. Cells are raw driver bytes and
// SQL NULL is a nil cell, exactly as Page returns them.
func (c *Conn) Query(ctx context.Context, stmt string, rowCap int) ([]db.Column, [][][]byte, error) {
	if c == nil || c.sq == nil {
		return nil, nil, fmt.Errorf("query: connection closed")
	}
	if rowCap <= 0 {
		rowCap = 1
	}
	rows, err := c.sq.QueryContext(ctx, stmt)
	if err != nil {
		return nil, nil, fmt.Errorf("query: %w", err)
	}
	defer rows.Close()

	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, nil, fmt.Errorf("query: column types: %w", err)
	}
	cols := make([]db.Column, len(types))
	for i, t := range types {
		dbType := t.DatabaseTypeName()
		if dbType == "" {
			// SQLite reports the declared affinity rather than the storage
			// class; an unnamed type renders as text either way.
			dbType = "TEXT"
		}
		nullable, _ := t.Nullable()
		cols[i] = db.Column{Name: t.Name(), DBType: dbType, Nullable: nullable}
	}

	out := make([][][]byte, 0, 64)
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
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
	return cols, out, nil
}

func (c *Conn) ExecSQL(ctx context.Context, stmt string) (int64, error) {
	if c == nil || c.sq == nil {
		return 0, fmt.Errorf("exec: connection closed")
	}
	result, err := c.sq.ExecContext(ctx, stmt)
	if err != nil {
		return 0, fmt.Errorf("exec: %w", err)
	}
	return result.RowsAffected()
}

// normalizeRow converts scanned driver values into cell bytes: nil stays nil
// (SQL NULL), []byte passes through, anything else is rendered through fmt so
// a surprising affinity cannot panic the grid.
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
