package connect

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/config"
	"github.com/2SSK/pgterm/internal/db"
)

func TestResolve(t *testing.T) {
	cfg := config.Default()
	cfg.Connections = map[string]config.Connection{
		"local": {URL: "postgres://me@localhost/app"},
		"prod":  {URL: "postgres://app@db/app", PasswordCommand: "pass show prod"},
	}

	tests := []struct {
		name, arg, def string
		want           Target
		err            string
	}{
		{"by name", "prod", "", Target{Name: "prod", URL: "postgres://app@db/app", PasswordCommand: "pass show prod"}, ""},
		{"a URL", "postgres://x@y/z", "", Target{URL: "postgres://x@y/z"}, ""},
		{"key=value", "host=y dbname=z", "", Target{URL: "host=y dbname=z"}, ""},
		{"the default", "", "local", Target{Name: "local", URL: "postgres://me@localhost/app"}, ""},
		{"unknown name", "staging", "", Target{}, `no connection named "staging" in cfg.toml (have: local, prod)`},
		{"none given, several exist", "", "", Target{}, "pgterm <name>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := cfg
			c.Main.DefaultConnection = tt.def
			got, err := Resolve(c, "cfg.toml", tt.arg)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("err = %v, want %q", err, tt.err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("Resolve = %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}

	t.Run("the only connection is the default", func(t *testing.T) {
		c := config.Default()
		c.Connections = map[string]config.Connection{"only": {URL: "postgres://a@b/c"}}
		if got, err := Resolve(c, "cfg.toml", ""); err != nil || got.Name != "only" {
			t.Errorf("got %+v, %v", got, err)
		}
	})
	t.Run("no connections at all", func(t *testing.T) {
		_, err := Resolve(config.Default(), "cfg.toml", "")
		if err == nil || !strings.Contains(err.Error(), "[connections.") {
			t.Errorf("err = %v", err)
		}
	})
}

// fakeDial records the passwords tried; the server accepts only good.
type fakeDial struct {
	good  string
	tried []string
}

func (f *fakeDial) dial(_ context.Context, _ string, password string) (*db.DB, error) {
	f.tried = append(f.tried, password)
	if password == f.good {
		return &db.DB{}, nil
	}
	return nil, &pgconn.PgError{Code: "28P01", Message: "password authentication failed"}
}

func TestOpenPasswordOrder(t *testing.T) {
	ctx := context.Background()
	noPrompt := func(string) (string, error) { return "", errors.New("no terminal") }

	t.Run("pgpass or PGPASSWORD are enough: nothing else runs", func(t *testing.T) {
		f := &fakeDial{good: ""}
		if _, err := open(ctx, Target{URL: "u", PasswordCommand: "false"}, noPrompt, f.dial, func(string) bool { return true }); err != nil {
			t.Fatal(err)
		}
		if len(f.tried) != 1 {
			t.Errorf("tried %v", f.tried)
		}
	})
	t.Run("password_command when libpq found none", func(t *testing.T) {
		f := &fakeDial{good: "s3cret"}
		_, err := open(ctx, Target{URL: "u", PasswordCommand: "printf 's3cret\\nignored'"}, noPrompt, f.dial, func(string) bool { return false })
		if err != nil || len(f.tried) != 1 || f.tried[0] != "s3cret" {
			t.Fatalf("tried %v, err %v", f.tried, err)
		}
	})
	t.Run("a prompt after the server says no", func(t *testing.T) {
		f := &fakeDial{good: "typed"}
		prompt := func(string) (string, error) { return "typed", nil }
		_, err := open(ctx, Target{URL: "u"}, prompt, f.dial, func(string) bool { return false })
		if err != nil || strings.Join(f.tried, ",") != ",typed" {
			t.Fatalf("tried %q, err %v", f.tried, err)
		}
	})
	t.Run("no prompt available: the server's error", func(t *testing.T) {
		f := &fakeDial{good: "x"}
		_, err := open(ctx, Target{URL: "u"}, noPrompt, f.dial, func(string) bool { return false })
		if err == nil || !strings.Contains(err.Error(), "password authentication failed") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a failing password_command says so", func(t *testing.T) {
		f := &fakeDial{good: "x"}
		_, err := open(ctx, Target{URL: "u", PasswordCommand: "echo nope >&2; exit 3"}, noPrompt, f.dial, func(string) bool { return false })
		if err == nil || !strings.Contains(err.Error(), "password_command") || !strings.Contains(err.Error(), "nope") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("other errors are not retried", func(t *testing.T) {
		calls := 0
		dial := func(context.Context, string, string) (*db.DB, error) {
			calls++
			return nil, errors.New("connection refused")
		}
		prompt := func(string) (string, error) { t.Fatal("must not prompt"); return "", nil }
		if _, err := open(ctx, Target{URL: "u"}, prompt, dial, func(string) bool { return false }); err == nil || calls != 1 {
			t.Fatalf("calls %d err %v", calls, err)
		}
	})
}
