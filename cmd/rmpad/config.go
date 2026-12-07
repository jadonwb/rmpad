package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jadonwb/rmpad/internal/protocol"
)

// TabletConfig holds connection and mapping defaults for one reMarkable tablet.
type TabletConfig struct {
	Name        string `json:"name"`
	Mode        string `json:"mode"` // "ssh" or "tcp"
	Host        string `json:"host"`
	TCP         string `json:"tcp"`
	Port        int    `json:"port"`
	Orientation string `json:"orientation"`
	Stretch     *bool  `json:"stretch,omitempty"`
}

func boolPtr(v bool) *bool { return &v }

func (t TabletConfig) stretchEnabled() bool {
	if t.Stretch == nil {
		return true
	}
	return *t.Stretch
}

// Config is stored in ~/.config/rmpad/config.json and shared by both the CLI
// and the desktop GUI.
type Config struct {
	DefaultTablet string         `json:"default_tablet"`
	Tablets       []TabletConfig `json:"tablets"`
}

func configPath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("RMPAD_CONFIG")); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "rmpad", "config.json"), nil
}

func normalizeTablet(t TabletConfig) TabletConfig {
	t.Name = strings.TrimSpace(t.Name)
	t.Mode = strings.ToLower(strings.TrimSpace(t.Mode))
	t.Host = strings.TrimSpace(t.Host)
	t.TCP = strings.TrimSpace(t.TCP)
	t.Orientation = strings.TrimSpace(t.Orientation)
	if t.Mode != "tcp" {
		t.Mode = "ssh"
	}
	if t.Port <= 0 || t.Port > 65535 {
		t.Port = protocol.DefaultPort
	}
	if t.Orientation == "" {
		t.Orientation = "auto"
	}
	if t.Stretch == nil {
		t.Stretch = boolPtr(true)
	}
	if t.Name == "" {
		if t.Mode == "tcp" && t.TCP != "" {
			t.Name = t.TCP
		} else if t.Host != "" {
			t.Name = t.Host
		} else {
			t.Name = "reMarkable"
		}
	}
	return t
}

func loadConfig() (Config, error) {
	path, err := configPath()
	if err != nil {
		return Config{}, err
	}
	return loadConfigFrom(path)
}

func loadConfigFrom(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, nil
		}
		return Config{}, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return Config{}, nil
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", path, err)
	}
	for i := range cfg.Tablets {
		cfg.Tablets[i] = normalizeTablet(cfg.Tablets[i])
	}
	return cfg, nil
}

func saveConfigTo(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	for i := range cfg.Tablets {
		cfg.Tablets[i] = normalizeTablet(cfg.Tablets[i])
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// resolveTablet returns the named tablet from cfg, or the default tablet if
// name is empty. ok is false if no matching tablet is configured.
func (c Config) resolveTablet(name string) (TabletConfig, bool) {
	if len(c.Tablets) == 0 {
		return TabletConfig{}, false
	}
	want := strings.TrimSpace(name)
	if want == "" {
		want = strings.TrimSpace(c.DefaultTablet)
	}
	if want != "" {
		for _, t := range c.Tablets {
			if strings.EqualFold(t.Name, want) {
				return t, true
			}
		}
	}
	if name != "" {
		return TabletConfig{}, false
	}
	return c.Tablets[0], true
}
