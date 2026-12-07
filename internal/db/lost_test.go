package db

import (
	"context"
	"io"
	"net"
	"net/url"
	"sync"
	"testing"
)

// proxy forwards TCP to the database until cut, as a network drop would.
type proxy struct {
	ln    net.Listener
	mu    sync.Mutex
	conns []net.Conn
}

func startProxy(t *testing.T, target string) *proxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := &proxy{ln: ln}
	t.Cleanup(func() { _ = ln.Close(); p.cut() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s, err := net.Dial("tcp", target)
			if err != nil {
				_ = c.Close()
				continue
			}
			p.mu.Lock()
			p.conns = append(p.conns, c, s)
			p.mu.Unlock()
			go func() { _, _ = io.Copy(s, c); _ = s.Close() }()
			go func() { _, _ = io.Copy(c, s); _ = c.Close() }()
		}
	}()
	return p
}

func (p *proxy) cut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.conns {
		_ = c.Close()
	}
	p.conns = nil
}

// viaProxy connects to PGTERM_DSN through a proxy that can be cut.
func viaProxy(t *testing.T) (*DB, *proxy) {
	t.Helper()
	dsn := requireDSN(t)
	u, err := url.Parse(dsn)
	if err != nil || u.Host == "" {
		t.Skip("PGTERM_DSN is not a URL with a host")
	}
	p := startProxy(t, u.Host)
	u.Host = p.ln.Addr().String()
	conn, err := Connect(context.Background(), u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn, p
}

func TestConnectionLost(t *testing.T) {
	ctx := context.Background()
	conn, p := viaProxy(t)
	if err := conn.SetWrite(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := conn.Begin(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Query(ctx, "SELECT 1", 0); err != nil || conn.TxStatus() != TxOpen {
		t.Fatalf("in a transaction: %v %c", err, conn.TxStatus())
	}
	p.cut()

	if _, err := conn.Query(ctx, "SELECT 2", 0); err == nil {
		t.Fatal("a statement on a cut connection fails")
	}
	if got := conn.TxStatus(); got != TxLost {
		t.Errorf("after the drop the session reports %c, want lost", got)
	}
	tag, err := conn.Commit(ctx)
	if err == nil || tag == "COMMIT" {
		t.Errorf("a commit on a lost connection must fail, never say COMMIT: %q %v", tag, err)
	}
}
