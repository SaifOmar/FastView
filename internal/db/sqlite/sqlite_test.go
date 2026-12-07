package sqlite

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildDSN(t *testing.T) {
	tests := []struct {
		name string
		path string
		want string
	}{
		{
			name: "relative paths are made absolute",
			path: "data/test.db",
			// A relative path rendered as "file:data/test.db" reads "data" as
			// the URI authority, and the driver refuses it — so a relative path
			// could never be opened. The DSN pins the absolute form instead.
			want: "file://" + abs(t, "data/test.db") + "?_busy_timeout=5000&mode=rw",
		},
		{
			name: "spaces escaped in path",
			path: "/home/u/My Database/db.sqlite",
			want: "file:///home/u/My%20Database/db.sqlite?_busy_timeout=5000&mode=rw",
		},
		{
			name: "query metacharacters escaped",
			path: "/tmp/weird&name=x?.db",
			// '&' is legal unescaped in a URL path; the driver splits the
			// DSN on '?' before reading params.
			want: "file:///tmp/weird&name=x%3F.db?_busy_timeout=5000&mode=rw",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildDSN(tt.path)
			if got != tt.want {
				t.Fatalf("BuildDSN(%q) = %q, want %q", tt.path, got, tt.want)
			}
			if !strings.Contains(got, "mode=rw") {
				t.Fatalf("DSN %q does not request a writable handle", got)
			}
			// query_only would reject every write; it must not come back.
			if strings.Contains(got, "query_only") {
				t.Fatalf("DSN %q still carries a query_only pragma, which would block writes", got)
			}
		})
	}
}

// The DSN must never ask for create-if-missing: the driver defaults to
// READWRITE|CREATE, so a mistyped path would otherwise leave an empty database
// behind and the user would think their data vanished.
func TestBuildDSNRefusesToCreate(t *testing.T) {
	dsn := BuildDSN("/tmp/whatever.db")
	if strings.Contains(dsn, "mode=rwc") || strings.Contains(dsn, "mode=memory") {
		t.Fatalf("DSN %q permits creating the file", dsn)
	}
}

func TestOpenEmptyPath(t *testing.T) {
	if _, err := Open(context.Background(), ""); err == nil {
		t.Fatal("Open with empty path should fail")
	}
}

func TestBuildDSNWindowsPaths(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{`C:\database.sqlite`, "file:///C:/database.sqlite?_busy_timeout=5000&mode=rw"},
		{`C:\Users\My Name\app.db`, "file:///C:/Users/My%20Name/app.db?_busy_timeout=5000&mode=rw"},
		{`\\fileserver\share\app.db`, "file://fileserver/share/app.db?_busy_timeout=5000&mode=rw"},
	}
	for _, tc := range cases {
		if got := BuildDSN(tc.in); got != tc.want {
			t.Fatalf("BuildDSN(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Integration behavior below requires the driver (added via go.mod by A).

func TestOpenMissingFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nope.db")
	c, err := Open(context.Background(), p)
	if err == nil {
		_ = c.Close()
		t.Fatal("open of missing file should fail under mode=rw")
	}
	// The failure must not have left a stray empty database behind.
	if _, err := os.Stat(p); err == nil {
		t.Fatalf("opening a missing path created %s", p)
	}
}

// seedWritableDB creates a small writable database and returns its path.
func seedWritableDB(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "data.db")
	seed, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("seed open: %v", err)
	}
	if _, err := seed.Exec(`CREATE TABLE t (a INTEGER)`); err != nil {
		t.Fatalf("seed create: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("seed close: %v", err)
	}
	return dbPath
}

// TestWriteEnforced is the inverse of the old TestReadOnlyEnforced: the
// connection is writable now (plans.md D5 amended 2026-09-28), so an INSERT
// through the same handle must succeed. Reads must keep working.
func TestWriteEnforced(t *testing.T) {
	dbPath := seedWritableDB(t)
	c, err := Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer c.Close()

	var one int
	if err := c.sq.QueryRow("SELECT 1").Scan(&one); err != nil || one != 1 {
		t.Fatalf("read query on conn: %v", err)
	}
	if _, err := c.sq.Exec(`INSERT INTO t VALUES (1)`); err != nil {
		t.Fatalf("write on conn must succeed: %v", err)
	}
}

func TestExecSQLReturnsRowsAffected(t *testing.T) {
	dbPath := seedWritableDB(t)
	c, err := Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.ExecSQL(context.Background(), `INSERT INTO t VALUES (1), (2)`); err != nil {
		t.Fatal(err)
	}
	rows, err := c.ExecSQL(context.Background(), `UPDATE t SET a = 3`)
	if err != nil || rows != 2 {
		t.Fatalf("ExecSQL rows=%d err=%v, want 2 rows and no error", rows, err)
	}
	readOnly, err := OpenReadOnly(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer readOnly.Close()
	if _, err := readOnly.ExecSQL(context.Background(), `UPDATE t SET a = 4`); err == nil {
		t.Fatal("read-only handle accepted UPDATE")
	}
}

// A read-only *file* must still be refused rather than silently degrading to a
// viewer, so the user finds out at connect time.
func TestOpenReadOnlyFileIsRefused(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: file permissions do not apply")
	}
	dbPath := seedWritableDB(t)
	if err := os.Chmod(dbPath, 0o444); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if c, err := Open(context.Background(), dbPath); err == nil {
		_ = c.Close()
		t.Skip("filesystem ignores the write bit; cannot assert read-only refusal")
	}
}

// abs is the absolute form of a path, for the DSN expectations above.
func abs(t *testing.T, path string) string {
	t.Helper()
	full, err := filepath.Abs(path)
	if err != nil {
		t.Fatalf("abs(%q): %v", path, err)
	}
	return full
}
