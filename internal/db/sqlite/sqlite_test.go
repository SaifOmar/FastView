package sqlite

import (
	"context"
	"database/sql"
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
			name: "plain relative path",
			path: "data/test.db",
			want: "file://data/test.db?_pragma=query_only%281%29&mode=ro",
		},
		{
			name: "spaces escaped in path",
			path: "/home/u/My Database/db.sqlite",
			want: "file:///home/u/My%20Database/db.sqlite?_pragma=query_only%281%29&mode=ro",
		},
		{
			name: "query metacharacters escaped",
			path: "/tmp/weird&name=x?.db",
			// '&' is legal unescaped in a URL path; the driver splits the
			// DSN on '?' before reading params.
			want: "file:///tmp/weird&name=x%3F.db?_pragma=query_only%281%29&mode=ro",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildDSN(tt.path)
			if got != tt.want {
				t.Fatalf("BuildDSN(%q) = %q, want %q", tt.path, got, tt.want)
			}
			if !strings.Contains(got, "_pragma=query_only") && !strings.Contains(got, "_pragma=query_only%281%29") {
				t.Fatalf("DSN %q missing query_only pragma", got)
			}
		})
	}
}

func TestOpenEmptyPath(t *testing.T) {
	if _, err := Open(context.Background(), ""); err == nil {
		t.Fatal("Open with empty path should fail")
	}
}

// Integration behavior below requires the driver (added via go.mod by A).

func TestOpenMissingFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "nope.db")
	c, err := Open(context.Background(), p)
	if err == nil {
		_ = c.Close()
		t.Fatal("open of missing file should fail under mode=ro")
	}
}

func TestReadOnlyEnforced(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "data.db")
	// Seed a valid database through a read-write handle first; mode=ro
	// refuses zero-byte files outright.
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

	c, err := Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open ro: %v", err)
	}
	defer c.Close()
	var one int
	err = c.sq.QueryRow("SELECT 1").Scan(&one)
	if err != nil || one != 1 {
		t.Fatalf("read query on read-only conn: %v", err)
	}
	if _, err := c.sq.Exec(`INSERT INTO t VALUES (1)`); err == nil {
		t.Fatal("write on read-only conn must fail")
	}
}
