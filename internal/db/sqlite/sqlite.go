// Package sqlite implements the frozen db.Conn contract for SQLite
// using modernc.org/sqlite (pure Go, no cgo — see plans.md D4).
package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"fastview/internal/db"
)

// pingTimeout bounds how long Open waits for the database to respond.
const pingTimeout = 3 * time.Second

// Conn is a read-only SQLite connection. It is safe for one logical
// reader; access is serialized internally because modernc.org/sqlite
// is happiest with a single connection per read-only handle (plans §3.4).
type Conn struct {
	sq *sql.DB

	colsMu    sync.Mutex
	colsCache map[string][]db.Column // per-table column cache for page validation
}

// Open opens path strictly read-only (DSN per D5:
// mode=ro plus query_only(1)) and pings it under a timeout derived
// from ctx. The file must already exist; mode=ro refuses to create.
func Open(ctx context.Context, path string) (*Conn, error) {
	if path == "" {
		return nil, fmt.Errorf("sqlite open: empty path")
	}
	sq, err := sql.Open("sqlite", BuildDSN(path))
	if err != nil {
		return nil, fmt.Errorf("sqlite open %s: %w", path, err)
	}
	// One underlying connection keeps all reads serialized on one handle.
	sq.SetMaxOpenConns(1)
	sq.SetMaxIdleConns(1)

	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if err := sq.PingContext(pingCtx); err != nil {
		_ = sq.Close()
		return nil, fmt.Errorf("sqlite open %s: %w", path, err)
	}
	return &Conn{sq: sq, colsCache: make(map[string][]db.Column)}, nil
}

var _ db.Conn = (*Conn)(nil)

// Close releases the underlying handle.
func (c *Conn) Close() error {
	if c == nil || c.sq == nil {
		return nil
	}
	err := c.sq.Close()
	c.sq = nil
	return err
}

// BuildDSN renders the read-only DSN with a URL-escaped path (D5).
// Exported so tests and tooling can assert exact DSN shape.
func BuildDSN(path string) string {
	u := url.URL{Scheme: "file", Path: path}
	q := url.Values{}
	q.Set("mode", "ro")
	q.Set("_pragma", "query_only(1)")
	u.RawQuery = q.Encode()
	return u.String()
}
