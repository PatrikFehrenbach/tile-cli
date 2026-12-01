package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// DefaultServer is used until `tile login --server` picks another one.
const DefaultServer = "https://tile.md"

// Config lives in ~/.config/tile/config.json (0600). TILE_SERVER, TILE_TOKEN and TILE_ORG
// override it (useful in CI); TILE_CONFIG points at another file.
type Config struct {
	Server       string `json:"server,omitempty"`
	Token        string `json:"token,omitempty"`
	Organization string `json:"organization,omitempty"`
	Email        string `json:"email,omitempty"`
}

func configPath() string {
	if p := os.Getenv("TILE_CONFIG"); p != "" {
		return expandHome(p)
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "tile", "config.json")
}

func expandHome(p string) string {
	if len(p) > 1 && p[:2] == "~/" {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[2:])
	}
	return p
}

// loadConfig reads the saved file, then applies environment overrides.
func loadConfig() Config {
	var c Config
	if data, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(data, &c)
	}
	return withEnv(c)
}

func savedConfig() Config {
	var c Config
	if data, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(data, &c)
	}
	return c
}

func withEnv(c Config) Config {
	if v := os.Getenv("TILE_SERVER"); v != "" {
		c.Server = v
	}
	if v := os.Getenv("TILE_TOKEN"); v != "" {
		c.Token = v
	}
	if v := os.Getenv("TILE_ORG"); v != "" {
		c.Organization = v
	}
	if c.Server == "" {
		c.Server = DefaultServer
	}
	return c
}

// saveConfig writes the file readable only by its owner and returns its path.
func saveConfig(c Config) (string, error) {
	file := configPath()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return "", err
	}
	_ = os.Chmod(filepath.Dir(file), 0o700)
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return "", err
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return file, os.Chmod(file, 0o600)
}
