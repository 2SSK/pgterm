package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/2SSK/pgterm/internal/config"
	"github.com/2SSK/pgterm/internal/exitcode"
	"github.com/jackc/pgx/v5/pgconn"
)

type fakeDB struct {
	rows     [][][]byte
	queryErr error
	closed   bool
}

func (f *fakeDB) Query(ctx context.Context, sql string) ([][][]byte, error) {
	return f.rows, f.queryErr
}

func (f *fakeDB) Close(ctx context.Context) error {
	f.closed = true
	return nil
}

func TestRun(t *testing.T) {
	tests := []struct {
		name     string
		stage    string
		err      error
		wantCode int
	}{
		{"success", "", nil, exitcode.Success},
		{"config fails", "config", errors.New("missing DSN"), exitcode.Software},
		{"connect fails", "connect", errors.New("connection refused"), exitcode.Unavailable},
		{"query fails, server", "query", &pgconn.PgError{Code: "42P01"}, exitcode.SQL},
		{"query fails, not server", "query", errors.New("conn closed"), exitcode.Software},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			fake := &fakeDB{
				rows:     [][][]byte{{[]byte("1")}},
				queryErr: tt.err,
			}

			loadConfig := func() (config.Config, error) {
				if tt.stage == "config" {
					return config.Config{}, tt.err
				}

				return config.Config{PgtermDsn: "fake-dsn"}, nil
			}

			connect := func(ctx context.Context, dsn string) (database, error) {
				if tt.stage == "connect" {
					return nil, tt.err
				}

				return fake, nil
			}

			got := run(loadConfig, connect, &stdout, &stderr)

			if got != tt.wantCode {
				t.Errorf("run() = %d, want %d", got, tt.wantCode)
			}

			if tt.wantCode == exitcode.Success {
				if !strings.Contains(stdout.String(), "1") {
					t.Errorf("stdout = %q, want it to contain 1", stdout.String())
				}
			} else {
				if stdout.Len() != 0 {
					t.Errorf("stdout = %q, want empty", stdout.String())
				}

				if stderr.Len() == 0 {
					t.Errorf("stderr is empty, want an error message")
				}
			}
		})
	}
}
