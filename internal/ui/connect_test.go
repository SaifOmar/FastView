package ui

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateSQLitePath(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "chinook.db")
	if err := os.WriteFile(existing, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		path    string
		wantErr bool
	}{
		{"existing file", existing, false},
		{"missing file", filepath.Join(dir, "nope.db"), true},
		{"directory", dir, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateSQLitePath(tt.path)
			if (err != nil) != tt.wantErr {
				t.Errorf("ValidateSQLitePath(%q) err = %v, wantErr %v", tt.path, err, tt.wantErr)
			}
		})
	}
}

func TestApplyValidation(t *testing.T) {
	boom := errors.New("locked database")
	validator := func(p string) error {
		if p == "bad.db" {
			return boom
		}
		return nil
	}
	tests := []struct {
		path string
		want string // "" = no message
	}{
		{"", ""},
		{"good.db", ""},
		{"bad.db", "locked database"},
	}
	for _, tt := range tests {
		if got := applyValidation(validator, tt.path); got != tt.want {
			t.Errorf("applyValidation(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}
