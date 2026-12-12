package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// TestFormLongValueKeepsCursorInside: a value wider than its field scrolls
// inside the box, so the cursor never leaves the window.
func TestFormLongValueKeepsCursorInside(t *testing.T) {
	m, _ := switchModel(t, &fakeSwitcher{})
	m.connStore = &fakeConnStore{}
	m = openWindow(t, m)
	m, _ = update(t, m, tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	if m.win.form == nil {
		t.Fatal("ctrl+n opens the form")
	}

	long := "db-" + strings.Repeat("x", 300) + "-end"
	m = typeKeys(t, m, long)

	box, cx, _ := m.formBox(m.win.form)
	w := lipgloss.Width(strings.Split(box, "\n")[0])
	if cx < 0 || cx >= w-1 {
		t.Fatalf("cursor column %d is outside the %d-wide box", cx, w)
	}
	if !strings.Contains(box, "-end") {
		t.Errorf("the field does not show the end being typed:\n%s", box)
	}
	if got := m.win.form.fields[fName].Value(); got != long {
		t.Errorf("value cut: %d of %d characters", len(got), len(long))
	}
}
