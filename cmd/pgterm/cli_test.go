package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/2SSK/pgterm/internal/config"
	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/exitcode"
)

func TestParseArgs(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantSQL string
		wantErr bool
	}{
		{
			name:    "valid query",
			args:    []string{"-Q", "SELECT 1"},
			wantSQL: "SELECT 1",
		},
		{
			name:    "missing query",
			args:    []string{},
			wantErr: true,
		},
		{
			name:    "unknown flag",
			args:    []string{"-invalid", "value"},
			wantErr: true,
		},
		{
			name:    "unexpected positional argument",
			args:    []string{"-Q", "SELECT 1", "unexpected"},
			wantErr: true,
		},
		{
			name:    "empty query",
			args:    []string{"-Q", ""},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer

			got, err := parseArgs(tt.args, &stderr)

			if (err != nil) != tt.wantErr {
				t.Fatalf("parseArgs() error = %v, wantErr %v", err, tt.wantErr)
			}

			if err == nil && got != tt.wantSQL {
				t.Errorf("parseArgs() = %q, want %q", got, tt.wantSQL)
			}
		})
	}
}

func TestRunCLI(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{
			name:     "no arguments",
			args:     []string{},
			wantCode: exitcode.Usage,
		},
		{
			name:     "unknown command",
			args:     []string{"foo"},
			wantCode: exitcode.Usage,
		},
		{
			name:     "missing query",
			args:     []string{"run"},
			wantCode: exitcode.Usage,
		},
		{
			name:     "unexpected argument",
			args:     []string{"run", "-Q", "SELECT 1", "extra"},
			wantCode: exitcode.Usage,
		},
		{
			name:     "valid query",
			args:     []string{"run", "-Q", "SELECT 1"},
			wantCode: exitcode.Success,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer

			fake := &fakeDB{
				result: db.Result{
					Columns: []string{"n"},
					Rows: [][][]byte{
						{[]byte("1")},
					},
				},
			}

			loadConfig := func() (config.Config, error) {
				return config.Config{PgtermDsn: "fake-dsn"}, nil
			}

			connect := func(ctx context.Context, dsn string) (database, error) {
				return fake, nil
			}

			got := runCLI(
				tt.args,
				loadConfig,
				connect,
				&stdout,
				&stderr,
			)

			if got != tt.wantCode {
				t.Errorf("runCLI() = %d, want %d", got, tt.wantCode)
			}

			if tt.wantCode == exitcode.Usage {
				if stderr.Len() == 0 {
					t.Error("stderr is empty, want usage error")
				}

				if stdout.Len() != 0 {
					t.Errorf("stdout = %q, want empty", stdout.String())
				}
			}

			if tt.wantCode == exitcode.Success {
				if stdout.Len() == 0 {
					t.Error("stdout is empty, want query result")
				}

				if fake.query != "SELECT 1" {
					t.Errorf("query = %q, want SELECT 1", fake.query)
				}
			}
		})
	}
}
