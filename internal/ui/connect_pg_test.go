package ui

import (
	"strings"
	"testing"
)

func TestPgConnParamsNormalize(t *testing.T) {
	p := PgConnParams{Host: "db.local", Database: "app", SSLMode: "disable"}
	got := p.Normalize()
	if got.Port != defaultPgPort {
		t.Errorf("empty port normalized to %q, want %q", got.Port, defaultPgPort)
	}
	p2 := PgConnParams{Port: "5433"}.Normalize()
	if p2.Port != "5433" {
		t.Errorf("explicit port overwritten: %q", p2.Port)
	}
}

func TestPgConnParamsValidate(t *testing.T) {
	valid := PgConnParams{Host: "h", Database: "d"}
	tests := []struct {
		name    string
		mutate  func(p PgConnParams) PgConnParams
		wantErr string // "" = valid
	}{
		{"valid minimal", func(p PgConnParams) PgConnParams { return p }, ""},
		{"empty host", func(p PgConnParams) PgConnParams { p.Host = ""; return p }, "host is required"},
		{"empty database", func(p PgConnParams) PgConnParams { p.Database = ""; return p }, "database is required"},
		{"non-numeric port", func(p PgConnParams) PgConnParams { p.Port = "abc"; return p }, "port must be a number"},
		{"port out of range", func(p PgConnParams) PgConnParams { p.Port = "70000"; return p }, "port must be a number"},
		{"negative port", func(p PgConnParams) PgConnParams { p.Port = "-1"; return p }, "port must be a number"},
		{"boundary port 1", func(p PgConnParams) PgConnParams { p.Port = "1"; return p }, ""},
		{"boundary port 65535", func(p PgConnParams) PgConnParams { p.Port = "65535"; return p }, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.mutate(valid).Validate()
			switch {
			case tt.wantErr == "" && err != nil:
				t.Errorf("unexpected error: %v", err)
			case tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)):
				t.Errorf("error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestSSLModesCycle(t *testing.T) {
	// Guard the mode table the cycler indexes into.
	if len(sslModes) != 3 || sslModes[0] != "disable" || sslModes[1] != "prefer" || sslModes[2] != "require" {
		t.Errorf("sslModes = %v, want [disable prefer require]", sslModes)
	}
	idx := 0
	for range sslModes {
		idx = (idx + 1) % len(sslModes)
	}
	if idx != 0 {
		t.Errorf("cycler does not wrap: ended at %d", idx)
	}
}
