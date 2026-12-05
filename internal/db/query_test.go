package db

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestQuery(t *testing.T) {
	dsn := os.Getenv("PGTERM_DSN")
	if dsn == "" {
		t.Skip("PGTERM_DSN not set")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	conn, err := Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer conn.Close(ctx)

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
			result, err := conn.Query(ctx, tt.query)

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
		result, err := conn.Query(ctx, "SELECT NULL As a, '' AS b")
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
}
