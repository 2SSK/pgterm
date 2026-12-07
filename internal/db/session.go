package db

import (
	"context"
	"fmt"
)

// TxStatus is the server's transaction state after the last statement.
type TxStatus byte

const (
	TxIdle   TxStatus = 'I' // no transaction open
	TxOpen   TxStatus = 'T' // inside a transaction
	TxFailed TxStatus = 'E' // inside a failed transaction: only ROLLBACK works
	TxLost   TxStatus = 'X' // the connection is gone; the server rolled back any transaction
)

// TxStatus reads the state the server reported with its last ReadyForQuery,
// or TxLost once the connection has closed: the last report would be stale,
// and the server ends a session's transaction with a ROLLBACK when the
// session goes. Call it only between statements, from the goroutine that
// ran them.
func (db *DB) TxStatus() TxStatus {
	if db.conn.IsClosed() {
		return TxLost
	}
	return TxStatus(db.conn.TxStatus())
}

// Cancel asks the server to cancel the statement running on this session.
// It uses a separate connection, so it is safe while a query runs; the query
// then fails with SQLSTATE 57014 and the session stays usable.
func (db *DB) Cancel(ctx context.Context) error {
	if err := db.conn.CancelRequest(ctx); err != nil {
		return fmt.Errorf("cancel: %w", err)
	}
	return nil
}

// SetWrite switches the session's default between read-only and read-write.
// It is a guardrail, not a security boundary: SQL can switch it back.
func (db *DB) SetWrite(ctx context.Context, write bool) error {
	sql := "SET default_transaction_read_only = on"
	if write {
		sql = "SET default_transaction_read_only = off"
	}
	_, err := db.Query(ctx, sql, 0)
	return err
}

// Begin, Commit and Rollback control the session's transaction.
func (db *DB) Begin(ctx context.Context) error {
	_, err := db.Query(ctx, "BEGIN", 0)
	return err
}

// Commit returns the command tag: ROLLBACK when the server rolled a failed
// transaction back instead.
func (db *DB) Commit(ctx context.Context) (string, error) {
	res, err := db.Query(ctx, "COMMIT", 0)
	return res.Tag, err
}

func (db *DB) Rollback(ctx context.Context) error {
	_, err := db.Query(ctx, "ROLLBACK", 0)
	return err
}

// DatabaseInfo describes one database on the server, for the connections
// window.
type DatabaseInfo struct {
	Name      string
	Owner     string
	Size      string // "" when the user may not connect to it
	Encoding  string
	Template  bool
	AllowConn bool // false for template0: the server refuses connections
}

// Databases lists every database on the server, templates included.
func (db *DB) Databases(ctx context.Context) ([]DatabaseInfo, error) {
	res, err := db.Query(ctx, `SELECT d.datname, pg_get_userbyid(d.datdba),
       CASE WHEN d.datallowconn AND has_database_privilege(d.oid, 'CONNECT')
            THEN pg_size_pretty(pg_database_size(d.oid)) ELSE '' END,
       pg_encoding_to_char(d.encoding), d.datistemplate, d.datallowconn
  FROM pg_database d
 ORDER BY d.datistemplate, d.datname`, 0)
	if err != nil {
		return nil, err
	}
	out := make([]DatabaseInfo, len(res.Rows))
	for i, r := range res.Rows {
		out[i] = DatabaseInfo{
			Name: string(r[0]), Owner: string(r[1]), Size: string(r[2]), Encoding: string(r[3]),
			Template: string(r[4]) == "t", AllowConn: string(r[5]) == "t",
		}
	}
	return out, nil
}
