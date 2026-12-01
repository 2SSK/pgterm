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
			rows, err := conn.Query(ctx, tt.query)

			if (err != nil) != tt.wantErr {
				t.Fatalf("Query() error = %v, wantErr = %v", err, tt.wantErr)
			}

			if tt.wantErr {
				return
			}

			if len(rows) != 1 {
				t.Fatalf("expected 1 row, got %d", len(rows))
			}

			if got := string(rows[0][0]); got != "1" {
				t.Errorf("expected 1, got %s", got)
			}
		})
	}
}
