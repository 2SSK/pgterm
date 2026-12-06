// Package history records every statement run, one file per connection in
// $XDG_STATE_HOME/pgterm/history/<connection>.jsonl: one JSON object per
// line, appended as each run ends, so a crash loses at most that line.
//
// Retention is a count: the newest Size entries are kept. Rotation happens
// at start-up: once the file holds a fifth more than Size, it is rewritten
// atomically with the newest Size. Results are never stored.
package history

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultSize is how many entries a connection keeps.
const DefaultSize = 10000

// Entry is one run.
type Entry struct {
	Time     time.Time `json:"time"`
	Database string    `json:"db"`
	SQL      string    `json:"sql"`
	Millis   int64     `json:"ms"`
	Rows     int       `json:"rows,omitempty"` // for a result with columns
	More     bool      `json:"more,omitempty"` // the row limit cut it: Rows is a minimum
	Tag      string    `json:"tag,omitempty"`  // otherwise, e.g. "UPDATE 3"
	Error    string    `json:"error,omitempty"`
}

// Store is one connection's history. Size 0 turns it off.
type Store struct {
	path string
	size int
}

// DefaultDir is $XDG_STATE_HOME/pgterm/history, else
// ~/.local/state/pgterm/history.
func DefaultDir() (string, error) {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "pgterm", "history"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home directory: %w", err)
	}
	return filepath.Join(home, ".local", "state", "pgterm", "history"), nil
}

// Open names the store for a connection; key is sanitised into a file name.
func Open(dir, key string, size int) Store {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '@', r == '-', r == '_':
			return r
		default:
			return '_'
		}
	}, key)
	return Store{path: filepath.Join(dir, safe+".jsonl"), size: size}
}

func (s Store) Path() string { return s.path }

// Append adds one entry at the end of the file.
func (s Store) Append(e Entry) error {
	if s.size <= 0 {
		return nil
	}
	line, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	f, err := os.OpenFile(s.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	_, werr := f.Write(append(line, '\n')) // one write, so lines never interleave
	return errors.Join(werr, f.Close())
}

// Load returns the entries newest first. A run of the same statement on the
// same database shows once, as its latest run. Unreadable lines are
// skipped: a torn last line must not hide the rest.
func (s Store) Load() ([]Entry, error) {
	entries, err := s.read()
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(entries))
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if n := len(out); n > 0 && out[n-1].SQL == e.SQL && out[n-1].Database == e.Database {
			continue // an older repeat of the entry just kept
		}
		out = append(out, e)
	}
	if len(out) > s.size {
		out = out[:s.size]
	}
	return out, nil
}

// Compact rewrites the file with the newest Size entries once it holds a
// fifth more, so the file stays bounded without a rewrite on every run.
func (s Store) Compact() error {
	if s.size <= 0 {
		return nil
	}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	lines := bytes.SplitAfter(bytes.TrimRight(data, "\n"), []byte("\n"))
	if len(lines) <= s.size+s.size/5 {
		return nil
	}
	keep := bytes.Join(lines[len(lines)-s.size:], nil)
	if !bytes.HasSuffix(keep, []byte("\n")) {
		keep = append(keep, '\n')
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".history-*")
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after the rename
	if _, err := tmp.Write(keep); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("history: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("history: %w", err)
	}
	return nil
}

func (s Store) read() ([]Entry, error) {
	f, err := os.Open(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("history: %w", err)
	}
	defer func() { _ = f.Close() }()
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024) // a long statement is one long line
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.SQL != "" {
			out = append(out, e)
		}
	}
	if err := sc.Err(); err != nil {
		return out, fmt.Errorf("history: %w", err)
	}
	return out, nil
}
