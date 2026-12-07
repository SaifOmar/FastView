package ui

import (
	"bufio"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"fastview/internal/core"
)

func parseOmarchyColors(data string) map[string]string {
	values := make(map[string]string)
	scanner := bufio.NewScanner(strings.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(stripTOMLComment(scanner.Text()))
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if len(value) >= 2 && value[0] == '"' {
			if end := strings.IndexByte(value[1:], '"'); end >= 0 {
				value = value[1 : end+1]
			}
		}
		if key != "" && value != "" {
			values[key] = value
		}
	}
	return values
}

func stripTOMLComment(line string) string {
	quoted, escaped := false, false
	for i, r := range line {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' && quoted {
			escaped = true
			continue
		}
		if r == '"' {
			quoted = !quoted
		}
		if r == '#' && !quoted {
			return line[:i]
		}
	}
	return line
}

func omarchyTheme(values map[string]string) ui.Theme {
	background := omarchyColor(values, "background", ui.Hex("#202124"))
	mode := strings.ToLower(strings.TrimSpace(values["mode"]))
	dark := mode == "dark"
	if mode != "dark" && mode != "light" {
		dark = colorLuminance(background) <= 0.5
	}
	base := ui.LightTheme()
	if dark {
		base = ui.DarkTheme()
	}
	theme := *base
	theme.Dark = dark
	theme.Background = background
	theme.Surface = omarchyColor(values, "dark_background", background.Mix(omarchyColor(values, "foreground", ui.Hex("#ffffff")), 0.06))
	theme.SurfaceHover = omarchyColor(values, "lighter_background", theme.Surface)
	theme.SurfacePressed = omarchyColor(values, "selection_background", theme.SurfaceHover)
	theme.Text = omarchyColor(values, "foreground", theme.Text)
	muted := omarchyColor(values, "muted", theme.Text.Mix(background, 0.55))
	theme.Border = muted
	theme.TextMuted = omarchyColor(values, "dark_foreground", muted)
	theme.Accent = omarchyColor(values, "accent", theme.Accent)
	theme.AccentHover = theme.Accent.Mix(ui.Hex("#ffffff"), 0.12)
	theme.AccentPressed = theme.Accent.Mix(ui.Hex("#000000"), 0.12)
	theme.AccentText = omarchyColor(values, "bright_foreground", ui.Hex("#ffffff"))
	if colorLuminance(theme.Accent) > 0.5 {
		theme.AccentText = background
	}
	theme.Selection = theme.SurfacePressed
	theme.Focus = theme.Accent
	theme.Danger = omarchyColor(values, "red", theme.Danger)
	theme.Warning = omarchyColor(values, "yellow", theme.Warning)
	theme.Success = omarchyColor(values, "green", theme.Success)
	return theme
}

func omarchyColor(values map[string]string, key string, fallback ui.Color) ui.Color {
	value := strings.TrimSpace(values[key])
	if len(value) != 4 && len(value) != 5 && len(value) != 7 && len(value) != 9 {
		return fallback
	}
	if value[0] != '#' {
		return fallback
	}
	if _, err := strconv.ParseUint(value[1:], 16, 32); err != nil {
		return fallback
	}
	return ui.Hex(value)
}

func colorLuminance(color ui.Color) float64 {
	channel := func(value uint8) float64 {
		v := float64(value) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(color.R) + 0.7152*channel(color.G) + 0.0722*channel(color.B)
}

func (u *UI) hasOmarchyTheme() bool {
	u.themeMu.RLock()
	defer u.themeMu.RUnlock()
	return u.omarchyTheme != nil
}

func (u *UI) reloadOmarchyTheme() {
	path := core.OmarchyThemePath()
	var theme *ui.Theme
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			value := omarchyTheme(parseOmarchyColors(string(data)))
			theme = &value
		}
	}
	u.themeMu.Lock()
	u.omarchyTheme = theme
	u.themeMu.Unlock()
}

func (u *UI) watchOmarchyTheme(lastPath string, lastMod time.Time, lastSize int64) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for range ticker.C {
		path, mod, size := themeFileState()
		if path != lastPath || !mod.Equal(lastMod) || size != lastSize {
			lastPath, lastMod, lastSize = path, mod, size
			u.reloadOmarchyTheme()
			u.update()
		}
	}
}

func themeFileState() (string, time.Time, int64) {
	path := core.OmarchyThemePath()
	if path == "" {
		return "", time.Time{}, 0
	}
	info, err := os.Stat(path)
	if err != nil {
		return path, time.Time{}, 0
	}
	return path, info.ModTime(), info.Size()
}
