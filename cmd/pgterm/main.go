// Command pgterm is a vim-native PostgreSQL TUI.
//
//	pgterm [name | url]
//
// name is a [connections.<name>] table in ~/.config/pgterm/config.toml; a
// postgres:// URL or key=value string connects directly. With neither, the
// config's default_connection (or its only connection) is used.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"

	"github.com/2SSK/pgterm/internal/config"
	"github.com/2SSK/pgterm/internal/connect"
	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/history"
	"github.com/2SSK/pgterm/internal/library"
	"github.com/2SSK/pgterm/internal/runbook"
	"github.com/2SSK/pgterm/internal/secret"
	"github.com/2SSK/pgterm/internal/tui"
	"github.com/2SSK/pgterm/internal/workspace"
	"github.com/2SSK/pgterm/templates"
)

// version is set at build time: make build stamps the git tag or commit.
var version = "dev"

const usage = `usage: pgterm [name | url]
       pgterm --default-config | --example-config | --version

  name              a [connections.<name>] table in the config file
  url               postgres://user@host:port/db, or key=value settings
  --default-config  print the config written on first run: every option,
                    at its default, explained
  --example-config  print a filled-in config: SSL, an SSH tunnel, a
                    read-only production connection
  --version         print the version

The config file is %s
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pgterm:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	arg := ""
	switch {
	case len(args) > 1:
		fmt.Fprintf(os.Stderr, usage, path)
		return errors.New("too many arguments")
	case len(args) == 1 && (args[0] == "-h" || args[0] == "--help"):
		fmt.Printf(usage, path)
		return nil
	case len(args) == 1 && (args[0] == "--version" || args[0] == "-v"):
		fmt.Println("pgterm", version)
		return nil
	case len(args) == 1 && args[0] == "--default-config":
		_, err := os.Stdout.Write(templates.Config)
		return err
	case len(args) == 1 && args[0] == "--example-config":
		_, err := os.Stdout.Write(templates.ConfigExample)
		return err
	case len(args) == 1:
		arg = args[0]
	}

	cfg, created, err := config.Load(path)
	if err != nil {
		return err
	}
	if created {
		fmt.Fprintf(os.Stderr, "pgterm: wrote %s; every option is listed there with its default.\n", path)
	}
	target, err := connect.Resolve(cfg, path, arg)
	if err != nil {
		return err
	}
	th, err := cfg.Theme()
	if err != nil {
		return err
	}

	// A password typed now is kept, in memory only, for the session's other
	// connections: \c to another database and the activity window.
	prompt := func(label string) (string, error) {
		p, err := promptPassword(label)
		if err == nil {
			target.Password = p
		}
		return p, err
	}
	conn, err := connect.Open(context.Background(), target, prompt)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	// The process is exiting; a failed close has nothing left to protect.
	defer func() { _ = conn.Close(context.Background()) }()

	key := target.Name
	if key == "" {
		key = conn.Label()
	}
	tabsDir, err := workspace.DefaultDir()
	if err != nil {
		return err
	}
	store := workspace.Open(tabsDir, key)
	ws, err := store.Load()
	if err != nil {
		return err
	}
	queryDir, err := library.DefaultDir()
	if err != nil {
		return err
	}
	histDir, err := history.DefaultDir()
	if err != nil {
		return err
	}
	hist := histories{dir: histDir, size: cfg.Main.HistorySize}
	runbookDir, err := runbook.DefaultDir()
	if err != nil {
		return err
	}
	runbookLogs, err := runbook.LogDir()
	if err != nil {
		return err
	}
	scriptDir, err := scriptsDir()
	if err != nil {
		return err
	}

	sw := connect.NewSwitcher(cfg, path, target)
	opts := tui.Options{
		Label:          label(target, conn),
		Workspace:      ws,
		Store:          store,
		Library:        library.Open(queryDir),
		Theme:          th,
		NullString:     cfg.Main.NullString,
		RelativeNumber: cfg.Editor.RelativeNumber,
		InsertEscape:   cfg.Editor.InsertEscape,
		RowLimit:       cfg.Main.RowLimit,
		Switch:         switcher{sw: sw, tabsDir: tabsDir, hist: hist},
		ConnStore:      connStore{path: path, sw: sw, tabsDir: tabsDir, hist: hist},
		Connections:    connections(cfg),
		ConnectionName: target.Name,
		Runbooks:       runbookDir,
		RunbookLogs:    runbookLogs,
		Scripts:        scriptDir,
	}
	if h, ok := hist.open(key); ok {
		opts.History = h
	}
	p := tea.NewProgram(tui.New(conn, opts))
	// A desktop theme switch sends SIGUSR1 after it rewrites colors_file.
	themeSignals := make(chan os.Signal, 1)
	signal.Notify(themeSignals, syscall.SIGUSR1)
	go followTheme(cfg, themeSignals, p.Send)
	final, err := p.Run()
	signal.Stop(themeSignals)
	close(themeSignals)
	if err != nil {
		return fmt.Errorf("run tui: %w", err)
	}
	// Edits from the last second before quitting have not been saved yet.
	// After a switch the tabs belong to another connection, so the model
	// saves them to its own store.
	if m, ok := final.(tui.Model); ok {
		if err := m.SaveTabs(); err != nil {
			return fmt.Errorf("save tabs: %w", err)
		}
	}
	return nil
}

// followTheme builds the theme again on each signal, colors_file read afresh,
// and sends it to the screen. A file that no longer loads keeps the colours
// on screen. It returns when signals is closed.
func followTheme(cfg config.Config, signals <-chan os.Signal, send func(tea.Msg)) {
	for range signals {
		if th, err := cfg.Theme(); err == nil {
			send(tui.ThemeMsg{Theme: th})
		}
	}
}

func label(t connect.Target, conn *db.DB) string {
	if t.Name == "" {
		return conn.Label()
	}
	return t.Name + " · " + conn.Label()
}

// connections lists config.toml's connections for the window, by name.
func connections(cfg config.Config) []tui.ConnectionInfo {
	out := make([]tui.ConnectionInfo, 0, len(cfg.Connections))
	for name, c := range cfg.Connections {
		info := tui.ConnectionInfo{
			Name: name, URL: c.URL, Group: c.Group, ReadOnly: c.ReadOnly,
			Detail: connect.Describe(c.URL), Default: name == cfg.Main.DefaultConnection,
		}
		if s := c.SSH; s != nil {
			info.SSH = &tui.SSHInfo{Host: s.Host, Port: s.Port, User: s.User, Key: s.Key}
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// switcher adapts connect.Switcher to the TUI: a connection switch also
// brings that connection's saved tabs.
type switcher struct {
	sw      *connect.Switcher
	tabsDir string
	hist    histories
}

// histories opens each connection's history; size 0 keeps none.
type histories struct {
	dir  string
	size int
}

// open returns the connection's history, compacted to its size. A failed
// compaction is not fatal: the file only stays longer.
func (h histories) open(key string) (history.Store, bool) {
	if h.size <= 0 {
		return history.Store{}, false
	}
	s := history.Open(h.dir, key, h.size)
	_ = s.Compact()
	return s, true
}

// path is where a connection's history file lives, whether or not it is on.
func (h histories) path(key string) string { return history.Open(h.dir, key, 1).Path() }

func (s switcher) Database(ctx context.Context, name, password string) (tui.Session, error) {
	conn, t, err := s.sw.Database(ctx, name, password)
	if err != nil {
		return tui.Session{}, asked(err)
	}
	return tui.Session{DB: conn, Name: t.Name, Label: label(t, conn)}, nil
}

// Monitor opens a second session on the current database, for the
// activity window.
func (s switcher) Monitor(ctx context.Context) (tui.Monitor, error) {
	conn, err := s.sw.Monitor(ctx)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

// Shell prepares :sh on the current connection.
func (s switcher) Shell(ctx context.Context, readOnly bool) (tui.Shell, error) {
	sh, err := s.sw.Shell(ctx, readOnly)
	if err != nil {
		return tui.Shell{}, err
	}
	return tui.Shell{Env: sh.Env, Close: sh.Close}, nil
}

func (s switcher) Connection(ctx context.Context, name, password string) (tui.Session, error) {
	conn, t, err := s.sw.Connection(ctx, name, password)
	if err != nil {
		return tui.Session{}, asked(err)
	}
	store := workspace.Open(s.tabsDir, name)
	ws, err := store.Load()
	if err != nil {
		_ = conn.Close(ctx)
		return tui.Session{}, err
	}
	sess := tui.Session{DB: conn, Name: name, Label: label(t, conn), Store: store, Workspace: ws}
	if h, ok := s.hist.open(name); ok {
		sess.History = h
	}
	return sess, nil
}

// promptPassword asks on the terminal, without echo. It refuses when stdin
// is not a terminal, so scripts get the server's error instead of a hang.
func promptPassword(label string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("not a terminal")
	}
	fmt.Fprintf(os.Stderr, "Password for %s: ", label)
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	return string(b), err
}

// asked marks a refused password so the TUI asks for one.
func asked(err error) error {
	if connect.PasswordRejected(err) {
		return fmt.Errorf("%w: %w", tui.ErrPasswordRejected, err)
	}
	return err
}

// connStore edits connections in config.toml for the connections window.
// A renamed connection keeps its saved tabs.
type connStore struct {
	path    string
	sw      *connect.Switcher
	tabsDir string
	hist    histories
}

// Save writes the connection to config.toml, then moves its tabs and saved
// password on a rename and saves a new password. After config.toml is
// written, a failure is reported along with the connections.
func (s connStore) Save(old string, c tui.ConnectionInfo, password *string) ([]tui.ConnectionInfo, error) {
	conn := config.Connection{URL: c.URL, Group: c.Group, ReadOnly: c.ReadOnly}
	if t := c.SSH; t != nil {
		conn.SSH = &config.SSH{Host: t.Host, Port: t.Port, User: t.User, Key: t.Key}
	}
	cfg, err := config.SaveConnection(s.path, old, c.Name, conn)
	if err != nil {
		return nil, err
	}
	s.sw.SetConfig(cfg)
	conns := connections(cfg)
	if old != "" && old != c.Name {
		from, to := workspace.Open(s.tabsDir, old).Path(), workspace.Open(s.tabsDir, c.Name).Path()
		if err := os.Rename(from, to); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return conns, fmt.Errorf("saved, but its tabs were not moved: %w", err)
		}
		if err := os.Rename(s.hist.path(old), s.hist.path(c.Name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return conns, fmt.Errorf("saved, but its history was not moved: %w", err)
		}
		if err := secret.Rename(old, c.Name); err != nil {
			return conns, fmt.Errorf("saved, but %w", err)
		}
	}
	switch {
	case password == nil:
	case *password == "":
		if err := secret.Delete(c.Name); err != nil {
			return conns, fmt.Errorf("saved, but could not %w", err)
		}
	default:
		if err := secret.Set(c.Name, *password); err != nil {
			return conns, fmt.Errorf("saved, but could not %w", err)
		}
	}
	return conns, nil
}

func (connStore) Password(name string) (string, error) { return secret.Get(name) }

func (connStore) SavePassword(name, password string) error { return secret.Set(name, password) }

func (s connStore) Delete(name string) ([]tui.ConnectionInfo, error) {
	cfg, err := config.DeleteConnection(s.path, name)
	if err != nil {
		return nil, err
	}
	s.sw.SetConfig(cfg)
	if err := os.Remove(workspace.Open(s.tabsDir, name).Path()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return connections(cfg), fmt.Errorf("deleted, but its tabs were not removed: %w", err)
	}
	if err := os.Remove(s.hist.path(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return connections(cfg), fmt.Errorf("deleted, but its history was not removed: %w", err)
	}
	if err := secret.Delete(name); err != nil {
		return connections(cfg), fmt.Errorf("deleted, but %w", err)
	}
	return connections(cfg), nil
}

// scriptsDir is where :sh starts: $XDG_CONFIG_HOME/pgterm/scripts, else
// ~/.config/pgterm/scripts.
func scriptsDir() (string, error) {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "pgterm", "scripts"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home directory: %w", err)
	}
	return filepath.Join(home, ".config", "pgterm", "scripts"), nil
}
