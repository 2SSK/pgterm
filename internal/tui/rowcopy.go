package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/export"
)

// copyAsk is a copy waiting for its format: Y asks for a row, :copy with
// no format for the whole result, and the next key answers.
type copyAsk struct {
	res db.Result
	row int // -1: the whole result
}

// askRowCopy asks how to copy row of res.
func (m *Model) askRowCopy(res db.Result, row int) {
	if row < 0 || row >= len(res.Rows) {
		m.message = "No row to copy."
		return
	}
	m.copyAsk = &copyAsk{res: res, row: row}
	m.message = "Copy the row as: c CSV · j JSON · any other key cancels"
}

// copyAskKey answers the question: the row or result goes to the terminal
// clipboard encoded as :export would write it, so a pasted copy and an
// exported one agree.
func (m *Model) copyAskKey(key string) tea.Cmd {
	ask := m.copyAsk
	m.copyAsk = nil
	format, ok := map[string]export.Format{"c": export.CSV, "j": export.JSON, "m": export.Markdown}[key]
	if !ok || ask.row >= 0 && format == export.Markdown {
		m.message = ""
		return nil
	}
	if ask.row < 0 {
		return m.copyResult(ask.res, format)
	}
	text, err := export.Row(format, ask.res, ask.row)
	if err != nil {
		m.message = m.st.err.Render(err.Error())
		return nil
	}
	m.message = fmt.Sprintf("Sent row %d as %s to the terminal clipboard.", ask.row+1, formatName[format])
	return tea.SetClipboard(text)
}

var formatName = map[export.Format]string{export.CSV: "CSV", export.JSON: "JSON", export.Markdown: "Markdown"}

// copyCommand is :copy [csv|json|md]: the result shown goes to the terminal
// clipboard; with no format, it asks.
func (m *Model) copyCommand(arg string) tea.Cmd {
	res := m.tab().result
	if len(res.Columns) == 0 {
		m.message = m.st.err.Render("Nothing to copy: run a query that returns rows first.")
		return nil
	}
	if arg == "" {
		m.copyAsk = &copyAsk{res: res, row: -1}
		m.message = "Copy the result as: c CSV · j JSON · m Markdown · any other key cancels"
		return nil
	}
	format, ok := map[string]export.Format{"csv": export.CSV, "json": export.JSON, "md": export.Markdown}[strings.ToLower(arg)]
	if !ok {
		m.message = m.st.err.Render(":copy copies the result as csv, json or md: :copy json")
		return nil
	}
	return m.copyResult(res, format)
}

// copyResult sends res, encoded as :export writes it, to the clipboard. A
// cut result is copied cut, and the message says so.
func (m *Model) copyResult(res db.Result, format export.Format) tea.Cmd {
	var b strings.Builder
	if _, err := export.Write(&b, format, res); err != nil {
		m.message = m.st.err.Render(err.Error())
		return nil
	}
	if res.More {
		m.message = m.st.warn.Render(fmt.Sprintf("Sent the first %d rows as %s to the terminal clipboard: the result was cut at row_limit.", len(res.Rows), formatName[format])) +
			" Every row: :all, then :copy"
	} else {
		m.message = fmt.Sprintf("Sent %d rows as %s to the terminal clipboard.", len(res.Rows), formatName[format])
	}
	return tea.SetClipboard(b.String())
}
