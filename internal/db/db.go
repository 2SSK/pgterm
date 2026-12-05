package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

type DB struct {
	conn  *pgconn.PgConn
	label string
}

// Result holds one statement's output. Columns is empty for statements that
// return no rows (INSERT, CREATE, ...); Tag is always the server's command tag.
type Result struct {
	Columns []string
	Types   []string // type name per column, e.g. "int4", "jsonb"; the OID when unknown
	Rows    [][][]byte
	Tag     string
}

// Option adjusts the connection settings parsed from the DSN.
type Option func(*pgconn.Config)

// WithPassword supplies a password the DSN, PGPASSWORD and ~/.pgpass did not.
func WithPassword(password string) Option {
	return func(c *pgconn.Config) { c.Password = password }
}

// Connect opens a read-only session: the server refuses writes with SQLSTATE
// 25006. This is a guardrail against accidents, not a security boundary.
func Connect(ctx context.Context, dsn string, opts ...Option) (*DB, error) {
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	for _, opt := range opts {
		opt(cfg)
	}
	cfg.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.RuntimeParams["application_name"] = "pgterm"

	conn, err := pgconn.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}

	return &DB{conn: conn, label: label(cfg)}, nil
}

// Label names the session for the status bar: user@host:port/db. It never
// contains the password.
func (db *DB) Label() string {
	return db.label
}

func label(cfg *pgconn.Config) string {
	return fmt.Sprintf("%s@%s:%d/%s", cfg.User, cfg.Host, cfg.Port, cfg.Database)
}

func (db *DB) Close(ctx context.Context) error {
	return db.conn.Close(ctx)
}
