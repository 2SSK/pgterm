package db

import (
	"context"

	"github.com/jackc/pgx/v5/pgconn"
)

type DB struct {
	conn *pgconn.PgConn
}

type Result struct {
	Columns []string
	Rows    [][][]byte
}

func Connect(ctx context.Context, dsn string) (*DB, error) {
	conn, err := pgconn.Connect(ctx, dsn)
	if err != nil {
		return nil, err
	}

	return &DB{
		conn: conn,
	}, nil
}

func (db *DB) Close(ctx context.Context) error {
	return db.conn.Close(ctx)
}
