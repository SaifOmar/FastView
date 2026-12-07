package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadConfigDefaultsToOmarchyWhenPaletteExists(t *testing.T) {
	state := t.TempDir()
	config := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", config)
	path := filepath.Join(state, "omarchy", "current", "theme", "colors.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("mode = \"dark\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadConfig().Theme; got != "omarchy" {
		t.Fatalf("default theme = %q, want omarchy", got)
	}
	fastviewConfig := filepath.Join(config, "fastview")
	if err := os.MkdirAll(fastviewConfig, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fastviewConfig, "config.json"), []byte(`{"theme":"light"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadConfig().Theme; got != "light" {
		t.Fatalf("saved theme = %q, want light", got)
	}
}

func TestOmarchyThemePathFallsBackToConfigHome(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", config)
	path := filepath.Join(config, "omarchy", "current", "theme", "colors.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("mode = \"light\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := OmarchyThemePath(); got != path {
		t.Fatalf("theme path = %q, want %q", got, path)
	}
}
