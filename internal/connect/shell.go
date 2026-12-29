package connect

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/config"
	"github.com/2SSK/pgterm/internal/secret"
)

// Shell is what a shell needs to reach the session's database with psql and
// friends: libpq's environment variables. Close stops the tunnel's local
// port, when there is one, and removes the password file.
type Shell struct {
	Env   []string
	close func() error
}

// Close ends what the shell was given; call it once the shell exits.
func (s *Shell) Close() error { return s.close() }

// Shell prepares a shell for the current session: same server, database,
// user and password, through the same SSH tunnel. readOnly makes every
// session the shell opens read-only, as pgterm's READ is; otherwise they
// may write, whatever an inherited PGOPTIONS says.
func (s *Switcher) Shell(ctx context.Context, readOnly bool) (*Shell, error) {
	return shell(ctx, s.Current(), readOnly, defaultKnownHosts(), secret.Get, os.TempDir())
}

func shell(_ context.Context, t Target, readOnly bool, knownHosts string, saved func(string) (string, error), tmp string) (*Shell, error) {
	cfg, err := pgconn.ParseConfig(t.URL)
	if err != nil {
		return nil, fmt.Errorf("parse url: %w", err)
	}
	password := t.Password
	if password == "" && t.Name != "" && cfg.Password == "" {
		password, _ = saved(t.Name)
	}
	if password == "" {
		password = cfg.Password
	}

	host, port := cfg.Host, strconv.Itoa(int(cfg.Port))
	var closers []func() error
	end := func() error {
		var first error
		for i := len(closers) - 1; i >= 0; i-- {
			if err := closers[i](); err != nil && first == nil {
				first = err
			}
		}
		return first
	}
	if t.SSH != nil {
		local, stop, err := forward(*t.SSH, knownHosts, net.JoinHostPort(host, port))
		if err != nil {
			return nil, err
		}
		closers = append(closers, stop)
		host, port, _ = net.SplitHostPort(local)
	}

	env := []string{
		"PGHOST=" + host,
		"PGPORT=" + port,
		"PGUSER=" + cfg.User,
		"PGDATABASE=" + cfg.Database,
		"PGAPPNAME=pgterm-shell",
	}
	if mode := param(t.URL, "sslmode"); mode != "" {
		env = append(env, "PGSSLMODE="+mode)
	}
	if root := param(t.URL, "sslrootcert"); root != "" {
		env = append(env, "PGSSLROOTCERT="+root)
	}
	// The mode is always said, after anything inherited: a later -c wins,
	// so a WRITE shell writes even when pgterm runs in a READ one.
	mode := "off"
	if readOnly {
		mode = "on"
	}
	env = append(env, "PGOPTIONS="+strings.TrimSpace(os.Getenv("PGOPTIONS")+" -c default_transaction_read_only="+mode))
	if password != "" {
		f, err := os.CreateTemp(tmp, "pgterm-pass-*")
		if err != nil {
			_ = end()
			return nil, fmt.Errorf("password file: %w", err)
		}
		name := f.Name()
		closers = append(closers, func() error { return os.Remove(name) })
		_, werr := f.WriteString(passLine(password))
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			_ = end()
			return nil, fmt.Errorf("password file: %w", werr)
		}
		env = append(env, "PGPASSFILE="+name)
	}
	return &Shell{Env: env, close: end}, nil
}

// passLine is a .pgpass line that matches any server, for one password.
func passLine(password string) string {
	return "*:*:*:*:" + strings.NewReplacer(`\`, `\\`, `:`, `\:`).Replace(password) + "\n"
}

// forward opens a local port that reaches addr through the bastion, for
// programs that cannot use pgterm's tunnel themselves.
func forward(s config.SSH, knownHosts, addr string) (local string, stop func() error, err error) {
	client, err := tunnel(s, knownHosts)
	if err != nil {
		return "", nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = client.Close()
		return "", nil, fmt.Errorf("local port: %w", err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				r, err := client.Dial("tcp", addr)
				if err != nil {
					return
				}
				defer func() { _ = r.Close() }()
				done := make(chan struct{}, 2)
				go func() { _, _ = io.Copy(r, c); done <- struct{}{} }()
				go func() { _, _ = io.Copy(c, r); done <- struct{}{} }()
				<-done
			}()
		}
	}()
	return ln.Addr().String(), func() error {
		lerr := ln.Close()
		if err := client.Close(); err != nil {
			return err
		}
		return lerr
	}, nil
}

// param is one connection parameter as written in a URL or a key=value
// string; "" when absent.
func param(dsn, key string) string {
	if u, err := url.Parse(dsn); err == nil && (u.Scheme == "postgres" || u.Scheme == "postgresql") {
		return u.Query().Get(key)
	}
	for _, f := range strings.Fields(dsn) {
		if v, ok := strings.CutPrefix(f, key+"="); ok {
			return strings.Trim(v, `'`)
		}
	}
	return ""
}
