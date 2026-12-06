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
)

type Config struct {
	Main        Main                  `toml:"main"`
	Editor      Editor                `toml:"editor"`
	Colors      map[string]string     `toml:"colors"`
	Connections map[string]Connection `toml:"connections"`
}

type Main struct {
	Theme             string `toml:"theme"`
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
	th, err := theme.ByName(c.Main.Theme)
	if err != nil {
		return fmt.Errorf("[main] %w", err)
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
	for _, role := range sortedKeys(c.Colors) {
		if err := th.Set(role, c.Colors[role]); err != nil {
			return fmt.Errorf("[colors] %w", err)
		}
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

func (c Connection) validate() error {
	if c.URL == "" {
		return errors.New("url is required")
	}
	if hasPassword(c.URL) {
		return errors.New("url holds a password: save it from the connection form (space c), or use ~/.pgpass or PGPASSWORD, so this file is safe to share")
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
	if err := os.WriteFile(path, []byte(Template), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// Template is the file written on first run: every option at its default,
// commented out.
const Template = `# pgterm configuration.
# Every option is shown with its default. Uncomment a line to change it.
# Saved queries live next to this file in queries/; open tabs are kept in
# $XDG_STATE_HOME/pgterm/tabs.

[main]
# tokyonight, or terminal to use your terminal's own 16 colours.
# theme = "tokyonight"

# How SQL NULL is shown in results. It is drawn dim, so it never looks like
# an empty string.
# null_string = "NULL"

# The connection to open when pgterm is started without one.
# default_connection = "local"

# Rows loaded per result. The server stops there, so a huge SELECT stays
# quick and small; :all runs the statement again without the limit.
# 0 loads every row.
# row_limit = 1000

# Statements kept in each connection's history (space h), newest first.
# 0 keeps no history.
# history_size = 10000

[editor]
# Line numbers relative to the cursor, as vim's relativenumber.
# relative_number = false

# Two keys typed quickly in insert mode that act as Esc, e.g. "jk".
# insert_escape = ""

[colors]
# Override any colour of the theme by role: "#rrggbb" or an ANSI number.
# Roles: bg fg dim line_nr cursor_line_nr selection border stripe row_band
# status_bg status_fg mode_fg normal insert visual output keyword string
# number comment operator function type variable header read write error
# keyword = "#bb9af7"

# Named connections: start one with "pgterm <name>", or add, edit and
# delete them in pgterm with space c.
# The url holds no password. pgterm uses, in order: PGPASSWORD, ~/.pgpass,
# the one saved in the system keyring from the connection form, then asks.
# SSL options go in the url: sslmode, sslrootcert, sslcert, sslkey.
# An [connections.<name>.ssh] table tunnels through a bastion, using your
# ssh-agent or key; the bastion's host key must be in ~/.ssh/known_hosts.
#
# [connections.local]
# url = "postgres://me@localhost:5432/app"
#
# [connections.prod]
# url = "postgres://app@db.internal:5432/app?sslmode=verify-full"
# group = "production"   # connections are listed under their group
# read_only = true       # :rw and space w are refused for this connection
#
# [connections.prod.ssh]
# host = "bastion.example.com"
# port = 22
# user = "me"
# key = "~/.ssh/id_ed25519"
`
