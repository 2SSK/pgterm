// Package config reads ~/.config/pgterm/config.toml: settings and named
// connections in one file, as pgcli does. On first run it writes a template
// with every option at its default and explained, so the file documents
// itself. Reading is strict: an unknown key, a wrong type or a bad value
// stops start-up with the file and the key named.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/2SSK/pgterm/internal/theme"

	"github.com/2SSK/pgterm/templates"
)

type Config struct {
	Main        Main                  `toml:"main"`
	Editor      Editor                `toml:"editor"`
	Colors      map[string]string     `toml:"colors"`
	Connections map[string]Connection `toml:"connections"`
}

type Main struct {
	Theme             string `toml:"theme"`
	ColorsFile        string `toml:"colors_file"` // more [colors], from another program; ~ is the home directory
	NullString        string `toml:"null_string"`
	DefaultConnection string `toml:"default_connection"`
	HistorySize       int    `toml:"history_size"` // entries kept per connection; 0: no history
	RowLimit          int    `toml:"row_limit"`    // rows kept per result; 0: all
}

type Editor struct {
	RelativeNumber bool   `toml:"relative_number"`
	InsertEscape   string `toml:"insert_escape"`
}

// Connection is a named database. The URL never holds a password: it comes
// from PGPASSWORD, ~/.pgpass, the system keyring, or a prompt. SSL options
// are libpq URL parameters (sslmode, sslrootcert, sslcert, sslkey).
type Connection struct {
	URL      string `toml:"url"`
	Group    string `toml:"group"`     // a heading in the connections window
	ReadOnly bool   `toml:"read_only"` // :rw is refused: for production
	SSH      *SSH   `toml:"ssh"`
}

// SSH is a tunnel through a bastion: pgterm connects to Host and reaches the
// database's host and port from there. Authentication is the ssh-agent and
// Key; the host key must be in ~/.ssh/known_hosts.
type SSH struct {
	Host string `toml:"host"`
	Port int    `toml:"port"` // 0 means 22
	User string `toml:"user"`
	Key  string `toml:"key"` // private key file; ~ is the home directory
}

// Default is the configuration with no file.
func Default() Config {
	return Config{Main: Main{Theme: "tokyonight", NullString: "NULL", HistorySize: 10000, RowLimit: 1000}}
}

// DefaultPath is $XDG_CONFIG_HOME/pgterm/config.toml, else
// ~/.config/pgterm/config.toml.
func DefaultPath() (string, error) {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "pgterm", "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home directory: %w", err)
	}
	return filepath.Join(home, ".config", "pgterm", "config.toml"), nil
}

// Load reads the config file. When there is none, it writes the template
// and reports created.
func Load(path string) (cfg Config, created bool, err error) {
	cfg = Default()
	md, err := toml.DecodeFile(path, &cfg)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, true, writeTemplate(path)
	}
	if err != nil {
		var pe toml.ParseError
		if errors.As(err, &pe) {
			return cfg, false, fmt.Errorf("%s: line %d: %s", path, pe.Position.Line, pe.Message)
		}
		return cfg, false, fmt.Errorf("%s: %w", path, err)
	}
	if keys := md.Undecoded(); len(keys) > 0 {
		return cfg, false, fmt.Errorf("%s: unknown key %s", path, keys[0])
	}
	if err := cfg.validate(); err != nil {
		return cfg, false, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, false, nil
}

func (c Config) validate() error {
	if _, err := c.Theme(); err != nil {
		return err
	}
	if c.Main.RowLimit < 0 {
		return fmt.Errorf("[main] row_limit %d: use 0 to load every row", c.Main.RowLimit)
	}
	if c.Main.HistorySize < 0 {
		return fmt.Errorf("[main] history_size %d: use 0 to keep no history", c.Main.HistorySize)
	}
	if c.Main.NullString == "" {
		return errors.New("[main] null_string must not be empty: NULL would look like an empty string")
	}
	if n := len([]rune(c.Editor.InsertEscape)); n != 0 && n != 2 {
		return fmt.Errorf("[editor] insert_escape %q: want two keys, such as \"jk\", or \"\"", c.Editor.InsertEscape)
	}
	for _, name := range sortedKeys(c.Connections) {
		if err := c.Connections[name].validate(); err != nil {
			return fmt.Errorf("connections.%s: %w", name, err)
		}
	}
	if d := c.Main.DefaultConnection; d != "" {
		if _, ok := c.Connections[d]; !ok {
			return fmt.Errorf("[main] default_connection %q: no [connections.%s] table", d, d)
		}
	}
	return nil
}

// Theme is the named theme, then colors_file's [colors] over it (a desktop
// theme renders that file), then config.toml's own [colors] over both. The
// file is read again on every call, so calling Theme again picks up a new
// desktop theme. A colors_file that doesn't exist yet is skipped.
func (c Config) Theme() (theme.Theme, error) {
	th, err := theme.ByName(c.Main.Theme)
	if err != nil {
		return th, fmt.Errorf("[main] %w", err)
	}
	if c.Main.ColorsFile != "" {
		colors, err := readColors(c.Main.ColorsFile)
		if err != nil {
			return th, err
		}
		if err := setColors(&th, colors); err != nil {
			return th, fmt.Errorf("%s: [colors] %w", c.Main.ColorsFile, err)
		}
	}
	if err := setColors(&th, c.Colors); err != nil {
		return th, fmt.Errorf("[colors] %w", err)
	}
	return th, nil
}

func setColors(th *theme.Theme, colors map[string]string) error {
	for _, role := range sortedKeys(colors) {
		if err := th.Set(role, colors[role]); err != nil {
			return err
		}
	}
	return nil
}

// readColors reads the [colors] table of a colors_file; a missing file has none.
func readColors(path string) (map[string]string, error) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("colors_file %s: find home directory: %w", path, err)
		}
		path = filepath.Join(home, rest)
	}
	var file struct {
		Colors map[string]string `toml:"colors"`
	}
	md, err := toml.DecodeFile(path, &file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		var pe toml.ParseError
		if errors.As(err, &pe) {
			return nil, fmt.Errorf("%s: line %d: %s", path, pe.Position.Line, pe.Message)
		}
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if keys := md.Undecoded(); len(keys) > 0 {
		return nil, fmt.Errorf("%s: unknown key %s: a colors_file holds only [colors]", path, keys[0])
	}
	return file.Colors, nil
}

func (c Connection) validate() error {
	if c.URL == "" {
		return errors.New("url is required")
	}
	if hasPassword(c.URL) {
		return errors.New("url holds a password: save it from the connection form (space ee), or use ~/.pgpass or PGPASSWORD, so this file is safe to share")
	}
	if s := c.SSH; s != nil {
		switch {
		case s.Host == "":
			return errors.New("ssh.host is required")
		case s.User == "":
			return errors.New("ssh.user is required")
		case s.Port < 0 || s.Port > 65535:
			return fmt.Errorf("ssh.port %d is not a port", s.Port)
		}
	}
	return nil
}

// hasPassword spots a password in a postgres:// URL or a key=value string.
func hasPassword(dsn string) bool {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			return false
		}
		_, set := u.User.Password()
		return set || u.Query().Has("password")
	}
	for _, field := range strings.Fields(dsn) {
		if strings.HasPrefix(field, "password=") {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func writeTemplate(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, templates.Config, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
