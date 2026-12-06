// Package connect turns the command line and config.toml into an open
// session: it picks the connection and finds its password.
package connect

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/config"
	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/secret"
)

// Target is the connection to open. Name is empty for a URL given on the
// command line.
type Target struct {
	Name string
	URL  string
	SSH  *config.SSH // a tunnel through a bastion; nil connects directly
	// Password was typed for this session. It is tried first and kept in
	// memory only, so \c to another database on the server reuses it.
	Password string
}

// Resolve picks the connection for the command-line argument: a name from
// config.toml, a URL, or — with no argument — default_connection or the
// only connection there is.
func Resolve(cfg config.Config, path, arg string) (Target, error) {
	names := make([]string, 0, len(cfg.Connections))
	for n := range cfg.Connections {
		names = append(names, n)
	}
	sort.Strings(names)

	if arg == "" {
		switch {
		case cfg.Main.DefaultConnection != "":
			arg = cfg.Main.DefaultConnection
		case len(names) == 1:
			arg = names[0]
		case len(names) == 0:
			return Target{}, fmt.Errorf("no connections in %s: add a [connections.<name>] table with a url, or run pgterm postgres://…", path)
		default:
			return Target{}, fmt.Errorf("which database? run pgterm <name> (%s), or set default_connection in %s", strings.Join(names, ", "), path)
		}
	}
	if c, ok := cfg.Connections[arg]; ok {
		return Target{Name: arg, URL: c.URL, SSH: c.SSH}, nil
	}
	if strings.Contains(arg, "://") || strings.Contains(arg, "=") {
		return Target{URL: arg}, nil
	}
	return Target{}, fmt.Errorf("no connection named %q in %s (have: %s)", arg, path, strings.Join(names, ", "))
}

// Prompt asks for a password; label names the connection.
type Prompt func(label string) (string, error)

// Open connects, through the SSH tunnel when there is one. Passwords are
// tried in this order: whatever libpq's rules give pgx (PGPASSWORD, then
// ~/.pgpass); else the one saved in the keyring for a named connection;
// and, only after the server rejects the password, a prompt.
func Open(ctx context.Context, t Target, prompt Prompt) (*db.DB, error) {
	return openVia(ctx, t, prompt, defaultKnownHosts())
}

func openVia(ctx context.Context, t Target, prompt Prompt, knownHosts string) (*db.DB, error) {
	if t.SSH == nil {
		return open(ctx, t, prompt, dial, libpqHasPassword, secret.Get)
	}
	client, err := tunnel(*t.SSH, knownHosts)
	if err != nil {
		return nil, err
	}
	via := func(ctx context.Context, url, password string) (*db.DB, error) {
		ctx, cancel := context.WithTimeout(ctx, dialTimeout)
		defer cancel()
		return db.Connect(ctx, url, db.WithPassword(password), db.WithDialer(client.DialContext), db.WithOnClose(client.Close))
	}
	conn, err := open(ctx, t, prompt, via, libpqHasPassword, secret.Get)
	if err != nil {
		_ = client.Close()
	}
	return conn, err
}

type dialFunc func(ctx context.Context, url, password string) (*db.DB, error)

// dialTimeout bounds each connection attempt, not the time spent typing a
// password between attempts.
const dialTimeout = 10 * time.Second

func dial(ctx context.Context, url, password string) (*db.DB, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	if password == "" {
		return db.Connect(ctx, url)
	}
	return db.Connect(ctx, url, db.WithPassword(password))
}

// libpqHasPassword reports whether pgx found a password for url in the URL,
// PGPASSWORD or ~/.pgpass.
func libpqHasPassword(url string) bool {
	cfg, err := pgconn.ParseConfig(url)
	return err == nil && cfg.Password != ""
}

func open(ctx context.Context, t Target, prompt Prompt, dial dialFunc, hasPassword func(string) bool, saved func(string) (string, error)) (*db.DB, error) {
	password := t.Password
	if password == "" && t.Name != "" && !hasPassword(t.URL) {
		// A keyring that is missing or locked is not fatal: the other
		// sources still apply.
		password, _ = saved(t.Name)
	}

	conn, err := dial(ctx, t.URL, password)
	if err == nil || !PasswordRejected(err) {
		return conn, err
	}
	typed, perr := prompt(label(t))
	if perr != nil {
		return nil, err // no way to ask: report the server's refusal
	}
	return dial(ctx, t.URL, typed)
}

