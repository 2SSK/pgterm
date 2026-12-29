package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/2SSK/pgterm/internal/library"
)

// listWindow is a picker with a y/n question for deleting: the saved
// queries window, and the history window.
type listWindow struct {
	open     bool
	pick     picker
	deleting string // an item waiting for y/n
	err      string
}

func newQueriesWindow() listWindow {
	p := newPicker("⏎ open in a tab · ctrl+x delete · esc close", "Saved queries")
	p.details = true
	return listWindow{pick: p}
}

// openQueries lists the saved queries, most recently changed first.
func (m *Model) openQueries() tea.Cmd {
	if m.lib == nil {
		m.message = m.st.err.Render("Saved queries are not available.")
		return nil
	}
	entries, err := m.lib.List()
	if err != nil {
		m.message = m.st.err.Render(err.Error())
		return nil
	}
	items := make([]pickItem, 0, len(entries))
	for _, e := range entries {
		sql, _ := m.lib.Load(e.Slug)
		items = append(items, pickItem{id: e.Slug, label: e.Slug, note: ago(e.Modified), detail: preview(sql)})
	}
	m.qwin.open, m.qwin.deleting, m.qwin.err = true, "", ""
	return m.qwin.pick.open(items)
}

func (m *Model) closeQueries() {
	m.qwin.open, m.qwin.deleting = false, ""
	m.qwin.pick.close()
}

func (m *Model) queriesKey(k tea.KeyPressMsg) tea.Cmd {
	w := &m.qwin
	if slug := w.deleting; slug != "" {
		w.deleting = ""
		if k.String() == "y" {
			return m.deleteQuery(slug)
		}
		return nil
	}
	w.err = ""
	if cmd, used := w.pick.key(k); used {
		return cmd
	}
	it, ok := w.pick.selected()
	switch k.String() {
	case "esc", "ctrl+c":
		m.closeQueries()
	case "enter":
		if ok {
			m.closeQueries()
			m.openQuery(it.id)
		}
	case "ctrl+x":
		if ok {
			w.deleting = it.id
		}
	}
	return nil
}

// openQuery shows a saved query: the tab already linked to it, else a new
// tab (or the current one, when it is empty).
func (m *Model) openQuery(slug string) {
	for i, t := range m.tabs {
		if t.saved == slug {
			m.cur, m.focus = i, paneEditor
			return
		}
	}
	sql, err := m.lib.Load(slug)
	if err != nil {
		m.message = m.st.err.Render("Not opened: " + err.Error())
		return
	}
	if strings.TrimSpace(m.tab().ed.Value()) != "" || m.tab().saved != "" {
		m.openTab(m.cur+1, slug)
	}
	t := m.tab()
	t.name, t.saved, t.savedSQL = strings.TrimSuffix(slug, ".sh"), slug, sql
	if library.IsBash(slug) {
		m.setKind(t, kindBash)
	}
	t.ed.SetValue(sql)
	m.focus = paneEditor
	m.message = "Opened " + m.lib.File(slug)
}

// deleteQuery removes the file. Tabs linked to it keep their text and show
// the ● again: it is no longer saved anywhere.
func (m *Model) deleteQuery(slug string) tea.Cmd {
	if err := m.lib.Delete(slug); err != nil {
		m.qwin.err = err.Error()
		return nil
	}
	for i := range m.tabs {
		if m.tabs[i].saved == slug {
			m.tabs[i].saved, m.tabs[i].savedSQL = "", ""
		}
	}
	items := m.qwin.pick.items[:0:0]
	for _, it := range m.qwin.pick.items {
		if it.id != slug {
			items = append(items, it)
		}
	}
	m.qwin.pick.items = items
	m.qwin.pick.sel = min(m.qwin.pick.sel, max(len(m.qwin.pick.matches())-1, 0))
	m.message = "Deleted " + slug + "."
	return nil
}

// listBox draws a list window with its question or error in the bottom
// border.
func (m Model) listBox(w listWindow, ask string) string {
	p := w.pick
	switch {
	case w.deleting != "":
		p.hint = m.st.warn.Render(ask + " y deletes · any other key keeps it")
	case w.err != "":
		p.hint = m.st.err.Render(w.err)
	default:
		p.hint = m.st.dim.Render(p.hint)
	}
	return m.st.pickerView(p, m.width, m.height)
}

// preview is the start of some SQL on one line, for a detail line.
func preview(sql string) string {
	return strings.Join(strings.Fields(sql), " ")
}

// ago says how long ago t was, briefly.
func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
	return t.Format("2 Jan 2006")
}

// statement is SQL captured for :ws, so it cannot change while the name is
// typed.
type statement struct {
	sql string
	n   int
}

// startSaveStatement is space w in visual mode, and :ws: it takes the statement under the cursor,
// or the selection, and asks for a name with :ws.
func (m *Model) startSaveStatement() tea.Cmd {
	sql, n := m.target()
	if n == 0 {
		m.message = m.st.err.Render("Nothing to save: the cursor is not on a statement.")
		return nil
	}
	m.stmt = &statement{sql: strings.TrimSpace(sql), n: n}
	m.cmdActive = true
	m.cmdline.SetValue("ws ")
	m.cmdline.CursorEnd()
	return m.cmdline.Focus()
}

// saveStatement is :ws name: the statement captured by space w in visual mode, else the
// one under the cursor, saved as a query. The tab is left as it is: it
// holds more than this statement, so it is not linked to the file.
func (m *Model) saveStatement(name string, force bool) tea.Cmd {
	stmt := m.stmt
	m.stmt = nil
	if m.lib == nil {
		m.message = m.st.err.Render("Saved queries are not available.")
		return nil
	}
	if stmt == nil {
		sql, n := m.target()
		stmt = &statement{sql: strings.TrimSpace(sql), n: n}
	}
	slug := library.Slug(name)
	switch {
	case stmt.n == 0:
		m.message = m.st.err.Render("Nothing to save: the cursor is not on a statement.")
		return nil
	case slug == "":
		m.message = m.st.err.Render(":ws needs a name with letters or digits")
		return nil
	case m.lib.Exists(slug) && !force:
		m.message = m.st.err.Render(m.lib.File(slug) + " exists: :ws! " + name + " replaces it")
		return nil
	}
	lib := m.lib
	what := "1 statement"
	if stmt.n > 1 {
		what = fmt.Sprintf("%d statements", stmt.n)
	}
	return func() tea.Msg {
		if err := lib.Save(slug, stmt.sql+"\n"); err != nil {
			return noteMsg{m.st.err.Render("Not saved: " + err.Error())}
		}
		return noteMsg{"Saved " + slug + " (" + what + ") to " + lib.File(slug)}
	}
}
