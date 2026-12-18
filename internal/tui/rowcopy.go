package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/export"
)

// rowCopy is a row waiting for its format: Y asks CSV or JSON, and the next
// key answers.
type rowCopy struct {
	res db.Result
	row int
}

// askRowCopy asks how to copy row of res.
func (m *Model) askRowCopy(res db.Result, row int) {
	if row < 0 || row >= len(res.Rows) {
		m.message = "No row to copy."
		return
	}
	m.rowCopy = &rowCopy{res: res, row: row}
	m.message = "Copy the row as: c CSV · j JSON · any other key cancels"
}

// rowCopyKey answers the question: the row goes to the terminal clipboard
// encoded as :export would write it, so a pasted row and an exported one
// agree.
func (m *Model) rowCopyKey(key string) tea.Cmd {
	rc := m.rowCopy
	m.rowCopy = nil
	format, name := export.CSV, "CSV"
	switch key {
	case "c":
	case "j":
		format, name = export.JSON, "JSON"
	default:
		m.message = ""
		return nil
	}
	text, err := export.Row(format, rc.res, rc.row)
	if err != nil {
		m.message = m.st.err.Render(err.Error())
		return nil
	}
	m.message = fmt.Sprintf("Sent row %d as %s to the terminal clipboard.", rc.row+1, name)
	return tea.SetClipboard(text)
}

// yankResult is :yank [csv|json|md]: the result shown goes to the terminal
// clipboard, encoded as :export writes it. A cut result is copied cut, and
// the message says so.
func (m *Model) yankResult(arg string) tea.Cmd {
	formats := map[string]export.Format{"": export.CSV, "csv": export.CSV, "json": export.JSON, "md": export.Markdown}
	format, ok := formats[strings.ToLower(arg)]
	res := m.tab().result
	switch {
	case !ok:
		m.message = m.st.err.Render(":yank copies the result as csv, json or md: :yank json")
		return nil
	case len(res.Columns) == 0:
		m.message = m.st.err.Render("Nothing to copy: run a query that returns rows first.")
		return nil
	}
	var b strings.Builder
	if _, err := export.Write(&b, format, res); err != nil {
		m.message = m.st.err.Render(err.Error())
		return nil
	}
	if res.More {
		m.message = m.st.warn.Render(fmt.Sprintf("Sent the first %d rows to the terminal clipboard: the result was cut at row_limit.", len(res.Rows))) +
			" Every row: :all, then :yank"
	} else {
		m.message = fmt.Sprintf("Sent %d rows to the terminal clipboard.", len(res.Rows))
	}
	return tea.SetClipboard(b.String())
}
