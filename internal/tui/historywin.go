package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/2SSK/pgterm/internal/history"
)

// recorder is a connection's history: every statement run, newest first.
type recorder interface {
	Append(history.Entry) error
	Load() ([]history.Entry, error)
}

func newHistoryWindow() listWindow {
	p := newPicker("⏎ open in a tab · esc close", "History")
	p.details = true
	return listWindow{pick: p}
}

// remember appends the run that just ended, off the update loop. The text is
// what was typed, so \dt is kept as \dt, not the query behind it.
func (m *Model) remember(msg queryDoneMsg) tea.Cmd {
	if m.hist == nil || m.runSQL == "" {
		return nil
	}
	e := history.Entry{
		Time:     m.started,
		Database: m.currentDB(),
		SQL:      m.runSQL,
		Millis:   msg.elapsed.Milliseconds(),
	}
	switch {
	case msg.err != nil:
		e.Error = errorText(msg.err)
	case len(msg.result.Columns) > 0:
		e.Rows, e.More = len(msg.result.Rows), msg.result.More
	default:
		e.Tag = msg.result.Tag
	}
	h := m.hist
	m.runSQL = ""
	return func() tea.Msg {
		if err := h.Append(e); err != nil {
			return noteMsg{m.st.err.Render("Not recorded in history: " + err.Error())}
		}
		return nil
	}
}

// openHistory lists this connection's history, newest first.
func (m *Model) openHistory() tea.Cmd {
	if m.hist == nil {
		m.message = m.st.err.Render("History is off (history_size = 0 in config.toml).")
		return nil
	}
	entries, err := m.hist.Load()
	if err != nil {
		m.message = m.st.err.Render(err.Error())
		return nil
	}
	m.hentries = entries
	items := make([]pickItem, len(entries))
	for i, e := range entries {
		note := ago(e.Time)
		if e.Error != "" {
			note += " · failed"
		}
		items[i] = pickItem{id: strconv.Itoa(i), label: preview(e.SQL), note: note, detail: historyDetail(e)}
	}
	m.hwin.open, m.hwin.err = true, ""
	return m.hwin.pick.open(items)
}

func historyDetail(e history.Entry) string {
	parts := []string{e.Time.Local().Format("2 Jan 15:04:05"), e.Database, fmt.Sprintf("%d ms", e.Millis)}
	switch {
	case e.Error != "":
		parts = append(parts, e.Error)
	case e.Tag != "":
		parts = append(parts, e.Tag)
	case e.More:
		parts = append(parts, fmt.Sprintf("%d+ rows", e.Rows))
	default:
		parts = append(parts, fmt.Sprintf("%d rows", e.Rows))
	}
	return strings.Join(parts, " · ")
}

func (m *Model) closeHistory() {
	m.hwin.open = false
	m.hwin.pick.close()
	m.hentries = nil
}

func (m *Model) historyKey(k tea.KeyPressMsg) tea.Cmd {
	if cmd, used := m.hwin.pick.key(k); used {
		return cmd
	}
	switch k.String() {
	case "esc", "ctrl+c":
		m.closeHistory()
	case "enter":
		it, ok := m.hwin.pick.selected()
		if !ok {
			return nil
		}
		i, _ := strconv.Atoi(it.id)
		sql := m.hentries[i].SQL
		m.closeHistory()
		if strings.TrimSpace(m.tab().ed.Value()) != "" || m.tab().saved != "" {
			m.openTab(m.cur+1, "")
		}
		m.tab().ed.SetValue(sql)
		m.focus = paneEditor
	}
	return nil
}
