package db

import (
	"context"
	"os"
	"testing"
	"time"
)

func requireDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("PGTERM_DSN")
	if dsn == "" {
		if os.Getenv("CI") == "true" {
			t.Fatal("PGTERM_DSN must be set in CI")
		}
		t.Skip("PGTERM_DSN not set")
	}

	return dsn
}

func TestConnect(t *testing.T) {
	dsn := requireDSN(t)

	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{
			name:    "valid DSN",
			input:   dsn,
			wantErr: false,
		},
		{
			name:    "invalid port",
			input:   "postgres://postgres:password@localhost:1/postgres",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(
				context.Background(),
				5*time.Second,
			)
			defer cancel()

			conn, err := Connect(ctx, tt.input)

			if (err != nil) != tt.wantErr {
				t.Fatalf("Connect() error = %v, wantErr %v", err, tt.wantErr)
			}

			if conn != nil {
				defer func() { _ = conn.Close(context.Background()) }()
			}
		})
	}
}
