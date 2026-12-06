package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
)

// runbookStep runs a command and feeds back the runbookMsg it produced.
func runbookStep(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		t.Fatal("want a command")
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			if c == nil {
				continue
			}
			if got, ok := c().(runbookMsg); ok {
				m, _ = update(t, m, got)
				return m
			}
		}
		t.Fatal("no runbookMsg in the batch")
	}
	m, _ = update(t, m, msg)
	return m
}

func runbookModel(t *testing.T) (Model, *fakeDB) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fix.sql"), []byte(`-- runbook: Fix statuses
-- database: app

-- step: mark shipped
update orders set status = 'shipped' where id = 7;

-- step: check
select status from orders where id = 7;
`), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeDB{result: db.Result{Columns: []string{"db", "user"}, Rows: [][][]byte{{[]byte("app"), []byte("me")}}, Tag: "SELECT 1"}}
	m := New(f, Options{Label: "x", Runbooks: dir, RunbookLogs: filepath.Join(t.TempDir(), "logs")})
	m, _ = update(t, m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m.tab().ed.SetValue("select 1")
	return m, f
}

func TestRunbook(t *testing.T) {
	m, f := runbookModel(t)
	m, _ = update(t, m, char(' '), char('r'))
	if !m.rbwin.open || !strings.Contains(ansi.Strip(m.listBox(m.rbwin, "")), "Fix statuses") {
		t.Fatal("space r lists the runbooks by name")
	}
	m, cmd := update(t, m, enter)
	if cmd != nil || !strings.Contains(m.rbwin.err, ":rw") || len(f.log) != 0 {
		t.Fatalf("READ refuses before anything is sent: %q %v", m.rbwin.err, f.log)
	}
	m, _ = update(t, m, esc)
	m, cmd = ex(t, m, "rw")
	m = apply(t, m, cmd)

	m, _ = update(t, m, char(' '), char('r'))
	m, cmd = update(t, m, enter)
	m = runbookStep(t, m, cmd)
	if m.rb == nil || m.tx != db.TxOpen || strings.Join(f.log, ",") != "SetWrite(true),Query,Begin" {
		t.Fatalf("started: rb=%v tx=%c log=%v message=%q", m.rb != nil, m.tx, f.log, m.message)
	}
	pane := ansi.Strip(m.View().Content)
	if !strings.Contains(pane, "Runbook · Fix statuses") || !strings.Contains(pane, "▶ 1  mark shipped") || !strings.Contains(pane, "update orders set status") {
		t.Errorf("the steps replace the editor, the next one's SQL under them:\n%s", pane)
	}

	before := m.tab().ed.Value()
	m, _ = update(t, m, char('i'), char('x'), char(':'))
	if m.tab().ed.Value() != before || m.cmdActive {
		t.Error("nothing else can run inside the runbook's transaction: no typing, no : line")
	}
	m, _ = update(t, m, char('C'))
	if !strings.Contains(m.message, "Only 0 of 2 steps done") {
		t.Errorf("C before the end: %q", m.message)
	}

	for range 2 {
		m, cmd = update(t, m, char('n'))
		m = runbookStep(t, m, cmd)
	}
	if m.rb.run.Next() != 2 || !strings.Contains(f.batch, "select status from orders") || !strings.Contains(m.message, "✓ check") {
		t.Fatalf("two steps ran: next=%d batch=%q message=%q", m.rb.run.Next(), f.batch, m.message)
	}
	m, cmd = update(t, m, char('u'))
	m = runbookStep(t, m, cmd)
	if m.rb.run.Next() != 1 || !strings.Contains(f.batch, "ROLLBACK TO SAVEPOINT s2") {
		t.Fatalf("u undoes the last step: %d %q", m.rb.run.Next(), f.batch)
	}
	if len(m.tab().result.Rows) != 0 || !strings.Contains(m.tab().result.Tag, "undone") {
		t.Errorf("the undone step's rows are not shown as if they stood: %+v", m.tab().result)
	}
	m, cmd = update(t, m, char('n'))
	m = runbookStep(t, m, cmd)

	m, _ = update(t, m, char('C'))
	if m.rb.confirm != "commit" || !strings.Contains(ansi.Strip(m.View().Content), "Type commit and ⏎") {
		t.Fatal("C asks for the word commit")
	}
	m = typeKeys(t, m, "yes")
	m, cmd = update(t, m, enter)
	if cmd != nil || !strings.Contains(m.message, "Type commit") {
		t.Fatalf("anything but commit is refused: %q", m.message)
	}
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModAlt})
	m = typeKeys(t, m, "commit")
	m, cmd = update(t, m, enter)
	m = runbookStep(t, m, cmd)
	if m.rb != nil || m.tx != db.TxIdle || !strings.HasPrefix(m.message, "Committed. Log: ") || f.log[len(f.log)-1] != "Commit" {
		t.Errorf("committed: rb=%v tx=%c message=%q log=%v", m.rb != nil, m.tx, m.message, f.log)
	}
}

func TestRunbookAbort(t *testing.T) {
	m, f := runbookModel(t)
	m.write = true
	m, _ = update(t, m, char(' '), char('r'))
	m, cmd := update(t, m, enter)
	m = runbookStep(t, m, cmd)
	m, cmd = update(t, m, char('n'))
	m = runbookStep(t, m, cmd)

	m, _ = update(t, m, char('A'))
	if !strings.Contains(m.message, "y/n") {
		t.Fatalf("A asks: %q", m.message)
	}
	m, _ = update(t, m, char('n'))
	if m.rb == nil || m.rb.confirm != "" {
		t.Fatal("n keeps the run")
	}
	m, _ = update(t, m, char('q'))
	m, cmd = update(t, m, char('y'))
	m = runbookStep(t, m, cmd)
	if m.rb != nil || m.tx != db.TxIdle || !strings.Contains(m.message, "Nothing was saved") || f.log[len(f.log)-1] != "Rollback" {
		t.Errorf("aborted: %q %v", m.message, f.log)
	}
	if len(m.tab().result.Rows) != 0 || !strings.Contains(m.tab().result.Tag, "rolled back") {
		t.Errorf("rows read inside the aborted run are not left on screen: %+v", m.tab().result)
	}

	t.Run("an open transaction refuses a start", func(t *testing.T) {
		m, _ := runbookModel(t)
		m.write, m.tx = true, db.TxOpen
		m, _ = update(t, m, char(' '), char('r'))
		m, cmd := update(t, m, enter)
		if cmd != nil || !strings.Contains(m.rbwin.err, ":commit or :rollback") {
			t.Errorf("%q", m.rbwin.err)
		}
	})
}
