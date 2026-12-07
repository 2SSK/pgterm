package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
)

func TestConnectionLost(t *testing.T) {
	f := &fakeDB{}
	m := withSQL(f, "update t set x = 1")
	m, cmd := ex(t, m, "rw")
	m = apply(t, m, cmd)
	m, cmd = update(t, m, enter)
	m, _ = update(t, m, done(t, cmd))
	if m.tx != db.TxOpen {
		t.Fatalf("a transaction is open: %c", m.tx)
	}

	// The network drops; the next statement finds out.
	f.tx, f.queryErr = db.TxLost, errors.New("conn closed")
	m, cmd = update(t, m, enter)
	m, _ = update(t, m, done(t, cmd))
	if !strings.Contains(m.message, "Connection lost") || !strings.Contains(m.message, "nothing of it was saved") || !strings.Contains(m.message, "space ee") {
		t.Errorf("message %q", m.message)
	}
	if bar := ansi.Strip(m.accessText()); !strings.Contains(bar, "CONNECTION LOST") || strings.Contains(bar, "TRANSACTION") {
		t.Errorf("bar %q", bar)
	}

	sent := len(f.log)
	m, cmd = ex(t, m, "commit")
	if cmd != nil || len(f.log) != sent || strings.Contains(m.message, "Committed") {
		t.Errorf(":commit sends nothing and never says committed: %q %v", m.message, f.log[sent:])
	}
	m, cmd = update(t, m, enter)
	if cmd != nil || len(f.log) != sent {
		t.Error("running is refused")
	}
	m, cmd = update(t, m, char(' '), char('m'))
	if cmd != nil || len(f.log) != sent {
		t.Error("space m is refused")
	}
	_, cmd = ex(t, m, "qa")
	if cmd == nil {
		t.Fatal(":qa quits: there is nothing left to protect")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error(":qa quits")
	}
}
