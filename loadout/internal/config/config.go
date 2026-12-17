// Package config loads and saves the loadout config file, which records
// where the managed store lives and which repository it is filled from.
package config

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// DefaultRepo is the source repository used when the config names none.
const DefaultRepo = "johnnymayodev/loadout@main"

// Config is the saved configuration. An empty Store means the default store
// that harness.BuildContext resolves (~/.loadout).
type Config struct {
	Store string `json:"store,omitempty"`
	Repo  string `json:"repo,omitempty"`
	// Copy overrides how a harness receives items, by harness ID: true
	// copies them out of the store, false symlinks them. A harness that is
	// not listed uses its default (see harness.Harness.Copy).
	Copy map[string]bool `json:"copy,omitempty"`
}

// Path returns the config file inside configHome, the resolved
// XDG_CONFIG_HOME (see harness.ConfigHome).
func Path(configHome string) string {
	return filepath.Join(configHome, "loadout", "config.json")
}

// Load reads the config file at path. A missing file yields the defaults.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Config{Repo: DefaultRepo}, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}

	var cfg Config
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	if cfg.Store != "" && !filepath.IsAbs(cfg.Store) {
		return Config{}, fmt.Errorf("config %s: store must be an absolute path: %s", path, cfg.Store)
	}
	if cfg.Repo == "" {
		cfg.Repo = DefaultRepo
	}
	return cfg, nil
}

// Save writes cfg to path through a temporary file and a rename, so a reader
// never sees a partial file.
func Save(path string, cfg Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, append(data, '\n'))
}

// WriteFileAtomic writes data to a temporary file beside path and renames it
// over path, creating missing parent directories.
func WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return fmt.Errorf("create directory for %s: %w", path, err)
	}
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return err
	}
	temp := filepath.Join(dir, "."+filepath.Base(path)+"-"+hex.EncodeToString(suffix[:]))
	if err := os.WriteFile(temp, data, 0o666); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(temp, path); err != nil {
		os.Remove(temp)
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
