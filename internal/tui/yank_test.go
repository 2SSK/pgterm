package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/editor"
)

// clipboardIn runs cmd, a batch included, and returns what it sends to the
// terminal clipboard; "" when nothing.
func clipboardIn(cmd tea.Cmd) string {
	if cmd == nil {
		return ""
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			if s := clipboardIn(c); s != "" {
				return s
			}
		}
		return ""
	default:
		if s := fmt.Sprint(msg); strings.Contains(fmt.Sprintf("%T", msg), "Clipboard") {
			return s
		}
		return ""
	}
}

// TestYankToClipboard: a yank in the editor also goes to the terminal
// clipboard, so a query can be pasted outside pgterm; a delete does not.
func TestYankToClipboard(t *testing.T) {
	m := withSQL(&fakeDB{}, "select id\nfrom orders;")

	m, cmd := update(t, m, char('y'), char('y'))
	if got := clipboardIn(cmd); got != "select id\n" {
		t.Errorf("yy sent %q", got)
	}

	m, cmd = update(t, m, char('y'), char('j'))
	if got := clipboardIn(cmd); got != "select id\nfrom orders;\n" {
		t.Errorf("yj sent %q", got)
	}

	m, cmd = update(t, m, char('V'), char('j'), char('y'))
	if got := clipboardIn(cmd); got != "select id\nfrom orders;\n" {
		t.Errorf("visual y sent %q", got)
	}

	_, cmd = update(t, m, char('d'), char('d'))
	if got := clipboardIn(cmd); got != "" {
		t.Errorf("dd must not touch the clipboard: %q", got)
	}
}

// TestEditorScrollAndComment: ctrl+e/ctrl+y and gcc reach the editor.
func TestEditorScrollAndComment(t *testing.T) {
	var lines []string
	for i := range 60 {
		lines = append(lines, fmt.Sprintf("select %02d;", i))
	}
	m := withSQL(&fakeDB{}, strings.Join(lines, "\n"))
	ctrl := func(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }

	view := func(m Model) string { return ansi.Strip(m.tab().ed.View(editor.Highlight{})) }
	if !strings.Contains(view(m), "select 00;") {
		t.Fatal("the first line is not on screen at the start")
	}
	m, _ = update(t, m, char('3'), ctrl('e'))
	if v := view(m); strings.Contains(v, "select 00;") || !strings.Contains(v, "select 03;") {
		t.Errorf("3 ctrl+e did not scroll three lines:\n%s", v)
	}
	m, _ = update(t, m, ctrl('y'))
	if v := view(m); !strings.Contains(v, "select 02;") {
		t.Errorf("ctrl+y did not scroll back:\n%s", v)
	}

	m, _ = update(t, m, char('g'), char('c'), char('c'))
	if !strings.Contains(m.tab().ed.Value(), "-- select ") {
		t.Errorf("gcc did not comment the line:\n%s", m.tab().ed.Value())
	}
}
