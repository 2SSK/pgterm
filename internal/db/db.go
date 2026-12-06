package db

import (
	"context"
	"errors"
	"fmt"
	"net"

	"github.com/jackc/pgx/v5/pgconn"
)

type DB struct {
	conn    *pgconn.PgConn
	label   string
	onClose func() error // e.g. the SSH tunnel under the connection
}

// Result holds one statement's output. Columns is empty for statements that
// return no rows (INSERT, CREATE, ...); Tag is always the server's command tag.
type Result struct {
	Columns []string
	Types   []string // type name per column, e.g. "int4", "jsonb"; the OID when unknown
	Rows    [][][]byte
	Tag     string
	More    bool     // rows past the limit were left behind
	Sources []Source // where each column came from, as the server reports it
}

// Source is a column's origin: a table's oid and the column's number in
// it, or zero for anything computed (an expression, a UNION, a function).
// For a view it is the view, not the table under it.
type Source struct {
	Table  uint32
	Column int16
}

// Option adjusts how Connect connects.
type Option func(*options)

type options struct {
	cfg     *pgconn.Config
	onClose func() error
}

// WithPassword supplies a password the DSN, PGPASSWORD and ~/.pgpass did not.
//
// An empty password changes nothing, so the one libpq's rules found
// (PGPASSWORD, ~/.pgpass) stays: callers pass "" when they have none.
func WithPassword(password string) Option {
	return func(o *options) {
		if password != "" {
			o.cfg.Password = password
		}
	}
}

// WithDialer connects through dial, e.g. an SSH tunnel. Host names are not
// resolved here but passed to dial, so a name only the far side knows works.
func WithDialer(dial func(ctx context.Context, network, addr string) (net.Conn, error)) Option {
	return func(o *options) {
		o.cfg.DialFunc = dial
		o.cfg.LookupFunc = func(_ context.Context, host string) ([]string, error) { return []string{host}, nil }
	}
}

// WithOnClose runs f when the connection is closed, after the session ends.
func WithOnClose(f func() error) Option {
	return func(o *options) { o.onClose = f }
}

// Connect opens a read-only session: the server refuses writes with SQLSTATE
// 25006. This is a guardrail against accidents, not a security boundary.
func Connect(ctx context.Context, dsn string, opts ...Option) (*DB, error) {
	cfg, err := pgconn.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse dsn: %w", err)
	}
	o := options{cfg: cfg}
	for _, opt := range opts {
		opt(&o)
	}
	cfg.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.RuntimeParams["application_name"] = "pgterm"

	conn, err := pgconn.ConnectConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}

	return &DB{conn: conn, label: label(cfg), onClose: o.onClose}, nil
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
	err := db.conn.Close(ctx)
	if db.onClose != nil {
		err = errors.Join(err, db.onClose())
	}
	return err
}
