// Package workspace saves a connection's tabs (names and SQL) between runs,
// one private JSON file per connection under the XDG state directory.
package workspace

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type Tab struct {
	Name    string `json:"name"`
	SQL     string `json:"sql"`
	Saved   string `json:"saved,omitempty"`   // the saved query this tab is linked to
	Runbook string `json:"runbook,omitempty"` // or the runbook file it edits
	Script  string `json:"script,omitempty"`  // or the script or SQL file it edits
}

type Workspace struct {
	Tabs    []Tab `json:"tabs"`
	Current int   `json:"current"`
}

// Store is one connection's workspace file.
type Store struct {
	path string
}

// DefaultDir is $XDG_STATE_HOME/pgterm/tabs, else ~/.local/state/pgterm/tabs.
func DefaultDir() (string, error) {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "pgterm", "tabs"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home directory: %w", err)
	}
	return filepath.Join(home, ".local", "state", "pgterm", "tabs"), nil
}

// Open names the file for a connection key such as user@host:port/db. The
// key is reduced to safe characters, so it can never leave dir.
func Open(dir, key string) Store {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '@', r == '-', r == '_':
			return r
		default:
			return '_'
		}
	}, key)
	return Store{path: filepath.Join(dir, safe+".json")}
}

func (s Store) Path() string { return s.path }

// Load reads the workspace. A missing file is an empty workspace.
func (s Store) Load() (Workspace, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return Workspace{}, nil
	}
	if err != nil {
		return Workspace{}, fmt.Errorf("read tabs: %w", err)
	}
	var ws Workspace
	if err := json.Unmarshal(data, &ws); err != nil {
		return Workspace{}, fmt.Errorf("tabs file %s is not valid (move it away to start fresh): %w", s.path, err)
	}
	return ws, nil
}

// Save replaces the file atomically: a crash mid-write leaves the old file.
func (s Store) Save(ws Workspace) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("protect %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(ws, "", "  ")
	if err != nil {
		return fmt.Errorf("encode tabs: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".tabs-*")
	if err != nil {
		return fmt.Errorf("save tabs: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after the rename
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("save tabs: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("save tabs: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("save tabs: %w", err)
	}
	return nil
}
