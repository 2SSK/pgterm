package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/edit"
)

// TestHints: the hint line names the keys a user needs next, so editing a
// cell, reaching the results and ending a transaction never need the docs.
func TestHints(t *testing.T) {
	f := &fakeDB{result: db.Result{Columns: []string{"id"}, Types: []string{"int4"}, Rows: [][][]byte{{[]byte("1")}}}}
	m := withSQL(f, "select 1")

	if h := m.hint(); !strings.Contains(h, "ctrl+j results") {
		t.Errorf("normal mode names ctrl+j: %q", h)
	}

	m, cmd := update(t, m, ctrlR)
	m, _ = update(t, m, done(t, cmd))
	m, _ = update(t, m, ctrlJ)
	if h := m.hint(); !strings.Contains(h, "c edit") {
		t.Errorf("the results name c: %q", h)
	}
	if foot := ansi.Strip(m.View().Content); !strings.Contains(foot, "c edit") {
		t.Errorf("the grid footer names c:\n%s", foot)
	}

	m, _ = update(t, m, enter)
	if box := ansi.Strip(m.View().Content); !strings.Contains(box, "c edit") {
		t.Errorf("the open cell names c:\n%s", box)
	}

	t.Run("a transaction names its end", func(t *testing.T) {
		m := withSQL(f, "select 1")
		m.tx = db.TxOpen
		if h := m.hint(); !strings.Contains(h, ":commit") || !strings.Contains(h, ":rollback") {
			t.Errorf("open: %q", h)
		}
		m.tx = db.TxFailed
		if h := m.hint(); !strings.Contains(h, ":rollback") || strings.Contains(h, ":commit") {
			t.Errorf("failed: %q", h)
		}
	})

	t.Run("the edits tab explains itself", func(t *testing.T) {
		m := withSQL(f, edit.ExpectOneRow+"\nUPDATE t SET a = 1 WHERE id = 1;")
		m.tab().name = editTab
		if h := m.hint(); !strings.Contains(h, "⏎ runs this UPDATE") || !strings.Contains(h, ":rw") {
			t.Errorf("READ: %q", h)
		}
		m.write = true
		if h := m.hint(); !strings.Contains(h, "⏎ runs this UPDATE") || !strings.Contains(h, ":commit") {
			t.Errorf("WRITE: %q", h)
		}
	})
}

// TestEditFromOpenCell: c in the open cell edits it, as in the sheet.
func TestEditFromOpenCell(t *testing.T) {
	f := &fakeDB{result: db.Result{Columns: []string{"id", "status"}, Types: []string{"int4", "text"},
		Sources: []db.Source{{Table: 100, Column: 1}, {Table: 100, Column: 2}},
		Rows:    [][][]byte{{[]byte("7"), []byte("paid")}}}}
	m := withSQL(f, "select id, status from orders")
	m, cmd := update(t, m, ctrlR)
	m, _ = update(t, m, done(t, cmd))
	m, _ = update(t, m, ctrlJ, char('l'), enter)
	m, cmd = update(t, m, char('c'))
	m = apply(t, m, cmd)
	if m.cellOpen || m.cedit == nil {
		t.Fatalf("c closes the cell and edits it: open=%v %q", m.cellOpen, m.message)
	}
}
