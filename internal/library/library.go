// Package library keeps saved queries: one plain .sql file each, global to
// all connections, in $XDG_CONFIG_HOME/pgterm/queries. A name ending in .sh
// is a bash tab's script, kept as that file beside them. Plain files can be
// read, grepped, edited in any editor and kept in git.
package library

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Library struct {
	dir string
}

// DefaultDir is $XDG_CONFIG_HOME/pgterm/queries, else ~/.config/pgterm/queries.
func DefaultDir() (string, error) {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "pgterm", "queries"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home directory: %w", err)
	}
	return filepath.Join(home, ".config", "pgterm", "queries"), nil
}

func Open(dir string) Library { return Library{dir: dir} }

// Slug turns a query name into its file name (without .sql): lower case,
// letters, digits, dots, dashes and underscores; never a path.
func Slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_':
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.Trim(b.String(), "-.")
}

// path is the file of a saved query (slug.sql) or bash script (slug, which
// ends in .sh).
func (l Library) path(slug string) string {
	if IsBash(slug) {
		return filepath.Join(l.dir, slug)
	}
	return filepath.Join(l.dir, slug+".sql")
}

// IsBash reports a saved name that is a bash script, not a query.
func IsBash(slug string) bool { return strings.HasSuffix(slug, ".sh") }

// File is where a saved query lives, for messages.
func (l Library) File(slug string) string { return l.path(slug) }

func (l Library) Exists(slug string) bool {
	_, err := os.Stat(l.path(slug))
	return err == nil
}

// Load reads a saved query; a missing one is fs.ErrNotExist.
func (l Library) Load(slug string) (string, error) {
	data, err := os.ReadFile(l.path(slug))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// Save writes a query atomically as a private file.
func (l Library) Save(slug, sql string) error {
	if slug == "" || slug != Slug(slug) {
		return errors.New("a saved query needs a name")
	}
	if err := os.MkdirAll(l.dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", l.dir, err)
	}
	tmp, err := os.CreateTemp(l.dir, ".query-*")
	if err != nil {
		return fmt.Errorf("save query: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // no-op after the rename
	if _, err := tmp.WriteString(sql); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("save query: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("save query: %w", err)
	}
	if err := os.Rename(tmp.Name(), l.path(slug)); err != nil {
		return fmt.Errorf("save query: %w", err)
	}
	return nil
}

// Entry is a saved query in the list: its name and when it last changed.
type Entry struct {
	Slug     string
	Modified time.Time
}

// List returns the saved queries, most recently changed first. A library
// that was never written to is empty, not an error.
func (l Library) List() ([]Entry, error) {
	files, err := os.ReadDir(l.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", l.dir, err)
	}
	var out []Entry
	for _, f := range files {
		slug, ok := strings.CutSuffix(f.Name(), ".sql")
		if !ok && IsBash(f.Name()) {
			slug, ok = f.Name(), true
		}
		if !ok || f.IsDir() || strings.HasPrefix(f.Name(), ".") {
			continue
		}
		info, err := f.Info()
		if err != nil {
			continue // removed meanwhile
		}
		out = append(out, Entry{Slug: slug, Modified: info.ModTime()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Modified.After(out[j].Modified) })
	return out, nil
}

// Delete removes a saved query.
func (l Library) Delete(slug string) error {
	if slug == "" || slug != Slug(slug) {
		return errors.New("no such saved query")
	}
	if err := os.Remove(l.path(slug)); err != nil {
		return fmt.Errorf("delete query: %w", err)
	}
	return nil
}
