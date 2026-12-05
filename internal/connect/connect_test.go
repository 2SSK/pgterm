package connect

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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
		"prod":  {URL: "postgres://app@db/app", SSH: &config.SSH{Host: "jump", User: "me"}},
	}

	tests := []struct {
		name, arg, def string
		want           Target
		err            string
	}{
		{"by name", "prod", "", Target{Name: "prod", URL: "postgres://app@db/app", SSH: &config.SSH{Host: "jump", User: "me"}}, ""},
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
			if err != nil || !reflect.DeepEqual(got, tt.want) {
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

func noSaved(string) (string, error) { return "", nil }

func TestOpenPasswordOrder(t *testing.T) {
	ctx := context.Background()
	noPrompt := func(string) (string, error) { return "", errors.New("no terminal") }

	t.Run("pgpass or PGPASSWORD are enough: nothing else runs", func(t *testing.T) {
		f := &fakeDial{good: ""}
		if _, err := open(ctx, Target{Name: "prod", URL: "u"}, noPrompt, f.dial, func(string) bool { return true }, func(string) (string, error) { t.Fatal("pgpass is enough"); return "", nil }); err != nil {
			t.Fatal(err)
		}
		if len(f.tried) != 1 {
			t.Errorf("tried %v", f.tried)
		}
	})
	t.Run("a prompt after the server says no", func(t *testing.T) {
		f := &fakeDial{good: "typed"}
		prompt := func(string) (string, error) { return "typed", nil }
		_, err := open(ctx, Target{URL: "u"}, prompt, f.dial, func(string) bool { return false }, noSaved)
		if err != nil || strings.Join(f.tried, ",") != ",typed" {
			t.Fatalf("tried %q, err %v", f.tried, err)
		}
	})
	t.Run("no prompt available: the server's error", func(t *testing.T) {
		f := &fakeDial{good: "x"}
		_, err := open(ctx, Target{URL: "u"}, noPrompt, f.dial, func(string) bool { return false }, noSaved)
		if err == nil || !strings.Contains(err.Error(), "password authentication failed") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a typed password goes first, without a keyring lookup", func(t *testing.T) {
		f := &fakeDial{good: "typed"}
		saved := func(string) (string, error) { t.Fatal("no lookup"); return "", nil }
		_, err := open(ctx, Target{Name: "prod", URL: "u", Password: "typed"}, noPrompt, f.dial, func(string) bool { return false }, saved)
		if err != nil || strings.Join(f.tried, ",") != "typed" {
			t.Fatalf("tried %q, err %v", f.tried, err)
		}
	})
	t.Run("a named connection uses its saved password", func(t *testing.T) {
		f := &fakeDial{good: "kept"}
		saved := func(name string) (string, error) {
			if name != "prod" {
				t.Errorf("looked up %q", name)
			}
			return "kept", nil
		}
		_, err := open(ctx, Target{Name: "prod", URL: "u"}, noPrompt, f.dial, func(string) bool { return false }, saved)
		if err != nil || strings.Join(f.tried, ",") != "kept" {
			t.Fatalf("tried %q, err %v", f.tried, err)
		}
	})
	t.Run("other errors are not retried", func(t *testing.T) {
		calls := 0
		dial := func(context.Context, string, string) (*db.DB, error) {
			calls++
			return nil, errors.New("connection refused")
		}
		prompt := func(string) (string, error) { t.Fatal("must not prompt"); return "", nil }
		if _, err := open(ctx, Target{URL: "u"}, prompt, dial, func(string) bool { return false }, noSaved); err == nil || calls != 1 {
			t.Fatalf("calls %d err %v", calls, err)
		}
	})
}

func TestWithDatabase(t *testing.T) {
	tests := []struct{ in, db, want string }{
		{"postgres://me@localhost:5432/app", "other", "postgres://me@localhost:5432/other"},
		{"postgres://me@db/app?sslmode=verify-full", "x", "postgres://me@db/x?sslmode=verify-full"},
		{"postgresql://me@db", "x", "postgresql://me@db/x"},
		{"postgres://me@db/app", "my db", "postgres://me@db/my%20db"},
		{"host=db user=me dbname=app", "x", "host=db user=me dbname='x'"},
		{"host=db user=me", "it's", `host=db user=me dbname='it\'s'`},
	}
	for _, tt := range tests {
		got, err := WithDatabase(tt.in, tt.db)
		if err != nil || got != tt.want {
			t.Errorf("WithDatabase(%q, %q) = %q, %v; want %q", tt.in, tt.db, got, err, tt.want)
		}
	}
	if _, err := WithDatabase("postgres://me@db/app", ""); err == nil {
		t.Error("an empty database name must fail")
	}
}

func TestSwitcherNames(t *testing.T) {
	cfg := config.Default()
	cfg.Connections = map[string]config.Connection{"a": {URL: "postgres://x@127.0.0.1:1/a"}}
	s := NewSwitcher(cfg, "cfg.toml", Target{Name: "a", URL: "postgres://x@127.0.0.1:1/a"})
	if _, _, err := s.Connection(context.Background(), "nope", ""); err == nil || !strings.Contains(err.Error(), `no connection named "nope"`) {
		t.Errorf("err = %v", err)
	}
	if _, _, err := s.Database(context.Background(), "other", ""); err == nil {
		t.Error("a closed port must fail")
	}
	if s.Current().URL != "postgres://x@127.0.0.1:1/a" {
		t.Error("a failed switch keeps the current target")
	}
	if !PasswordRejected(fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "28P01"})) || PasswordRejected(&pgconn.PgError{Code: "28000"}) {
		t.Error("only 28P01 is a rejected password")
	}
}

func TestDescribe(t *testing.T) {
	for in, want := range map[string]string{
		"postgres://me@db:6543/app?sslmode=verify-full": "me@db:6543/app",
		"postgres://me@db/app":                          "me@db:5432/app",
		"host=db dbname=app":                            "host=db dbname=app",
	} {
		if got := Describe(in); got != want {
			t.Errorf("Describe(%q) = %q, want %q", in, got, want)
		}
	}
}
