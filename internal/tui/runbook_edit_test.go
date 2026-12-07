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

func TestEditRunbook(t *testing.T) {
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
	m, f := runbookModel(t)
	path := filepath.Join(m.rbDir, "fix.sql")
	m.write = true

	m, _ = update(t, m, char(' '), char('r'))
	if !strings.Contains(ansi.Strip(m.listBox(m.rbwin, "")), "ctrl+e edit") {
		t.Error("the window names its keys")
	}
	m, _ = update(t, m, ctrl('e'))
	if m.rbwin.open || m.tab().runbook != path || m.tab().name != "Fix statuses" || m.tab().dirty() {
		t.Fatalf("ctrl+e opens the file in a tab: open=%v link=%q name=%q", m.rbwin.open, m.tab().runbook, m.tab().name)
	}
	if !strings.HasPrefix(m.tab().ed.Value(), "-- runbook: Fix statuses") {
		t.Fatalf("value %q", m.tab().ed.Value())
	}
	tabs := len(m.tabs)
	m, _ = update(t, m, char(' '), char('r'), ctrl('e'))
	if len(m.tabs) != tabs {
		t.Error("editing it again goes to its tab")
	}

	// An edit: append a step.
	m, _ = update(t, m, char('G'))
	m = typeKeys(t, m, "o\n-- step: again\nselect 2;")
	m, _ = update(t, m, esc)
	if !m.tab().dirty() {
		t.Fatal("an edit shows the dot")
	}
	m, _ = update(t, m, char(' '), char('r'), enter)
	if m.rb != nil || !strings.Contains(m.rbwin.err, "unsaved changes") {
		t.Fatalf("an unsaved runbook does not start: %q", m.rbwin.err)
	}
	m, _ = update(t, m, esc)
	m, cmd := update(t, m, char(' '), char('w'))
	m = apply(t, m, cmd)
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "-- step: again") || m.tab().dirty() {
		t.Fatalf("space w writes the file: %q", data)
	}
	if !strings.Contains(m.message, "3 steps, ready to run") {
		t.Errorf("saving checks it: %q", m.message)
	}

	// A broken one still saves, and says why it would not run.
	m, _ = update(t, m, char('G'))
	m = typeKeys(t, m, "obegin;")
	m, _ = update(t, m, esc)
	m, cmd = ex(t, m, "w")
	m = apply(t, m, cmd)
	if !strings.Contains(m.message, "not runnable yet") || !strings.Contains(m.message, "BEGIN") {
		t.Errorf("message %q", m.message)
	}
	m, cmd = ex(t, m, "w other")
	if cmd != nil || !strings.Contains(m.message, "runbook") {
		t.Errorf(":w name on a runbook tab: %q", m.message)
	}

	t.Run("its link is kept with the tabs", func(t *testing.T) {
		ws := m.Workspace()
		n := New(f, Options{Label: "x", Runbooks: m.rbDir, Workspace: ws})
		var linked *tab
		for i := range n.tabs {
			if n.tabs[i].runbook == path {
				linked = &n.tabs[i]
			}
		}
		if linked == nil || linked.dirty() {
			t.Fatalf("restored: %+v", ws.Tabs)
		}
	})

	t.Run("ctrl+x deletes the file after y", func(t *testing.T) {
		m, _ := update(t, m, char(' '), char('r'), ctrl('x'))
		if !strings.Contains(ansi.Strip(m.listBox(m.rbwin, "Delete "+filepath.Base(m.rbwin.deleting)+"?")), "y deletes") {
			t.Fatal("asks")
		}
		m, _ = update(t, m, char('y'))
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("deleted")
		}
		if m.tab().runbook != "" || !m.tab().dirty() {
			t.Error("its tab keeps the text and shows the dot")
		}
	})
}

func TestNewRunbook(t *testing.T) {
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
	m, f := runbookModel(t)
	f.result = db.Result{Columns: []string{"current_database"}, Rows: [][][]byte{{[]byte("app")}}}
	m, _ = update(t, m, char(' '), char('r'), ctrl('n'))
	if !m.cmdActive || m.cmdline.Value() != "runbook " {
		t.Fatalf("ctrl+n asks a name: %q", m.cmdline.Value())
	}
	m = typeKeys(t, m, "Backfill codes")
	m, cmd := update(t, m, enter)
	m = applyAll(t, m, cmd)
	path := filepath.Join(m.rbDir, "backfill-codes.sql")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), "-- runbook: Backfill codes\n-- database: app\n") || !strings.Contains(string(data), "-- step: ") {
		t.Errorf("template:\n%s", data)
	}
	if m.tab().runbook != path || m.tab().name != "Backfill codes" {
		t.Errorf("it opens in a tab: %+v", m.tab().runbook)
	}
	m, cmd = ex(t, m, "runbook Backfill codes")
	m = applyAll(t, m, cmd)
	if !strings.Contains(m.message, "exists") {
		t.Errorf("never replaces a file: %q", m.message)
	}
}
