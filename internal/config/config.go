// Package config resolves runtime settings and the data directory layout.
package config

import (
	"os"
	"path/filepath"
	"runtime"
)

// Version is set at build time via -ldflags "-X github.com/hostdeck/hostdeck/internal/config.Version=...".
var Version = "0.1.0-dev"

type Config struct {
	Addr    string
	DataDir string
	Dev     bool
}

// DefaultDataDir returns ./data in dev mode, otherwise the OS-wide location.
func DefaultDataDir(dev bool) string {
	if dev {
		return "data"
	}
	if runtime.GOOS == "windows" {
		base := os.Getenv("ProgramData")
		if base == "" {
			base = `C:\ProgramData`
		}
		return filepath.Join(base, "HostDeck")
	}
	return "/var/lib/hostdeck"
}

// Paths derived from the data dir.
func (c Config) DBPath() string     { return filepath.Join(c.DataDir, "hostdeck.db") }
func (c Config) SecretPath() string { return filepath.Join(c.DataDir, "secret.key") }
func (c Config) ServersDir() string { return filepath.Join(c.DataDir, "servers") }
func (c Config) CacheDir() string   { return filepath.Join(c.DataDir, "cache") }
func (c Config) LogsDir() string    { return filepath.Join(c.DataDir, "logs") }
func (c Config) BackupsDir() string { return filepath.Join(c.DataDir, "backups") }

// BlueprintsDir holds user blueprints (*.yaml) loaded next to the built-in ones.
func (c Config) BlueprintsDir() string { return filepath.Join(c.DataDir, "blueprints") }

// EnsureDirs creates the data dir layout.
func (c Config) EnsureDirs() error {
	for _, d := range []string{c.DataDir, c.ServersDir(), c.CacheDir(), c.LogsDir(), c.BackupsDir(), c.BlueprintsDir()} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return err
		}
	}
	return nil
}
