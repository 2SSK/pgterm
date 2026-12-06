package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/export"
	"github.com/2SSK/pgterm/internal/meta"
)

// exportedMsg ends :export.
type exportedMsg struct {
	path  string
	rows  int
	cut   bool // the result was cut at the row limit
	err   error
	force bool
}

// exportResult is :export file: the result in the grid, as it is, to a
// .csv, .json or .md file. A cut result is exported as cut, and the message
// says so; \copy streams every row of a query instead.
func (m *Model) exportResult(path string, force bool) tea.Cmd {
	res := m.tab().result
	switch {
	case path == "":
		m.message = m.st.err.Render(":export needs a file: :export orders.csv (or .json, .md)")
		return nil
	case len(res.Columns) == 0:
		m.message = m.st.err.Render("Nothing to export: run a query that returns rows first.")
		return nil
	}
	format, err := export.FormatFor(path)
	if err != nil {
		m.message = m.st.err.Render(err.Error())
		return nil
	}
	return func() tea.Msg {
		abs, err := export.Save(path, force, func(w io.Writer) error { return export.Write(w, format, res) })
		return exportedMsg{path: abs, rows: len(res.Rows), cut: res.More, err: err, force: force}
	}
}

func (m *Model) exported(msg exportedMsg) {
	switch {
	case errors.Is(msg.err, export.ErrExists):
		m.message = m.st.err.Render(msg.path + " exists: :export! replaces it")
	case msg.err != nil:
		m.message = m.st.err.Render("Not exported: " + msg.err.Error())
	case msg.cut:
		m.message = m.st.warn.Render(fmt.Sprintf("Wrote the first %d rows to %s: the result was cut at row_limit.", msg.rows, msg.path)) +
			` Every row: \copy (…) to 'file' csv header`
	default:
		m.message = fmt.Sprintf("Wrote %d rows to %s", msg.rows, msg.path)
	}
}

// copyOut is \copy … to 'file': the server streams every row (COPY … TO
// STDOUT) into a file here, never held in memory. ctrl+c cancels it and
// leaves no file. typed is the line as written, for history.
func (m *Model) copyOut(c meta.Copy, typed string) tea.Cmd {
	if m.running {
		m.message = "A query is still running."
		return nil
	}
	m.running, m.runningTab = true, m.tab().id
	m.started, m.runSQL = time.Now(), typed
	m.message = ""
	d, id := m.db, m.tab().id
	query := func() tea.Msg {
		start := time.Now()
		var tag string
		abs, err := export.Save(c.Path, false, func(w io.Writer) error {
			var err error
			tag, err = d.CopyTo(context.Background(), c.SQL, w)
			return err
		})
		done := queryDoneMsg{tab: id, elapsed: time.Since(start), tx: d.TxStatus()}
		switch {
		case errors.Is(err, export.ErrExists):
			done.err = fmt.Errorf("%s exists: \\copy never replaces a file; pick another name or remove it", abs)
		case err != nil:
			done.err = err
		default:
			done.result = db.Result{Tag: tag}
			done.note = fmt.Sprintf("%s · wrote %s", tag, abs)
		}
		return done
	}
	return tea.Batch(query, tick())
}
