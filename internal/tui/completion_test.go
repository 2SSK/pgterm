package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
)

func completionModel(t *testing.T) Model {
	t.Helper()
	m, _ := switchModel(t, &fakeSwitcher{monitor: &fakeMonitor{}})
	m.tab().ed.SetValue("")
	m = applyAll(t, m, m.Init())
	if m.index == nil {
		t.Fatal("the catalog is read at start, on the second session")
	}
	return m
}

func TestCompletion(t *testing.T) {
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }
	m := completionModel(t)
	m = typeKeys(t, m, "iselect * from or")
	if m.comp == nil {
		t.Fatal("typing a word opens the list")
	}
	box, _, _ := m.completionBox()
	if b := ansi.Strip(box); !strings.Contains(b, "orders") || !strings.Contains(b, "order_items") || !strings.Contains(b, "table") {
		t.Errorf("list:\n%s", b)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "order_items") {
		t.Error("the list is drawn")
	}
	m, _ = update(t, m, ctrl('j'))
	if m.comp.sel != 1 || m.focus != paneEditor {
		t.Fatal("ctrl+j moves in the list, not to the results")
	}
	m, _ = update(t, m, ctrl('k'), enter)
	if m.tab().ed.Value() != "select * from orders" || m.comp != nil {
		t.Fatalf("⏎ accepts: %q", m.tab().ed.Value())
	}

	m = typeKeys(t, m, " o where o.")
	if m.comp == nil || m.comp.res.Items[0].Insert != "id" {
		t.Fatal("after alias dot, the table's columns")
	}
	m = typeKeys(t, m, "st")
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	if !strings.HasSuffix(m.tab().ed.Value(), "o.status") {
		t.Fatalf("tab accepts too: %q", m.tab().ed.Value())
	}

	m = typeKeys(t, m, " = ord")
	m, _ = update(t, m, ctrl('e'))
	if m.comp != nil {
		t.Fatal("ctrl+e hides it")
	}
	m = typeKeys(t, m, "e")
	if m.comp != nil {
		t.Error("and it stays hidden for that word")
	}
	m, _ = update(t, m, enter)
	if !strings.HasSuffix(m.tab().ed.Value(), "orde\n") {
		t.Errorf("with the list hidden, ⏎ is a new line: %q", m.tab().ed.Value())
	}
	m = typeKeys(t, m, "lim")
	if m.comp == nil {
		t.Fatal("a new word opens it again")
	}
	m, _ = update(t, m, esc)
	if m.comp != nil || m.tab().ed.Mode().String() != "NORMAL" {
		t.Error("esc closes it and leaves insert mode")
	}
}

func TestCatalogReload(t *testing.T) {
	m := completionModel(t)
	m.index = nil
	cmd := m.catalogChanged("CREATE TABLE", db.TxOpen)
	if cmd != nil {
		t.Fatal("a change inside a transaction is not visible yet")
	}
	m = applyAll(t, m, m.catalogChanged("", db.TxIdle))
	if m.index == nil {
		t.Error("reloaded once the transaction ended")
	}
	if m.catalogChanged("SELECT 1", db.TxIdle) != nil {
		t.Error("no reload without a change")
	}
}
