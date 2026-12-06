package db

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestQuery(t *testing.T) {
	dsn := requireDSN(t)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	conn, err := Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()

	tests := []struct {
		name    string
		query   string
		wantErr bool
	}{
		{
			name:    "valid query",
			query:   "SELECT 1",
			wantErr: false,
		},
		{
			name:    "missing table",
			query:   "SELECT * FROM pgterm_missing_table",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := conn.Query(ctx, tt.query, 0)

			if (err != nil) != tt.wantErr {
				t.Fatalf("Query() error = %v, wantErr = %v", err, tt.wantErr)
			}

			if tt.wantErr {
				return
			}

			if len(result.Columns) != 1 {
				t.Fatalf("expected 1 column, got %d", len(result.Columns))
			}

			if result.Columns[0] != "?column?" {
				t.Errorf("expected column name ?column?, got %q", result.Columns[0])
			}

			if len(result.Rows) != 1 {
				t.Fatalf("expected 1 row, got %d", len(result.Rows))
			}

			if got := string(result.Rows[0][0]); got != "1" {
				t.Errorf("expected 1, got %s", got)
			}
		})
	}

	t.Run("NULL and empty string differ", func(t *testing.T) {
		result, err := conn.Query(ctx, "SELECT NULL As a, '' AS b", 0)
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}

		if len(result.Rows) != 1 {
			t.Fatalf("expected 1 row, got %d", len(result.Rows))
		}

		// SQL NULL should become nil
		if result.Rows[0][0] != nil {
			t.Errorf("column a (NULL): got %q, want nil", result.Rows[0][0])
		}

		// empty string '' should be non-nil  but length 0
		if result.Rows[0][1] == nil {
			t.Errorf("column b (empty string): got %q (len %d), want length 0", result.Rows[0][1], len(result.Rows[0][1]))
		}
	})

	t.Run("session is read-only", func(t *testing.T) {
		_, err := conn.Query(ctx, "CREATE TABLE pgterm_must_not_exist (id int)", 0)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) {
			t.Fatalf("want a PostgreSQL error, got %v", err)
		}
		if pgErr.Code != "25006" {
			t.Errorf("want SQLSTATE 25006 (read_only_sql_transaction), got %s", pgErr.Code)
		}
	})

	t.Run("application_name is pgterm", func(t *testing.T) {
		result, err := conn.Query(ctx, "SHOW application_name", 0)
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		if got := string(result.Rows[0][0]); got != "pgterm" {
			t.Errorf("application_name = %q, want pgterm", got)
		}
	})

	t.Run("command tag is kept", func(t *testing.T) {
		result, err := conn.Query(ctx, "SELECT 1 UNION ALL SELECT 2", 0)
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		if result.Tag != "SELECT 2" {
			t.Errorf("Tag = %q, want SELECT 2", result.Tag)
		}
	})

	t.Run("statement without rows has no columns", func(t *testing.T) {
		result, err := conn.Query(ctx, "SET search_path = public", 0)
		if err != nil {
			t.Fatalf("Query() error = %v", err)
		}
		if len(result.Columns) != 0 || result.Tag != "SET" {
			t.Errorf("got columns %v tag %q, want none and SET", result.Columns, result.Tag)
		}
	})

	t.Run("batch returns the last result", func(t *testing.T) {
		result, err := conn.Batch(ctx, "SELECT 1 AS a; SELECT 'x' AS b, NULL AS c, '' AS d", 0)
		if err != nil {
			t.Fatalf("Batch() error = %v", err)
		}
		if len(result.Columns) != 3 || result.Columns[0] != "b" || result.Tag != "SELECT 1" {
			t.Fatalf("got columns %v tag %q, want the second statement's", result.Columns, result.Tag)
		}
		if result.Rows[0][1] != nil || result.Rows[0][2] == nil {
			t.Errorf("batch must keep NULL distinct from empty: %q", result.Rows[0])
		}
	})

	t.Run("batch error is a server error", func(t *testing.T) {
		_, err := conn.Batch(ctx, "SELECT 1; SELECT * FROM pgterm_missing_table", 0)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42P01" {
			t.Fatalf("want 42P01, got %v", err)
		}
		if _, err := conn.Query(ctx, "SELECT 1", 0); err != nil {
			t.Errorf("session unusable after a batch error: %v", err)
		}
	})

	t.Run("label has no password", func(t *testing.T) {
		cfg, _ := pgconn.ParseConfig(dsn)
		if cfg.Password != "" && strings.Contains(conn.Label(), cfg.Password) {
			t.Error("label contains the password")
		}
		if !strings.Contains(conn.Label(), "@") {
			t.Errorf("label = %q, want user@host:port/db", conn.Label())
		}
	})

	t.Run("column types are named", func(t *testing.T) {
		result, err := conn.Query(ctx, "SELECT 1::int8 AS a, 'x'::text AS b, '{}'::jsonb AS c, now() AS d", 0)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"int8", "text", "jsonb", "timestamptz"}
		for i, w := range want {
			if result.Types[i] != w {
				t.Errorf("type of %s = %q, want %q", result.Columns[i], result.Types[i], w)
			}
		}
	})
}
