package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

func OmarchyThemePath() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	for _, dir := range []string{stateDir(), configBaseDir()} {
		if dir == "" {
			continue
		}
		path := filepath.Join(dir, "omarchy", "current", "theme", "colors.toml")
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

func stateDir() string {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "state")
}

func configBaseDir() string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".config")
}

// WindowState is the geometry remembered between launches. X/Y are only
// meaningful once the window has actually been mapped, which is why they are
// filled in from the frontend's first report rather than assumed at startup.
type WindowState struct {
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Placed  bool   `json:"placed"`
	LastDir string `json:"lastExportDir,omitempty"`
}

// Default geometry, matching the spec: 1440x900 on open, never below 1024x640.
const (
	DefaultWidth  = 1440
	DefaultHeight = 900
	MinWidth      = 1024
	MinHeight     = 640
)

// Config is the persisted application state.
type Config struct {
	Window WindowState `json:"window"`
	Theme  string      `json:"theme,omitempty"`
}

// LoadConfig reads the config; a missing file yields defaults, not an error.
func LoadConfig() Config {
	var c Config
	if OmarchyThemePath() != "" {
		c.Theme = "omarchy"
	}
	dir, err := configDir()
	if err != nil {
		return c
	}
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return c
	}
	if err := json.Unmarshal(data, &c); err != nil {
		if OmarchyThemePath() != "" {
			return Config{Theme: "omarchy"}
		}
		return Config{}
	}
	if c.Theme == "" && OmarchyThemePath() != "" {
		c.Theme = "omarchy"
	}
	return c
}

// Store persists settings. It is called on a debounce, so a drag that fires
// hundreds of resize events still writes the file once.
type Store struct {
	mu  sync.Mutex
	cfg Config
}

// NewStore wraps the loaded config for updating.
func NewStore(cfg Config) *Store { return &Store{cfg: cfg} }

// Window returns the stored geometry.
func (s *Store) Window() WindowState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Window
}

func (s *Store) Theme() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Theme
}

func (s *Store) SetTheme(theme string) error {
	s.mu.Lock()
	s.cfg.Theme = theme
	cfg := s.cfg
	s.mu.Unlock()
	return s.write(cfg)
}

// SetLastDir remembers where the last export went, so the next save dialog
// opens there. It touches only that field: window geometry is recorded
// separately and must not be reset by a dialog that has nothing to do with it.
func (s *Store) SetLastDir(dir string) error {
	s.mu.Lock()
	s.cfg.Window.LastDir = dir
	cfg := s.cfg
	s.mu.Unlock()
	return s.write(cfg)
}

// SetWindow records the geometry and writes it out.
func (s *Store) SetWindow(w WindowState) error {
	s.mu.Lock()
	s.cfg.Window = w
	cfg := s.cfg
	s.mu.Unlock()
	return s.write(cfg)
}

// write persists cfg atomically, so a crash cannot leave a half-written store.
func (s *Store) write(cfg Config) error {
	dir, err := configDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "config.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
