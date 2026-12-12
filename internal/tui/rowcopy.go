package tui

import (
	"fmt"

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
