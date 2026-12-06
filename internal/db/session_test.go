package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func connect(t *testing.T) *DB {
	t.Helper()
	dsn := requireDSN(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn
}

func code(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func TestCancel(t *testing.T) {
	conn := connect(t)
	ctx := context.Background()

	done := make(chan error, 1)
	go func() {
		_, err := conn.Query(ctx, "SELECT pg_sleep(10)", 0)
		done <- err
	}()
	time.Sleep(200 * time.Millisecond)
	if err := conn.Cancel(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if code(err) != "57014" {
			t.Fatalf("want 57014 query_canceled, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not stop the query")
	}
	if _, err := conn.Query(ctx, "SELECT 1", 0); err != nil {
		t.Errorf("session unusable after cancel: %v", err)
	}
}

func TestWriteModeAndTransactions(t *testing.T) {
	conn := connect(t)
	ctx := context.Background()

	if conn.TxStatus() != TxIdle {
		t.Fatalf("new session status = %c", conn.TxStatus())
	}
	if err := conn.SetWrite(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := conn.Begin(ctx); err != nil {
		t.Fatal(err)
	}
	if conn.TxStatus() != TxOpen {
		t.Fatalf("after BEGIN status = %c", conn.TxStatus())
	}
	if _, err := conn.Query(ctx, "CREATE TEMP TABLE pgterm_tx (a int)", 0); err != nil {
		t.Fatalf("write mode must allow writes: %v", err)
	}
	if err := conn.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Query(ctx, "SELECT * FROM pgterm_tx", 0); code(err) != "42P01" {
		t.Errorf("rollback must undo the CREATE, got %v", err)
	}

	t.Run("a failed transaction commits as ROLLBACK", func(t *testing.T) {
		if err := conn.Begin(ctx); err != nil {
			t.Fatal(err)
		}
		_, _ = conn.Query(ctx, "SELECT * FROM pgterm_missing", 0)
		if conn.TxStatus() != TxFailed {
			t.Fatalf("status = %c, want E", conn.TxStatus())
		}
		tag, err := conn.Commit(ctx)
		if err != nil || tag != "ROLLBACK" {
			t.Errorf("Commit = %q, %v; want ROLLBACK", tag, err)
		}
		if conn.TxStatus() != TxIdle {
			t.Errorf("status after = %c", conn.TxStatus())
		}
	})

	if err := conn.SetWrite(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Query(ctx, "CREATE TEMP TABLE pgterm_ro (a int)", 0); code(err) != "25006" {
		t.Errorf("back in read mode, want 25006, got %v", err)
	}
}

func TestDatabases(t *testing.T) {
	conn := connect(t)
	dbs, err := conn.Databases(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]DatabaseInfo{}
	for _, d := range dbs {
		byName[d.Name] = d
	}
	if d := byName["template0"]; !d.Template || d.AllowConn || d.Size != "" {
		t.Errorf("template0 = %+v: a template that refuses connections", d)
	}
	if d := byName["template1"]; !d.Template || !d.AllowConn {
		t.Errorf("template1 = %+v: a template you may connect to", d)
	}
	if d := byName["postgres"]; d.Template || d.Size == "" || d.Owner == "" {
		t.Errorf("postgres = %+v", d)
	}
	if dbs[len(dbs)-1].Name != "template1" {
		t.Errorf("templates come last: %v", dbs)
	}
}
