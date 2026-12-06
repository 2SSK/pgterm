package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestActivity(t *testing.T) {
	ctx := context.Background()
	watcher, busy := connect(t), connect(t)

	// busy runs a long query in the background.
	done := make(chan error, 1)
	go func() {
		_, err := busy.Query(ctx, "SELECT pg_sleep(30)", 0)
		done <- err
	}()

	var found Backend
	deadline := time.Now().Add(5 * time.Second)
	for found.PID == 0 && time.Now().Before(deadline) {
		list, err := watcher.Activity(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range list {
			if b.PID == watcher.PID() {
				t.Fatal("the watching session lists itself")
			}
			if b.PID == busy.PID() && b.State == "active" {
				found = b
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if found.PID == 0 {
		t.Fatal("the running query is not listed")
	}
	if found.Query != "SELECT pg_sleep(30)" || found.Application != "pgterm" || found.User == "" || found.Database == "" || found.Type != "client backend" {
		t.Errorf("backend = %+v", found)
	}
	list, _ := watcher.Activity(ctx)
	server := false
	for _, b := range list {
		server = server || b.Type == "checkpointer"
	}
	if !server {
		t.Error("the server's own processes are listed too")
	}

	ok, err := watcher.CancelBackend(ctx, busy.PID())
	if err != nil || !ok {
		t.Fatalf("cancel: %v %v", ok, err)
	}
	select {
	case err := <-done:
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "57014" {
			t.Errorf("the query ends cancelled: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not stop the query")
	}
	if _, err := busy.Query(ctx, "SELECT 1", 0); err != nil {
		t.Errorf("a cancelled session stays usable: %v", err)
	}

	ok, err = watcher.TerminateBackend(ctx, busy.PID())
	if err != nil || !ok {
		t.Fatalf("terminate: %v %v", ok, err)
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := busy.Query(ctx, "SELECT 1", 0); err == nil {
		t.Error("a terminated session is gone")
	}
	if ok, _ := watcher.CancelBackend(ctx, 999999); ok {
		t.Error("no such session: false")
	}
}
