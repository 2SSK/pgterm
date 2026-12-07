package runbook

import (
	"context"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/2SSK/pgterm/internal/db"
)

// cutter forwards TCP to the database until cut, as a network drop would.
type cutter struct {
	mu    sync.Mutex
	conns []net.Conn
}

func (c *cutter) cut() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, x := range c.conns {
		_ = x.Close()
	}
}

func viaCutter(t *testing.T) (*db.DB, *cutter, string) {
	t.Helper()
	dsn := os.Getenv("PGTERM_DSN")
	u, err := url.Parse(dsn)
	if dsn == "" || err != nil || u.Host == "" {
		t.Skip("PGTERM_DSN with a host is not set")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c, target := &cutter{}, u.Host
	t.Cleanup(func() { _ = ln.Close(); c.cut() })
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", target)
			if err != nil {
				_ = in.Close()
				continue
			}
			c.mu.Lock()
			c.conns = append(c.conns, in, out)
			c.mu.Unlock()
			go func() { _, _ = io.Copy(out, in); _ = out.Close() }()
			go func() { _, _ = io.Copy(in, out); _ = in.Close() }()
		}
	}()
	u.Host = ln.Addr().String()
	ctx := context.Background()
	d, err := db.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close(context.Background()) })
	if err := d.SetWrite(ctx, true); err != nil {
		t.Fatal(err)
	}
	res, err := d.Query(ctx, "SELECT current_database()", 0)
	if err != nil {
		t.Fatal(err)
	}
	return d, c, string(res.Rows[0][0])
}

func TestCommitAfterTheConnectionIsLost(t *testing.T) {
	d, c, database := viaCutter(t)
	ctx := context.Background()
	path := write(t, t.TempDir(), "l.sql", "-- runbook: L\n-- database: "+database+"\n-- step: one\nselect 1;\n")
	rb, err := Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Start(ctx, d, rb, Who{}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Step(ctx, 0); err != nil {
		t.Fatal(err)
	}
	c.cut()
	_, _ = d.Query(ctx, "SELECT 1", 0) // the session notices the drop

	err = r.Commit(ctx)
	if err == nil || !strings.Contains(err.Error(), "nothing was saved") || r.Ended != RolledBack {
		t.Fatalf("a drop before COMMIT is certain: rolled back, not unknown: %v %q", err, r.Ended)
	}
	if got := strings.Join(events(t, r.LogPath()), ","); got != "start,step,end" {
		t.Errorf("log: %s (no commit intent: COMMIT was never sent)", got)
	}
}
