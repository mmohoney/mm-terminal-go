package store

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type Settings struct {
	Theme   string            `json:"theme"`
	Editor  string            `json:"editor"`
	SideMax int               `json:"side_max"`
	Last    map[string]string `json:"last"`
	Typing  bool              `json:"typing"`
}

func DefaultSettings() Settings { return Settings{Theme: "dark", SideMax: 30, Typing: true} }

func settingsPath() string { return filepath.Join(dir(), "settings.json") }

func LoadSettings() Settings {
	s := DefaultSettings()
	if b, err := os.ReadFile(settingsPath()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	if s.SideMax < 14 {
		s.SideMax = 30
	}
	return s
}

func SaveSettings(s Settings) error {
	if err := os.MkdirAll(dir(), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(settingsPath(), b, 0o600)
}
