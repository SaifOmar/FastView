package ui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestOmarchyThemeParsesDarkAndLightPalettes(t *testing.T) {
	dark := omarchyTheme(parseOmarchyColors("mode = \"dark\"\nbackground = \"#062329\"\nforeground = \"#d1b897\"\naccent = \"#d1b897\"\n"))
	if !dark.Dark || dark.Background != ui.Hex("#062329") || dark.AccentText != ui.Hex("#062329") {
		t.Fatalf("dark theme = %+v", dark)
	}
	light := omarchyTheme(parseOmarchyColors("mode = \"light\"\nbackground = \"#ffffff\"\nforeground = \"#202020\"\naccent = \"#234567\"\nbright_foreground = \"#eeeeee\"\n"))
	if light.Dark || light.Background != ui.Hex("#ffffff") || light.AccentText != ui.Hex("#eeeeee") {
		t.Fatalf("light theme = %+v", light)
	}
}

func TestOmarchyThemeParserStripsCommentsOutsideQuotes(t *testing.T) {
	values := parseOmarchyColors("accent = \"#112233\" # accent\nforeground = \"#aabbcc#\"\ninvalid = not-a-color\n")
	if values["accent"] != "#112233" || values["foreground"] != "#aabbcc#" {
		t.Fatalf("parsed colors = %#v", values)
	}
}

func TestOmarchyThemeFallsBackForMissingPaletteColors(t *testing.T) {
	theme := omarchyTheme(map[string]string{"mode": "dark"})
	if !theme.Dark || theme.Background != ui.Hex("#202124") || theme.Accent != ui.DarkTheme().Accent {
		t.Fatalf("fallback theme = %+v", theme)
	}
	if got := omarchyColor(map[string]string{"background": "bogus"}, "background", ui.Hex("#010203")); got != ui.Hex("#010203") {
		t.Fatalf("invalid color fallback = %+v", got)
	}
}
