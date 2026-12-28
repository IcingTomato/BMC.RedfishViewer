package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const (
	AuthAuto    = "auto"
	AuthSession = "session"
	AuthBasic   = "basic"
)

// ConnectionSettings holds BMC connection preferences. Password is never persisted to disk.
type ConnectionSettings struct {
	Scheme         string  `json:"Scheme"`
	Port           int     `json:"Port"`
	TimeoutSeconds float64 `json:"TimeoutSeconds"`
	Retries        int     `json:"Retries"`
	Workers        int     `json:"Workers"`
	Insecure       bool    `json:"Insecure"`
	UseProxy       bool    `json:"UseProxy"`
	CAFilePath     string  `json:"CaFilePath,omitempty"`
	UserName       string  `json:"UserName"`
	AuthMode       string  `json:"AuthMode"`
	Password       string  `json:"-"`
}

// Default returns sensible default connection settings.
func Default() ConnectionSettings {
	return ConnectionSettings{
		Scheme:         "https",
		Port:           443,
		TimeoutSeconds: 15,
		Retries:        2,
		Workers:        6,
		Insecure:       false,
		UseProxy:       false,
		UserName:       "admin",
		AuthMode:       AuthBasic,
	}
}

// Normalize clamps invalid or missing fields to safe defaults.
func (s ConnectionSettings) Normalize() ConnectionSettings {
	if s.Scheme != "http" && s.Scheme != "https" {
		s.Scheme = "https"
	}
	if s.Port < 1 || s.Port > 65535 {
		if s.Scheme == "http" {
			s.Port = 80
		} else {
			s.Port = 443
		}
	}
	if s.TimeoutSeconds <= 0 {
		s.TimeoutSeconds = 15
	}
	if s.Retries < 0 {
		s.Retries = 0
	}
	if s.Retries > 10 {
		s.Retries = 10
	}
	if s.Workers < 1 {
		s.Workers = 6
	}
	if s.Workers > 64 {
		s.Workers = 64
	}
	if s.UserName == "" {
		s.UserName = "admin"
	}
	switch s.AuthMode {
	case AuthAuto, AuthSession, AuthBasic:
	default:
		s.AuthMode = AuthBasic
	}
	return s
}

func settingsPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "BMC.RedfishViewer", "settings.json"), nil
}

func legacySettingsPath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "NVL72.RedfishViewer", "settings.json"), nil
}

// Load reads saved settings from disk, falling back to legacy path or defaults.
func Load() ConnectionSettings {
	s := Default()
	path, err := settingsPath()
	if err != nil {
		return s
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if legacy, lerr := legacySettingsPath(); lerr == nil {
			data, err = os.ReadFile(legacy)
		}
		if err != nil {
			return s
		}
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return Default()
	}
	s.Password = ""
	return s.Normalize()
}

// Save writes connection settings (excluding Password) to disk.
func Save(s ConnectionSettings) error {
	path, err := settingsPath()
	if err != nil {
		return err
	}
	s = s.Normalize()
	s.Password = ""
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
