package tui

import (
	"testing"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

func TestWordDelete(t *testing.T) {
	back := tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModAlt}
	fwd := tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt}
	for _, tc := range []struct {
		name, value string
		pos         int
		key         tea.KeyPressMsg
		want        string
		wantPos     int
	}{
		{"a URL loses its last part, not the whole line", "postgres://me:wrongpw@db", -1, back, "postgres://me:wrongpw@", 22},
		{"the separator before a word goes with it", "postgres://me:wrongpw@", -1, back, "postgres://me:", 14},
		{"words break at spaces too", "select id from t", -1, back, "select id from ", 15},
		{"from the middle", "postgres://me:wrongpw@db", 21, back, "postgres://me:@db", 14},
		{"at the start nothing happens", "abc", 0, back, "abc", 0},
		{"alt+d deletes the next word", "postgres://me:wrongpw@db", 14, fwd, "postgres://me:@db", 14},
		{"non-ASCII letters are word characters", "café:été", -1, back, "café:", 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ti := textinput.New()
			ti.Focus()
			ti.SetValue(tc.value)
			if tc.pos >= 0 {
				ti.SetCursor(tc.pos)
			}
			updateInput(&ti, tc.key)
			if ti.Value() != tc.want || ti.Position() != tc.wantPos {
				t.Errorf("got %q at %d, want %q at %d", ti.Value(), ti.Position(), tc.want, tc.wantPos)
			}
		})
	}

	t.Run("a hidden password loses a word too", func(t *testing.T) {
		ti := textinput.New()
		ti.Focus()
		ti.EchoMode = textinput.EchoPassword
		ti.SetValue("pass word")
		updateInput(&ti, back)
		if ti.Value() != "pass " || ti.EchoMode != textinput.EchoPassword {
			t.Errorf("got %q", ti.Value())
		}
	})
}

func TestFormHostWordDelete(t *testing.T) {
	m, _ := switchModel(t, &fakeSwitcher{})
	m.connStore = &fakeConnStore{}
	m = openWindow(t, m)
	m, _ = update(t, m, tea.KeyPressMsg{Code: 'n', Mod: tea.ModCtrl})
	for m.win.form.current().field != fHost {
		m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	}
	m = typeKeys(t, m, "postgres://me:wrongpw@db")
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModAlt})
	m, _ = update(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModAlt})
	if got := m.win.form.value(fHost); got != "postgres://me:" {
		t.Errorf("two alt+backspace take db, then wrongpw@: %q", got)
	}
}
