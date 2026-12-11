package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/2SSK/pgterm/internal/theme"
)

// TestThemeMsgRecolours: a new theme (the desktop's, on SIGUSR1) recolours the
// open screen, the editors of tabs already open included.
func TestThemeMsgRecolours(t *testing.T) {
	m, _ := update(t, New(&fakeDB{}, Options{Label: "x"}), tea.WindowSizeMsg{Width: 80, Height: 20})
	m.tabs[m.cur].ed.SetValue("select 1")
	before := m.View().Content
	const keyword = "38;2;17;34;51" // #112233 as a true-colour foreground
	if strings.Contains(before, keyword) {
		t.Fatal("the test colour is already on screen")
	}

	th := theme.TokyoNight()
	th.Keyword = lipgloss.Color("#112233")
	m, _ = update(t, m, ThemeMsg{Theme: th})

	if m.st.theme.Keyword != th.Keyword {
		t.Errorf("styles keep keyword %v, want %v", m.st.theme.Keyword, th.Keyword)
	}
	if !strings.Contains(m.View().Content, keyword) {
		t.Error("the open tab's SQL keyword isn't drawn in the new colour")
	}
	if m.st.nullText != "NULL" {
		t.Errorf("null text %q: a theme change must keep the other settings", m.st.nullText)
	}
}
