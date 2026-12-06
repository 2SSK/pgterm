package meta

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/db"
)

func TestParse(t *testing.T) {
	tests := []struct {
		line string
		want []string // fragments of the SQL
		err  string
	}{
		{`\l`, []string{"FROM pg_database", "pg_size_pretty"}, ""},
		{`\dt`, []string{"c.relkind IN ('r', 'p')", "pg_table_is_visible"}, ""},
		{`\dt+`, []string{"c.relkind IN ('r', 'p')"}, ""},
		{`\dv`, []string{"('v')"}, ""},
		{`\di`, []string{"('i', 'I')"}, ""},
		{`\d`, []string{"'r', 'p', 'v', 'm', 'S', 'f'"}, ""},
		{`\d orders`, []string{"'orders'::regclass", "format_type"}, ""},
		{`\d public.ord*`, []string{"c.relname ~ '^(ord.*)$'", "n.nspname ~ '^(public)$'"}, ""},
		{`\dt Ord?rs`, []string{"c.relname ~ '^(ord.rs)$'", "pg_table_is_visible"}, ""},
		{`\dt "Ord*"`, []string{`c.relname ~ '^(Ord\*)$'`}, ""},
		{`\dn`, []string{"FROM pg_namespace"}, ""},
		{`\df`, []string{"FROM pg_proc", "pg_function_is_visible"}, ""},
		{`\du`, []string{"FROM pg_roles"}, ""},
		{`\dt it's`, []string{`'^(it''s)$'`}, ""},

		{`\copy t to x.csv`, nil, "D8"},
		{`\zz`, nil, `\zz is not supported. Try:`},
		{`\dt a b`, nil, "at most one pattern"},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			cmd, err := Parse(tt.line)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("err = %v, want %q", err, tt.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tt.want {
				if !strings.Contains(cmd.SQL, w) {
					t.Errorf("SQL lacks %q:\n%s", w, cmd.SQL)
				}
			}
		})
	}

	if cmd, err := Parse(`\c other_db`); err != nil || !cmd.Connect || cmd.Database != "other_db" {
		t.Errorf(`\c other_db = %+v, %v`, cmd, err)
	}
	if cmd, err := Parse(`\c`); err != nil || !cmd.Connect || cmd.Database != "" {
		t.Errorf(`\c = %+v, %v`, cmd, err)
	}
	if _, err := Parse(`\c db user host`); err == nil {
		t.Error(`\c with user and host is not supported`)
	}
	if cmd, err := Parse(`\x`); err != nil || !cmd.Record || cmd.SQL != "" {
		t.Errorf(`\x = %+v, %v`, cmd, err)
	}
}

// TestQueriesRun checks every generated query against a real server.
func TestQueriesRun(t *testing.T) {
	dsn := os.Getenv("PGTERM_DSN")
	if dsn == "" {
		if os.Getenv("CI") == "true" {
			t.Fatal("PGTERM_DSN must be set in CI")
		}
		t.Skip("PGTERM_DSN not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()

	for _, line := range []string{`\l`, `\l t*`, `\d`, `\dt`, `\dv`, `\dm`, `\di`, `\ds`, `\dn`, `\df`, `\du`,
		`\d pg_database`, `\dt pg_catalog.pg_class`, `\df pg_catalog.now`, `\dt it's`} {
		t.Run(line, func(t *testing.T) {
			cmd, err := Parse(line)
			if err != nil {
				t.Fatal(err)
			}
			res, err := conn.Query(ctx, cmd.SQL, 0)
			if err != nil {
				t.Fatalf("query failed: %v\n%s", err, cmd.SQL)
			}
			if len(res.Columns) == 0 {
				t.Error("want columns")
			}
		})
	}

	t.Run(`\d of a missing relation is 42P01`, func(t *testing.T) {
		cmd, _ := Parse(`\d pgterm_missing`)
		_, err := conn.Query(ctx, cmd.SQL, 0)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42P01" {
			t.Errorf("err = %v", err)
		}
	})
	t.Run(`\d pg_database lists its columns`, func(t *testing.T) {
		cmd, _ := Parse(`\d pg_database`)
		res, _ := conn.Query(ctx, cmd.SQL, 0)
		if len(res.Rows) == 0 || string(res.Rows[0][0]) != "oid" {
			t.Errorf("rows = %q", res.Rows)
		}
	})
}
