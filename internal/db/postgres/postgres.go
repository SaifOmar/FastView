// Package postgres implements the frozen db.Conn contract for Postgres
// using pgx/v5's native API (no database/sql layer, per plans §1).
package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// MaxPoolConns keeps one viewer process from monopolizing server
// connections (plans P1-B6).
const MaxPoolConns = 4

// DefaultConnectTimeout bounds pool creation when ctx has no deadline.
const DefaultConnectTimeout = 5 * time.Second

var sslModes = map[string]bool{
	"disable": true, "allow": true, "prefer": true,
	"require": true, "verify-ca": true, "verify-full": true,
}

// Options describes a connect-screen request. Zero value is usable:
// SSLMode "" means "prefer", ConnectTimeout 0 means DefaultConnectTimeout.
type Options struct {
	Host           string
	Port           int
	Database       string
	User           string
	Password       string
	SSLMode        string
	ConnectTimeout time.Duration
}

// Conn is a pooled read-oriented Postgres connection. pgxpool is safe
// for concurrent use; the single-logical-reader rule (plans §3.4) needs
// no extra serialization.
type Conn struct {
	pool *pgxpool.Pool

	colsMu      sync.Mutex
	schemaCache map[string]schemaEntry // per-table columns + PK for page planning
}

// Open builds the connstring from opts and connects under a timeout
// derived from ctx. On failure the partially-built pool is released.
func Open(ctx context.Context, opts Options) (*Conn, error) {
	if strings.TrimSpace(opts.Host) == "" || strings.TrimSpace(opts.Database) == "" {
		return nil, fmt.Errorf("postgres open: host and database are required")
	}
	if err := validateSSLMode(opts.SSLMode); err != nil {
		return nil, err
	}

	cfg, err := pgxpool.ParseConfig(BuildConnString(opts))
	if err != nil {
		return nil, fmt.Errorf("postgres open: parse config: %w", err)
	}
	cfg.MaxConns = MaxPoolConns
	cfg.MinConns = 0 // stay idle-friendly; pages are bursty

	timeout := opts.ConnectTimeout
	if timeout <= 0 {
		timeout = DefaultConnectTimeout
	}
	dialCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(dialCtx, cfg)
	if err != nil {
		return nil, fmt.Errorf("postgres open %s:%d/%s: %w",
			opts.Host, portOr(opts.Port), opts.Database, err)
	}
	if err := pool.Ping(dialCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres ping %s:%d/%s: %w",
			opts.Host, portOr(opts.Port), opts.Database, err)
	}
	return &Conn{pool: pool, schemaCache: make(map[string]schemaEntry)}, nil
}

// Close releases all pooled connections; in-flight queries are canceled
// by the driver when their context ends or the pool closes.
func (c *Conn) Close() error {
	if c == nil || c.pool == nil {
		return nil
	}
	c.pool.Close()
	c.pool = nil
	return nil
}

// Ping verifies connectivity with a bounded wait.
func (c *Conn) Ping(ctx context.Context) error {
	if c == nil || c.pool == nil {
		return errors.New("postgres ping: connection closed")
	}
	pingCtx, cancel := context.WithTimeout(ctx, DefaultConnectTimeout)
	defer cancel()
	return c.pool.Ping(pingCtx)
}

func portOr(p int) int {
	if p == 0 {
		return 5432
	}
	return p
}

func validateSSLMode(mode string) error {
	if mode == "" {
		return nil
	}
	if !sslModes[strings.ToLower(mode)] {
		return fmt.Errorf("postgres: invalid sslmode %q (want disable|allow|prefer|require|verify-ca|verify-full)", mode)
	}
	return nil
}

// BuildConnString renders libpq keyword/value form. Values are
// single-quoted with backslash escaping so passwords containing spaces
// or quotes survive round-trip. Exported for tests and the connect
// screen's "Test" preview.
func BuildConnString(o Options) string {
	var b strings.Builder
	writeKV := func(k, v string) {
		if v == "" {
			return
		}
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(quoteLibpqValue(v))
		b.WriteByte(' ')
	}
	writeKV("host", o.Host)
	if o.Port != 0 {
		writeKV("port", strconv.Itoa(o.Port))
	}
	writeKV("dbname", o.Database)
	writeKV("user", o.User)
	writeKV("password", o.Password)
	mode := o.SSLMode
	if mode == "" {
		mode = "prefer"
	}
	writeKV("sslmode", mode)
	s := b.String()
	return strings.TrimSuffix(s, " ")
}

func quoteLibpqValue(v string) string {
	if !strings.ContainsAny(v, " '\\") {
		return v
	}
	return `'` + strings.ReplaceAll(strings.ReplaceAll(v, `\`, `\\`), `'`, `\'`) + `'`
}
