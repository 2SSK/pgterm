// Package connect turns the command line and config.toml into an open
// session: it picks the connection and finds its password.
package connect

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/config"
	"github.com/2SSK/pgterm/internal/db"
)

// Target is the connection to open. Name is empty for a URL given on the
// command line.
type Target struct {
	Name            string
	URL             string
	PasswordCommand string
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
		return Target{Name: arg, URL: c.URL, PasswordCommand: c.PasswordCommand}, nil
	}
	if strings.Contains(arg, "://") || strings.Contains(arg, "=") {
		return Target{URL: arg}, nil
	}
	return Target{}, fmt.Errorf("no connection named %q in %s (have: %s)", arg, path, strings.Join(names, ", "))
}

// Prompt asks for a password; label names the connection.
type Prompt func(label string) (string, error)

// Open connects. Passwords are tried in this order: whatever libpq's rules
// give pgx (PGPASSWORD, then ~/.pgpass); else password_command; and, only
// after the server rejects the password, a prompt.
func Open(ctx context.Context, t Target, prompt Prompt) (*db.DB, error) {
	return open(ctx, t, prompt, dial, libpqHasPassword)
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

func open(ctx context.Context, t Target, prompt Prompt, dial dialFunc, hasPassword func(string) bool) (*db.DB, error) {
	password := ""
	if t.PasswordCommand != "" && !hasPassword(t.URL) {
		p, err := runPasswordCommand(ctx, t.PasswordCommand)
		if err != nil {
			return nil, err
		}
		password = p
	}

	conn, err := dial(ctx, t.URL, password)
	if err == nil || !passwordRejected(err) {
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

// passwordRejected is SQLSTATE 28P01, invalid_password: a different
// password can help. Other auth failures (pg_hba rules) cannot.
func passwordRejected(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "28P01"
}

// runPasswordCommand runs cmd with sh and returns the first line it prints.
// Its output is never logged.
func runPasswordCommand(ctx context.Context, cmd string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var stdout, stderr bytes.Buffer
	c := exec.CommandContext(ctx, "sh", "-c", cmd)
	c.Stdout, c.Stderr = &stdout, &stderr
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("password_command failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	line, _, _ := bufio.NewReader(&stdout).ReadLine()
	if len(line) == 0 {
		return "", errors.New("password_command printed nothing")
	}
	return string(line), nil
}