func label(t Target) string {
	if t.Name != "" {
		return t.Name
	}
	return "the database"
}

// PasswordRejected reports SQLSTATE 28P01, invalid_password: the password
// was wrong or missing, so a different one can help. Other auth failures
// (pg_hba rules) cannot.
func PasswordRejected(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "28P01"
}

// WithDatabase returns url pointing at another database on the same server,
// keeping the user, host, port and options: what psql's \c dbname does.
func WithDatabase(dsn, dbname string) (string, error) {
	if dbname == "" {
		return "", errors.New("which database? \\c <name>")
	}
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			return "", fmt.Errorf("parse url: %w", err)
		}
		u.Path = "/" + dbname
		u.RawPath = ""
		return u.String(), nil
	}
	// key=value form: a later dbname overrides an earlier one.
	fields := strings.Fields(dsn)
	kept := fields[:0]
	for _, f := range fields {
		if !strings.HasPrefix(f, "dbname=") {
			kept = append(kept, f)
		}
	}
	quoted := "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(dbname) + "'"
	return strings.Join(append(kept, "dbname="+quoted), " "), nil
}

// Switcher opens other databases and connections for a running session.
// Inside the TUI there is no terminal to prompt on: when the password is
// rejected the TUI asks and calls again with it.
type Switcher struct {
	mu      sync.Mutex
	cfg     config.Config
	path    string
	current Target
}

func NewSwitcher(cfg config.Config, path string, current Target) *Switcher {
	return &Switcher{cfg: cfg, path: path, current: current}
}

// Current is the target of the open session.
func (s *Switcher) Current() Target {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current
}

// SetConfig replaces the configuration after config.toml was edited.
func (s *Switcher) SetConfig(cfg config.Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cfg
}

func noPrompt(string) (string, error) {
	return "", errors.New("no terminal to ask on")
}

// Database opens another database on the current server (\c dbname).
// password, when not empty, replaces the session's.
func (s *Switcher) Database(ctx context.Context, dbname, password string) (*db.DB, Target, error) {
	t := s.Current()
	if password != "" {
		t.Password = password
	}
	u, err := WithDatabase(t.URL, dbname)
	if err != nil {
		return nil, Target{}, err
	}
	t.URL = u
	conn, err := Open(ctx, t, noPrompt)
	if err != nil {
		return nil, Target{}, err
	}
	s.mu.Lock()
	s.current = t
	s.mu.Unlock()
	return conn, t, nil
}

// Monitor opens another session on the current target, for watching the
// server while the main session is busy or inside a transaction.
func (s *Switcher) Monitor(ctx context.Context) (*db.DB, error) {
	return Open(ctx, s.Current(), noPrompt)
}

// Connection opens a named connection from config.toml, with password when
// it is not empty.
func (s *Switcher) Connection(ctx context.Context, name, password string) (*db.DB, Target, error) {
	s.mu.Lock()
	c, ok := s.cfg.Connections[name]
	s.mu.Unlock()
	if !ok {
		return nil, Target{}, fmt.Errorf("no connection named %q in %s", name, s.path)
	}
	t := Target{Name: name, URL: c.URL, SSH: c.SSH, Password: password}
	conn, err := Open(ctx, t, noPrompt)
	if err != nil {
		return nil, Target{}, err
	}
	s.mu.Lock()
	s.current = t
	s.mu.Unlock()
	return conn, t, nil
}

// Describe shows a connection URL without secrets, as user@host:port/db.
// key=value strings are shown as they are; they hold no password, as
// config.toml refuses one.
func Describe(dsn string) string {
	u, err := url.Parse(dsn)
	if err != nil || u.Scheme == "" {
		return dsn
	}
	host := u.Host
	if u.Port() == "" {
		host += ":5432"
	}
	return u.User.Username() + "@" + host + u.Path
}
