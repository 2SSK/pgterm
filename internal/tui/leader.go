package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/editor"
)

// leaderKey is a command behind space (the leader) in the editor's normal
// and visual modes: one key, or a group letter and a key, as in a
// which-key setup.
type leaderKey struct {
	keys, what string
	run        func(m *Model, visual bool) tea.Cmd
}

var leaderGroups = map[string]string{"t": "tabs", "f": "find", "e": "explore"}

var leaderKeys = []leaderKey{
	{"w", "save", func(m *Model, visual bool) tea.Cmd {
		if visual {
			return m.startSaveStatement() // the selection, as vim's :'<,'>w
		}
		return m.ctrlS()
	}},
	{"q", "close", func(m *Model, _ bool) tea.Cmd { m.closeTab(false); return nil }},
	{"to", "new tab", func(m *Model, _ bool) tea.Cmd {
		m.openTab(m.cur+1, "")
		m.focus = paneEditor
		return nil
	}},
	{"tb", "new bash tab", func(m *Model, _ bool) tea.Cmd { m.openBashTab(""); return nil }},
	{"tx", "close tab", func(m *Model, _ bool) tea.Cmd { m.closeTab(false); return nil }},
	{"fq", "queries", func(m *Model, _ bool) tea.Cmd { return m.openQueries() }},
	{"fh", "history", func(m *Model, _ bool) tea.Cmd { return m.openHistory() }},
	{"ff", "format", func(m *Model, _ bool) tea.Cmd { m.format(); return nil }},
	{"ee", "connections", func(m *Model, _ bool) tea.Cmd { return m.openConnWindow() }},
	{"r", "runbooks", func(m *Model, _ bool) tea.Cmd { return m.openRunbooks() }},
	{"a", "processes", func(m *Model, _ bool) tea.Cmd { return m.openActivity() }},
	{"m", "read/write", func(m *Model, _ bool) tea.Cmd { return m.setAccess(!m.write) }},
}

// leaderKey takes the next key after space. A full sequence runs its
// command; a group letter waits for the next; anything else, or esc, ends
// it. While it waits, the bottom line lists what can follow.
func (m *Model) leaderKey(k tea.KeyPressMsg) tea.Cmd {
	seq := strings.TrimPrefix(m.leader, " ") + k.String()
	m.leader = ""
	if k.String() == "esc" {
		return nil
	}
	mode := m.tab().ed.Mode()
	visual := mode == editor.Visual || mode == editor.VisualLine
	for _, lk := range leaderKeys {
		if lk.keys == seq {
			if visual && seq != "w" {
				m.tab().ed.Key(tea.KeyPressMsg{Code: tea.KeyEscape})
			}
			return lk.run(m, visual)
		}
	}
	for _, lk := range leaderKeys {
		if strings.HasPrefix(lk.keys, seq) {
			m.leader = seq
			return nil
		}
	}
	m.message = "space " + strings.Join(strings.Split(seq, ""), " ") + " is not a key"
	return nil
}

// whichKey lists, while a leader sequence waits, each next key and what
// it does, or the group it opens.
func (m Model) whichKey() []string {
	at := strings.TrimPrefix(m.leader, " ")
	var parts []string
	seen := map[string]bool{}
	for _, lk := range leaderKeys {
		rest, ok := strings.CutPrefix(lk.keys, at)
		if !ok || rest == "" {
			continue
		}
		next := rest[:1]
		if seen[next] {
			continue
		}
		seen[next] = true
		if len(rest) == 1 {
			parts = append(parts, m.st.header.Render(next)+" "+lk.what)
		} else {
			parts = append(parts, m.st.header.Render(next)+" "+leaderGroups[at+next]+"…")
		}
	}
	return parts
}

// whichKeyBox draws the list in a box above the bottom line, in as many
// columns as the width allows, as Neovim's which-key does.
func (m Model) whichKeyBox() string {
	parts := m.whichKey()
	cell := 0
	for _, p := range parts {
		cell = max(cell, ansi.StringWidth(p))
	}
	cell += 3
	cols := max(1, min(len(parts), (m.width-4)/cell))
	var lines []string
	for i := 0; i < len(parts); i += cols {
		var row strings.Builder
		for j, p := range parts[i:min(i+cols, len(parts))] {
			if j > 0 {
				row.WriteString(strings.Repeat(" ", 3))
			}
			row.WriteString(p + strings.Repeat(" ", cell-3-ansi.StringWidth(p)))
		}
		lines = append(lines, row.String())
	}
	title := strings.TrimSpace("space " + strings.TrimPrefix(m.leader, " "))
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(m.st.theme.Border).
		Padding(0, 1).Render(strings.Join(lines, "\n"))
	// The title goes in the top border, as in the other windows.
	top, rest, _ := strings.Cut(box, "\n")
	label := m.st.header.Render(" " + title + " ")
	if w := ansi.StringWidth(top); w > ansi.StringWidth(label)+3 {
		top = ansi.Truncate(top, 2, "") + label + ansi.TruncateLeft(top, 2+ansi.StringWidth(label), "")
	}
	return top + "\n" + rest
}
