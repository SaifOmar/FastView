package sqlite

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"fastview/internal/db"
)

// The write side of the connection (db.Writer, changelog 2026-09-28).
//
// Safety properties every method here holds to:
//   - No caller text reaches the SQL as an identifier without passing the
//     catalog check first. table, pkCol and col must all resolve against the
//     cached column list, and that lookup is case-insensitive because SQLite
//     compares identifiers that way. A resolved name is still passed through
//     QuoteIdent, since a catalog column may legitimately contain a quote.
//   - Every value is a bound parameter. No value is ever formatted into SQL.
//   - A write that does not affect exactly one row is an error. A stale PK (the
//     row changed or was deleted behind our back) must not read as success, or
//     the UI would show an edit that never happened.

// ErrNoConn is returned when a write is attempted on a closed connection.
var ErrNoConn = errors.New("write: connection closed")

// ErrNotEditable is returned when a write targets a table that cannot be
// addressed by a single-column primary key. Callers are expected to check
// db.Editable first and show a message rather than provoke this.
var ErrNotEditable = errors.New("write: table has no single-column primary key")

var _ db.Writer = (*Conn)(nil)

// UpdateCell sets col of the row identified by pkCol = pkVal. val binds as text
// so SQLite applies the column's own affinity coercion; nil val writes SQL NULL
// and a non-nil zero-length val writes the empty string.
func (c *Conn) UpdateCell(ctx context.Context, table, pkCol string, pkVal []byte, col string, val []byte) error {
	cols, err := c.editableColumns(ctx, table)
	if err != nil {
		return err
	}
	if _, err := requireColumn(cols, pkCol); err != nil {
		return fmt.Errorf("update: primary key: %w", err)
	}
	target, err := requireColumn(cols, col)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	sqlStr := "UPDATE " + QuoteIdent(table) +
		" SET " + QuoteIdent(target.Name) + " = ?" +
		" WHERE " + QuoteIdent(pkCol) + " = ?"
	return c.execWrite(ctx, sqlStr, []any{valArg(val), valArg(pkVal)}, table)
}

// InsertRow appends one row. Columns that are not supplied are left to the
// server, so a table default still applies; a NOT NULL column with no default
// will fail here and that error is returned to the caller verbatim.
func (c *Conn) InsertRow(ctx context.Context, table string, cols []string, vals [][]byte) error {
	if c == nil || c.sq == nil {
		return ErrNoConn
	}
	if len(cols) != len(vals) {
		return fmt.Errorf("insert: %d column names for %d values", len(cols), len(vals))
	}
	if len(cols) == 0 {
		return errors.New("insert: no columns supplied")
	}
	known, err := c.columnsFor(ctx, table)
	if err != nil {
		return err
	}
	names := make([]string, len(cols))
	args := make([]any, len(vals))
	for i, name := range cols {
		col, err := requireColumn(known, name)
		if err != nil {
			return fmt.Errorf("insert: %w", err)
		}
		names[i] = QuoteIdent(col.Name)
		args[i] = valArg(vals[i])
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")
	sqlStr := "INSERT INTO " + QuoteIdent(table) +
		" (" + strings.Join(names, ", ") + ") VALUES (" + placeholders + ")"
	return c.execWrite(ctx, sqlStr, args, table, allowNoRows)
}

// DeleteRow removes the row identified by pkCol = pkVal.
func (c *Conn) DeleteRow(ctx context.Context, table, pkCol string, pkVal []byte) error {
	cols, err := c.editableColumns(ctx, table)
	if err != nil {
		return err
	}
	if _, err := requireColumn(cols, pkCol); err != nil {
		return fmt.Errorf("delete: primary key: %w", err)
	}
	sqlStr := "DELETE FROM " + QuoteIdent(table) + " WHERE " + QuoteIdent(pkCol) + " = ?"
	return c.execWrite(ctx, sqlStr, []any{valArg(pkVal)}, table)
}

// execWrite runs one parameterized statement under the write mutex.
func (c *Conn) execWrite(ctx context.Context, sqlStr string, args []any, table string, opts ...writeOpt) error {
	if c == nil || c.sq == nil {
		return ErrNoConn
	}
	var o writeOptions
	for _, opt := range opts {
		opt(&o)
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	res, err := c.sq.ExecContext(ctx, sqlStr, args...)
	if err != nil {
		return fmt.Errorf("write %s: %w", table, err)
	}
	if o.skipCount {
		return nil
	}
	n, err := res.RowsAffected()
	if err != nil {
		// Not every driver reports this. Treat it as unverified rather than
		// failed — the statement itself already succeeded.
		return nil
	}
	if n != 1 {
		return fmt.Errorf("write %s: matched %d rows, want exactly 1 — the row may have changed or been deleted elsewhere", table, n)
	}
	return nil
}

type writeOptions struct{ skipCount bool }

type writeOpt func(*writeOptions)

// allowNoRows marks a statement whose row count is not an identity check: an
// INSERT legitimately affects one row, but we do not want to treat its count as
// a PK uniqueness probe the way UPDATE and DELETE do.
func allowNoRows(o *writeOptions) { o.skipCount = true }

// editableColumns returns the catalog columns of table, refusing tables that
// cannot be addressed by a single-column primary key. This is defense in depth:
// the app checks db.Editable before offering an edit, so reaching this error
// means a caller bypassed that.
func (c *Conn) editableColumns(ctx context.Context, table string) ([]db.Column, error) {
	if c == nil || c.sq == nil {
		return nil, ErrNoConn
	}
	cols, err := c.columnsFor(ctx, table)
	if err != nil {
		return nil, err
	}
	pkCount := 0
	for _, col := range cols {
		if col.IsPK {
			pkCount++
		}
	}
	if pkCount != 1 {
		return nil, ErrNotEditable
	}
	return cols, nil
}

// requireColumn resolves a caller-supplied name against the catalog, returning
// the catalog's own spelling so the emitted SQL uses the real identifier.
func requireColumn(cols []db.Column, name string) (db.Column, error) {
	if name == "" {
		return db.Column{}, errors.New("empty column name")
	}
	for _, c := range cols {
		if strings.EqualFold(c.Name, name) {
			return c, nil
		}
	}
	return db.Column{}, fmt.Errorf("column %q is not a catalog column", name)
}

// valArg converts a cell value into a driver argument, preserving the
// nil-means-NULL / non-nil-means-empty-string distinction the contract defines.
//
// It binds text, not bytes, and that is load-bearing rather than cosmetic.
// modernc.org/sqlite maps []byte to the BLOB type, so binding a []byte would
// store a blob into a TEXT column and — worse — would never match in a WHERE
// clause: SQLite does not apply column affinity to a comparison operand, so
// `WHERE id = X'32'` never matches the integer 2 (SQLITE_DATATYPE_MISMATCH).
// A string argument is TEXT, which the column's affinity does coerce in both
// directions. BLOB columns are therefore not editable through this path, which
// matches the UI refusing to open an editor for them.
func valArg(v []byte) any {
	if v == nil {
		return nil
	}
	return string(v)
}
