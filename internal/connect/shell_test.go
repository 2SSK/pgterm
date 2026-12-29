package connect

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/config"
)

// psqlIn runs psql with env added to this process's and returns its output.
func psqlIn(t *testing.T, env []string, sql string) (string, error) {
	t.Helper()
	cmd := exec.Command("psql", "-X", "-At", "-c", sql)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// TestShell: the environment :sh gives a shell reaches the session's
// database with psql, read-only when the session is, through the tunnel
// when there is one, and never holds the password itself.
func TestShell(t *testing.T) {
	dsn := os.Getenv("PGTERM_DSN")
	if dsn == "" {
		t.Skip("PGTERM_DSN not set")
	}
	if _, err := exec.LookPath("psql"); err != nil {
		t.Skip("psql not installed")
	}
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	// Only what :sh sets reaches psql.
	for _, k := range []string{"PGHOST", "PGPORT", "PGUSER", "PGDATABASE", "PGPASSWORD", "PGPASSFILE", "PGOPTIONS", "PGSSLMODE"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	ctx := context.Background()
	tmp := t.TempDir()
	noKeyring := func(string) (string, error) { return "", errors.New("no keyring") }

	t.Run("read-only", func(t *testing.T) {
		sh, err := shell(ctx, Target{URL: dsn}, true, "", noKeyring, tmp)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = sh.Close() }()
		if out, err := psqlIn(t, sh.Env, "select current_database()"); err != nil || out != cfg.Database {
			t.Fatalf("psql: %q %v", out, err)
		}
		if out, _ := psqlIn(t, sh.Env, "create table pgterm_shell_refused (a int)"); !strings.Contains(out, "read-only") {
			t.Errorf("a write is refused: %q", out)
		}
		for _, e := range sh.Env {
			if cfg.Password != "" && strings.Contains(e, cfg.Password) {
				t.Errorf("the password is in the environment: %s", e)
			}
		}
	})

	t.Run("write", func(t *testing.T) {
		// A shell pgterm runs in may be a READ shell of another pgterm:
		// WRITE still writes.
		t.Setenv("PGOPTIONS", "-c default_transaction_read_only=on")
		sh, err := shell(ctx, Target{URL: dsn}, false, "", noKeyring, tmp)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = sh.Close() }()
		if out, err := psqlIn(t, sh.Env, "show default_transaction_read_only"); err != nil || out != "off" {
			t.Errorf("writes allowed: %q %v", out, err)
		}
	})

	t.Run("close removes the password file", func(t *testing.T) {
		if cfg.Password == "" {
			t.Skip("PGTERM_DSN has no password")
		}
		sh, err := shell(ctx, Target{URL: dsn}, true, "", noKeyring, tmp)
		if err != nil {
			t.Fatal(err)
		}
		var file string
		for _, e := range sh.Env {
			if v, ok := strings.CutPrefix(e, "PGPASSFILE="); ok {
				file = v
			}
		}
		info, err := os.Stat(file)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("password file %s: %v %v", file, info, err)
		}
		_ = sh.Close()
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Errorf("still there after Close: %v", err)
		}
	})

	t.Run("through the tunnel", func(t *testing.T) {
		u, err := url.Parse(dsn)
		if err != nil || u.Scheme == "" {
			t.Skip("PGTERM_DSN is not a URL")
		}
		t.Setenv("SSH_AUTH_SOCK", "")
		key, pub := keyFile(t)
		srv := startSSH(t, pub)
		host, portStr, _ := net.SplitHostPort(srv.addr)
		port, _ := strconv.Atoi(portStr)
		bastion := &config.SSH{Host: host, Port: port, User: "me", Key: key}
		known := knownHostsFile(t, srv.addr, srv.hostKey)
		sh, err := shell(ctx, Target{URL: dsn, SSH: bastion}, true, known, noKeyring, tmp)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = sh.Close() }()
		if out, err := psqlIn(t, sh.Env, "select 1"); err != nil || out != "1" {
			t.Fatalf("psql through the tunnel: %q %v", out, err)
		}
		if srv.forwards.Load() == 0 {
			t.Error("psql did not go through the tunnel")
		}
	})
}

// TestPassLine: a password file line escapes : and \ as libpq reads them.
func TestPassLine(t *testing.T) {
	if got, want := passLine(`a:b\c`), `*:*:*:*:a\:b\\c`+"\n"; got != want {
		t.Errorf("passLine = %q, want %q", got, want)
	}
}
