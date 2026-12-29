package tui

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/complete"
	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/editor"
)

// completion is the suggestion list open at the cursor in insert mode.
type completion struct {
	res complete.Result
	sel int
}

// catalogMsg brings a catalog read for one session.
type catalogMsg struct {
	cat db.Catalog
	err error
	of  database // the session it describes; a late one for an old session is dropped
}

const completionRows = 8

// loadCatalog reads the catalog on a second session, as the live queries
// window does, so it never runs inside the user's transaction or waits
// behind their query.
func (m *Model) loadCatalog() tea.Cmd {
	if m.sw == nil {
		return nil
	}
	sw, of := m.sw, m.db
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		mon, err := sw.Monitor(ctx)
		if err != nil {
			return catalogMsg{err: err, of: of}
		}
		defer func() { _ = mon.Close(context.Background()) }()
		cat, err := mon.Catalog(ctx)
		return catalogMsg{cat: cat, err: err, of: of}
	}
}

func (m *Model) catalogLoaded(msg catalogMsg) {
	if msg.of != m.db {
		return
	}
	if msg.err != nil {
		m.index = nil
		m.message = m.st.dim.Render("Completion is off: the catalog was not read: " + msg.err.Error())
		return
	}
	m.index = complete.New(msg.cat)
}

// ddl reports a command tag that changes the catalog.
func ddl(tag string) bool {
	for _, w := range []string{"CREATE", "ALTER", "DROP", "COMMENT", "GRANT", "REVOKE"} {
		if strings.HasPrefix(tag, w) {
			return true
		}
	}
	return false
}

// catalogChanged notes a statement's tag and reloads the catalog once the
// change is visible to other sessions: at once outside a transaction, at
// its end inside one.
func (m *Model) catalogChanged(tag string, tx db.TxStatus) tea.Cmd {
	if ddl(tag) {
		m.ddlPending = true
	}
	if m.ddlPending && tx == db.TxIdle {
		m.ddlPending = false
		return m.loadCatalog()
	}
	return nil
}

// completionKey handles the list's keys, as blink.cmp does: ctrl+j/ctrl+k
// (also ↓ ↑, ctrl+n/ctrl+p) move, ⏎ or tab accepts, ctrl+e hides. Other keys
// reach the editor.
func (m *Model) completionKey(k tea.KeyPressMsg) (tea.Cmd, bool) {
	c := m.comp
	n := len(c.res.Items)
	switch k.String() {
	case "ctrl+j", "down", "ctrl+n":
		c.sel = (c.sel + 1) % n
	case "ctrl+k", "up", "ctrl+p":
		c.sel = (c.sel + n - 1) % n
	case "enter", "tab":
		m.tab().ed.CompleteWord(c.res.Start, c.res.Items[c.sel].Insert)
		m.comp = nil
	case "ctrl+e":
		m.comp, m.compHidden = nil, c.res.Start
	default:
		return nil, false
	}
	return nil, true
}

// suggest opens, updates or closes the list after a key in insert mode. It
// opens on a typed word or after a dot; ctrl+space opens it on nothing.
func (m *Model) suggest(k tea.KeyPressMsg) {
	t := m.tab()
	if m.index == nil || m.focus != paneEditor || t.ed.Mode() != editor.Insert || t.bash() {
		m.comp = nil
		return
	}
	forced := k.String() == "ctrl+space"
	if !forced && k.Text == "" && k.String() != "backspace" {
		m.comp = nil // a movement or other key closes it
		return
	}
	src, at := t.ed.Value(), t.ed.Offset()
	res := m.index.Complete(src, at)
	prefix := src[res.Start:at]
	afterDot := res.Start > 0 && src[res.Start-1] == '.'
	switch {
	case len(res.Items) == 0,
		prefix == "" && !afterDot && !forced,
		m.compHidden == res.Start && !forced,
		len(res.Items) == 1 && strings.EqualFold(res.Items[0].Insert, prefix):
		m.comp = nil
		return
	}
	if m.compHidden != res.Start {
		m.compHidden = -1
	}
	sel := 0
	if m.comp != nil && m.comp.res.Start == res.Start {
		sel = min(m.comp.sel, len(res.Items)-1)
	}
	m.comp = &completion{res: res, sel: sel}
}

// completionBox draws the list and where it goes: under the word, or above
// it when the editor has no room below.
func (m Model) completionBox() (string, int, int) {
	c := m.comp
	t := m.tabs[m.cur]
	first := max(0, min(c.sel-completionRows/2, len(c.res.Items)-completionRows))
	items := c.res.Items[first:min(first+completionRows, len(c.res.Items))]
	wLabel, wKind, wDetail := 0, 0, 0
	for _, it := range items {
		wLabel = max(wLabel, ansi.StringWidth(it.Label))
		wKind = max(wKind, len(it.Kind))
		wDetail = max(wDetail, min(ansi.StringWidth(it.Detail), 30))
	}
	wLabel = min(wLabel, 40)
	lines := make([]string, len(items))
	for i, it := range items {
		label := ansi.Truncate(it.Label, wLabel, "…")
		row := fmt.Sprintf(" %-*s  %-*s  ", wLabel, label, wKind, it.Kind)
		detail := ansi.Truncate(it.Detail, 30, "…")
		detail += strings.Repeat(" ", wDetail-ansi.StringWidth(detail))
		if first+i == c.sel {
			lines[i] = m.st.cursorCell.Render(row + detail + " ")
		} else {
			lines[i] = row[:1] + label + strings.Repeat(" ", wLabel-ansi.StringWidth(label)+2) + m.st.dim.Render(fmt.Sprintf("%-*s", wKind, it.Kind)) + "  " + m.st.dim.Render(detail)
		}
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(m.st.theme.Border).
		Render(strings.Join(lines, "\n"))

	x, y := t.ed.ScreenCursor()
	src := t.ed.Value()
	x -= utf8.RuneCountInString(src[c.res.Start:t.ed.Offset()]) + 2 // the word and the border
	y++                                                             // below the tab bar
	edHeight, _ := m.split()
	h := lipgloss.Height(box)
	top := y + 1
	if top+h > edHeight+1 && y-h >= 1 {
		top = y - h
	}
	return box, max(x, 0), top
}
