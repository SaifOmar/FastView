package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	driver "github.com/go-sql-driver/mysql"

	"fastview/internal/db"
)

type Params struct {
	Host     string
	Port     int
	Database string
	User     string
	Password string
	TLS      string
}
type Conn struct{ sq *sql.DB }

const DefaultConnectTimeout = 5 * time.Second

func BuildDSN(p Params) string {
	cfg := driver.NewConfig()
	cfg.User = p.User
	cfg.Passwd = p.Password
	cfg.Net = "tcp"
	cfg.Addr = fmt.Sprintf("%s:%d", p.Host, portOr(p.Port))
	cfg.DBName = p.Database
	cfg.ParseTime = false
	cfg.AllowNativePasswords = true
	switch strings.ToLower(p.TLS) {
	case "", "preferred":
		cfg.TLSConfig = "preferred"
	case "true":
		cfg.TLSConfig = "true"
	case "skip-verify":
		cfg.TLSConfig = "skip-verify"
	case "false":
		cfg.TLSConfig = "false"
	default:
		cfg.TLSConfig = p.TLS
	}
	return cfg.FormatDSN()
}
func portOr(p int) int {
	if p == 0 {
		return 3306
	}
	return p
}
func Open(ctx context.Context, p Params) (*Conn, error) {
	if strings.TrimSpace(p.Host) == "" || strings.TrimSpace(p.Database) == "" {
		return nil, fmt.Errorf("mysql open: host and database are required")
	}
	dbConn, err := sql.Open("mysql", BuildDSN(p))
	if err != nil {
		return nil, fmt.Errorf("mysql open: %w", err)
	}
	dbConn.SetMaxOpenConns(4)
	dbConn.SetMaxIdleConns(2)
	pingCtx, cancel := context.WithTimeout(ctx, DefaultConnectTimeout)
	defer cancel()
	if err := dbConn.PingContext(pingCtx); err != nil {
		_ = dbConn.Close()
		return nil, fmt.Errorf("mysql ping %s:%d/%s: %w", p.Host, portOr(p.Port), p.Database, err)
	}
	return &Conn{sq: dbConn}, nil
}
func Test(ctx context.Context, p Params) error {
	c, e := Open(ctx, p)
	if e != nil {
		return e
	}
	return c.Close()
}
func (c *Conn) Close() error {
	if c == nil || c.sq == nil {
		return nil
	}
	return c.sq.Close()
}

var _ db.Conn = (*Conn)(nil)
var _ db.Structurer = (*Conn)(nil)
var _ db.Writer = (*Conn)(nil)
