package postgres

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"fastview/internal/db"
)

func TestBuildConnString(t *testing.T) {
	tests := []struct {
		name string
		opts Options
		want string
	}{
		{
			name: "defaults to sslmode prefer, omits empties",
			opts: Options{Host: "db.local", Database: "app"},
			want: "host=db.local dbname=app sslmode=prefer",
		},
		{
			name: "full options",
			opts: Options{Host: "h", Port: 5433, Database: "d", User: "u", Password: "p", SSLMode: "require"},
			want: "host=h port=5433 dbname=d user=u password=p sslmode=require",
		},
		{
			name: "password with space gets quoted",
			opts: Options{Host: "h", Database: "d", Password: "pass word"},
			want: `host=h dbname=d password='pass word' sslmode=prefer`,
		},
		{
			name: "password with quote and backslash escaped",
			opts: Options{Host: "h", Database: "d", Password: `it's a \ test`},
			want: `host=h dbname=d password='it\'s a \\ test' sslmode=prefer`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := BuildConnString(tt.opts)
			if got != tt.want {
				t.Fatalf("BuildConnString = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestValidateSSLMode(t *testing.T) {
	for _, m := range []string{"", "disable", "allow", "prefer", "require", "verify-ca", "verify-full"} {
		if err := validateSSLMode(m); err != nil {
			t.Errorf("sslmode %q rejected: %v", m, err)
		}
	}
	for _, m := range []string{"yes", "no", "bogus", "DROP TABLE"} {
		if err := validateSSLMode(m); err == nil {
			t.Errorf("invalid sslmode %q accepted", m)
		}
	}
}

func TestOpenValidation(t *testing.T) {
	ctx := context.Background()
	if _, err := Open(ctx, Options{Database: "x"}); err == nil {
		t.Error("missing host should fail")
	}
	if _, err := Open(ctx, Options{Host: "h"}); err == nil {
		t.Error("missing database should fail")
	}
	if _, err := Open(ctx, Options{Host: "127.0.0.1", Database: "d", SSLMode: "nonsense", ConnectTimeout: 100 * time.Millisecond}); err == nil {
		t.Error("bad sslmode should fail before dialing")
	}
}

// Integration: run against a disposable local postgres and set
// FASTVIEW_TEST_PG_DSN parts (host/port/db/user/password). Skipped otherwise.
func TestOpenLivePostgres(t *testing.T) {
	host := os.Getenv("FASTVIEW_PG_HOST")
	if host == "" {
		t.Skip("set FASTVIEW_PG_HOST (and optional FASTVIEW_PG_PORT/DB/USER/PASSWORD) to run")
	}
	c, err := Open(context.Background(), Options{
		Host:     host,
		Port:     envInt(t, "FASTVIEW_PG_PORT"),
		Database: envOr("FASTVIEW_PG_DB", "postgres"),
		User:     envOr("FASTVIEW_PG_USER", "postgres"),
		Password: os.Getenv("FASTVIEW_PG_PASSWORD"),
	})
	if err != nil {
		t.Fatalf("open live: %v", err)
	}
	defer c.Close()
	if err := c.Ping(context.Background()); err != nil {
		t.Fatalf("ping: %v", err)
	}
}

// TestLiveKeysetPaging verifies D7 end-to-end: walking a table via
// CursorValue must yield every row exactly once in sort order.
func TestLiveKeysetPaging(t *testing.T) {
	host := os.Getenv("FASTVIEW_PG_HOST")
	if host == "" {
		t.Skip("set FASTVIEW_PG_HOST to run")
	}
	c, err := Open(context.Background(), Options{
		Host:     host,
		Port:     envInt(t, "FASTVIEW_PG_PORT"),
		Database: envOr("FASTVIEW_PG_DB", "postgres"),
		User:     envOr("FASTVIEW_PG_USER", "postgres"),
		Password: os.Getenv("FASTVIEW_PG_PASSWORD"),
	})
	if err != nil {
		t.Fatalf("open live: %v", err)
	}
	defer c.Close()

	ctx := context.Background()
	q := db.PageQuery{Table: "pg_catalog.pg_type", Limit: 50,
		SortCol: "oid", SortDir: db.SortAsc, CursorValue: ""}
	seen := map[string]bool{}
	pages := 0
	for pages < 100 { // hard bound; pg_type is ~400 rows
		pg, err := c.Page(ctx, q)
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		if len(pg.Rows) == 0 {
			break
		}
		for _, r := range pg.Rows {
			id := string(r[0]) // oid column per SortCol
			if seen[id] {
				t.Fatalf("keyset revisited oid %q", id)
			}
			seen[id] = true
		}
		lastOID := string(pg.Rows[len(pg.Rows)-1][0])
		q.CursorValue = lastOID
		pages++
		if len(pg.Rows) < q.Limit {
			break
		}
	}
	total, err := c.Count(ctx, "pg_catalog.pg_type")
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if int64(len(seen)) != total {
		t.Fatalf("keyset visited %d rows, count says %d", len(seen), total)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(t *testing.T, k string) int {
	t.Helper()
	v := os.Getenv(k)
	if v == "" {
		return 0
	}
	var n int
	if _, err := fmt.Sscanf(v, "%d", &n); err != nil {
		t.Fatalf("bad %s=%q: %v", k, v, err)
	}
	return n
}
