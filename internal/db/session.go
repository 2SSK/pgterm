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
)

// TxStatus reads the state the server reported with its last ReadyForQuery.
// Call it only between statements, from the goroutine that ran them.
func (db *DB) TxStatus() TxStatus {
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
	_, err := db.Query(ctx, sql)
	return err
}

// Begin, Commit and Rollback control the session's transaction.
func (db *DB) Begin(ctx context.Context) error {
	_, err := db.Query(ctx, "BEGIN")
	return err
}

// Commit returns the command tag: ROLLBACK when the server rolled a failed
// transaction back instead.
func (db *DB) Commit(ctx context.Context) (string, error) {
	res, err := db.Query(ctx, "COMMIT")
	return res.Tag, err
}

func (db *DB) Rollback(ctx context.Context) error {
	_, err := db.Query(ctx, "ROLLBACK")
	return err
}
