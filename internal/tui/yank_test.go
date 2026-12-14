package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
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
