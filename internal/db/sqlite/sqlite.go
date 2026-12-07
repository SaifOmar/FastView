// Package sqlite implements the frozen db.Conn contract for SQLite
// using modernc.org/sqlite (pure Go, no cgo — see plans.md D4).
package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"fastview/internal/db"
)

// pingTimeout bounds how long Open waits for the database to respond.
const pingTimeout = 3 * time.Second

// Conn is a SQLite connection, writable as of 2026-09-28 (plans.md D5 was
// amended; see the changelog). It is safe for one logical reader; access is
// serialized internally because modernc.org/sqlite is happiest with a single
// connection per handle (plans §3.4).
type Conn struct {
	sq *sql.DB
	// wmu serializes writes against page reads on this handle. The pool is
	// capped at one connection (see Open), so this cannot prevent a
	// driver-level collision; what it fixes is ordering, keeping a write from
	// landing between a page read's BEGIN and its COMMIT.
	wmu sync.Mutex

	colsMu    sync.Mutex
	colsCache map[string][]db.Column // per-table column cache for page validation
}

// Open opens path read-write and pings it under a timeout derived from ctx.
// The file must already exist: the DSN pins mode=rw, which unlike the driver's
// default refuses to create a database for a mistyped path.
func Open(ctx context.Context, path string) (*Conn, error) {
	if path == "" {
		return nil, fmt.Errorf("sqlite open: empty path")
	}
	sq, err := sql.Open("sqlite", BuildDSN(path))
	if err != nil {
		return nil, fmt.Errorf("sqlite open %s: %w", path, err)
	}
	// One underlying connection keeps all reads serialized on one handle, and
	// gives writes the same serialization for free at the driver level.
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

// BusyTimeout is how long a write waits for a lock held by another process
// before failing. A read-write handle can now collide with any other process on
// the file, and SQLITE_BUSY is immediate by default — without this, saving a
// cell while a backup tool held the database would fail on the keystroke.
const BusyTimeout = 5 * time.Second

// BuildDSN renders the read-write DSN with a URL-escaped path.
//
// Three deliberate parameters:
//   - mode=rw, not the driver default. The driver opens READWRITE|CREATE
//     (conn.go), so a bare path would silently create an empty database when the
//     user mistypes one. mode=rw keeps the file-must-exist behaviour that
//     mode=ro gave us for free.
//   - No _pragma=query_only(1). Both read-only layers are gone as of
//     2026-09-28; that pragma is honoured by the driver and would have
//     rejected every write.
//   - _busy_timeout, for the lock contention above. The driver reads
//     _busy_timeout (or _timeout).
func BuildDSN(path string) string {
	q := url.Values{}
	q.Set("mode", "rw")
	q.Set("_busy_timeout", "5000")
	return fileURI(path, q)
}

// fileURI renders a database path as a file: URI.
//
// The path is made absolute first. A relative one produces
// "file:testdata/chinook.db", where the driver reads "testdata" as the URI
// authority and fails with "invalid uri authority" — so `fastview
// testdata/chinook.db`, or any relative path typed into the connect box, never
// opened a database at all. Absolutising here also pins the path at the moment
// the URI is built, which is what the caller meant.
func isWindowsDrivePath(path string) bool {
	return len(path) >= 2 && path[1] == ':' && ((path[0] >= 'A' && path[0] <= 'Z') || (path[0] >= 'a' && path[0] <= 'z'))
}

func fileURI(path string, query url.Values) string {
	if !isWindowsDrivePath(path) && !strings.HasPrefix(path, `\\`) {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
	}
	path = strings.ReplaceAll(path, `\`, "/")
	u := url.URL{Scheme: "file", RawQuery: query.Encode()}
	if strings.HasPrefix(path, "//") {
		if host, rest, ok := strings.Cut(strings.TrimPrefix(path, "//"), "/"); ok {
			u.Host = host
			u.Path = "/" + rest
			return u.String()
		}
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	u.Path = path
	return u.String()
}
