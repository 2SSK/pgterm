package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/2SSK/pgterm/internal/library"
	"github.com/2SSK/pgterm/internal/runbook"
)

// A runbook is edited in a tab linked to its file, as a saved query is:
// space w, :w and ctrl+s write the file back, and saving also checks it,
// so a mistake shows while writing, not at the start of a run.

// runbookSavedMsg is a runbook tab written to its file.
type runbookSavedMsg struct {
	tab        int
	path, sql  string
	err        error // the file was not written
	check      error // written, but it would not run
	steps      int
	closeAfter bool
}

// runbookCreatedMsg is a new runbook file from the template.
type runbookCreatedMsg struct {
	path, name, sql string
	err             error
}

// editRunbook shows a runbook's file in a tab: the tab already linked to
// it, else a new tab (or the current one, when it is empty).
func (m *Model) editRunbook(path, name string) {
	for i, t := range m.tabs {
		if t.runbook == path {
			m.cur, m.focus = i, paneEditor
			return
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		m.message = m.st.err.Render("Not opened: " + err.Error())
		return
	}
	if t := m.tab(); strings.TrimSpace(t.ed.Value()) != "" || t.saved != "" || t.runbook != "" {
		m.openTab(m.cur+1, name)
	}
	t := m.tab()
	t.name, t.runbook, t.savedSQL, t.saved = name, path, string(data), ""
	t.ed.SetValue(string(data))
	m.focus = paneEditor
	m.message = "Editing " + path + " · space w saves and checks it"
}

// saveRunbook writes the current tab to its runbook file, then checks it.
func (m *Model) saveRunbook(closeAfter bool) tea.Cmd {
	t := m.tab()
	id, path, sql := t.id, t.runbook, t.ed.Value()
	return func() tea.Msg {
		msg := runbookSavedMsg{tab: id, path: path, sql: sql, closeAfter: closeAfter}
		if msg.err = os.WriteFile(path, []byte(sql), 0o600); msg.err != nil {
			return msg
		}
		rb, err := runbook.Parse(path)
		if err != nil {
			msg.check = err
		} else {
			msg.steps = len(rb.Steps)
		}
		return msg
	}
}

func (m *Model) runbookSaved(msg runbookSavedMsg) tea.Cmd {
	if msg.err != nil {
		m.message = m.st.err.Render("Not saved: " + msg.err.Error())
		return nil
	}
	t := m.tabByID(msg.tab)
	if t == nil {
		return nil
	}
	t.savedSQL = msg.sql
	if msg.check != nil {
		m.message = m.st.warn.Render(fmt.Sprintf("Saved %s · not runnable yet: %s", msg.path, msg.check))
	} else {
		m.message = fmt.Sprintf("Saved %s · %d steps, ready to run (space r)", msg.path, msg.steps)
	}
	if msg.closeAfter && m.tab().id == msg.tab {
		return m.closeOrQuit(false)
	}
	return nil
}

// newRunbook creates <name>.sql in the runbooks folder from a template
// that names the current database, and opens it. It never replaces a file.
func (m *Model) newRunbook(name string) tea.Cmd {
	slug := library.Slug(name)
	switch {
	case m.rbDir == "":
		m.message = m.st.err.Render("Runbooks are not available.")
		return nil
	case slug == "":
		m.message = m.st.err.Render(":runbook needs a name with letters or digits")
		return nil
	case m.running:
		m.message = "A query is still running."
		return nil
	}
	path := filepath.Join(m.rbDir, slug+".sql")
	if _, err := os.Stat(path); err == nil {
		m.message = m.st.err.Render(path + " exists: space r, then ctrl+e edits it")
		return nil
	}
	d, dir := m.db, m.rbDir
	return func() tea.Msg {
		msg := runbookCreatedMsg{path: path, name: name}
		res, err := d.Query(context.Background(), "SELECT current_database()", 0)
		if err != nil {
			msg.err = err
			return msg
		}
		if len(res.Rows) != 1 || len(res.Rows[0]) == 0 {
			msg.err = errors.New("the server did not say which database this is")
			return msg
		}
		msg.sql = fmt.Sprintf(`-- runbook: %s
-- database: %s

-- step: look first
select 1;

-- step: change
-- update … where …;
`, name, res.Rows[0][0])
		if msg.err = os.MkdirAll(dir, 0o700); msg.err != nil {
			return msg
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			msg.err = err
			return msg
		}
		_, msg.err = f.WriteString(msg.sql)
		if err := f.Close(); msg.err == nil {
			msg.err = err
		}
		return msg
	}
}

func (m *Model) runbookCreated(msg runbookCreatedMsg) {
	if msg.err != nil {
		m.message = m.st.err.Render("Runbook not created: " + errorText(msg.err))
		return
	}
	m.editRunbook(msg.path, msg.name)
	m.message = "Created " + msg.path + " · write the steps, then space w"
}

// deleteRunbook removes the file. Tabs linked to it keep their text and
// show the dot again: it is no longer saved anywhere.
func (m *Model) deleteRunbook(path string) {
	if err := os.Remove(path); err != nil {
		m.rbwin.err = err.Error()
		return
	}
	for i := range m.tabs {
		if m.tabs[i].runbook == path {
			m.tabs[i].runbook, m.tabs[i].savedSQL = "", ""
		}
	}
	items := m.rbwin.pick.items[:0:0]
	for _, it := range m.rbwin.pick.items {
		if it.id != path {
			items = append(items, it)
		}
	}
	m.rbwin.pick.items = items
	m.rbwin.pick.sel = min(m.rbwin.pick.sel, max(len(m.rbwin.pick.matches())-1, 0))
	m.message = "Deleted " + path + "."
}

// unsavedRunbook reports whether a tab holds unsaved changes to path: the
// log's hash must name what is on disk, so such a runbook does not start.
func (m Model) unsavedRunbook(path string) bool {
	for _, t := range m.tabs {
		if t.runbook == path && t.dirty() {
			return true
		}
	}
	return false
}
