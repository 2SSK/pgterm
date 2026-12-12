package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/runbook"
)

// runbookView is a runbook in progress. It replaces the editor; the step
// results show in the current tab's output. Its transaction belongs to the
// whole session, so while it runs only its keys work: nothing else can
// slip a statement into it.
type runbookView struct {
	run     *runbook.Run
	confirm string          // "abort" waits for y/n; "commit" for the typed word
	typed   textinput.Model // where "commit" is typed
}

// runbookMsg is a runbook action's outcome.
type runbookMsg struct {
	started *runbook.Run // set when a run began
	step    bool         // a step ran: res and err are its
	undo    bool         // the last step was undone
	res     db.Result
	err     error
	elapsed time.Duration
	note    string
	tx      db.TxStatus
}

// clearResult replaces the step result in the output with why it is gone:
// rows read inside work that was undone must not look as if they stood.
func (m *Model) clearResult(why string) {
	t := m.tab()
	t.result, t.err, t.widths, t.grid = db.Result{Tag: why}, nil, nil, gridCursor{}
	m.focus = paneEditor
}

func newRunbooksWindow() listWindow {
	p := newPicker("⏎ start · ctrl+e edit · ctrl+n new · ctrl+x delete · esc close", "Runbooks")
	p.details = true
	return listWindow{pick: p}
}

// openRunbooks lists the .sql files in the runbooks folder.
func (m *Model) openRunbooks() tea.Cmd {
	if m.rbDir == "" {
		m.message = m.st.err.Render("Runbooks are not available.")
		return nil
	}
	list, err := runbook.List(m.rbDir)
	if err != nil {
		m.message = m.st.err.Render(err.Error())
		return nil
	}
	items := make([]pickItem, len(list))
	for i, e := range list {
		items[i] = pickItem{id: e.Path, label: e.Name, note: filepath.Base(e.Path), detail: e.Path}
	}
	m.rbwin.open, m.rbwin.err, m.rbwin.deleting = true, "", ""
	if len(list) == 0 {
		m.rbwin.err = "No runbooks yet: ctrl+n creates one in " + m.rbDir
	}
	return m.rbwin.pick.open(items)
}

func (m *Model) runbooksKey(k tea.KeyPressMsg) tea.Cmd {
	w := &m.rbwin
	if path := w.deleting; path != "" {
		w.deleting = ""
		if k.String() == "y" {
			m.deleteRunbook(path)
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
		w.open = false
		w.pick.close()
	case "enter":
		if ok {
			return m.startRunbook(it.id)
		}
	case "ctrl+e":
		if ok {
			w.open = false
			w.pick.close()
			m.editRunbook(it.id, it.label)
		}
	case "ctrl+n":
		w.open = false
		w.pick.close()
		m.cmdActive = true
		m.cmdline.SetValue("runbook ")
		m.cmdline.CursorEnd()
		return m.cmdline.Focus()
	case "ctrl+x":
		if ok {
			w.deleting = it.id
		}
	}
	return nil
}

// startRunbook validates the file and the session, then starts the run.
// Refusals keep the window open with the reason.
func (m *Model) startRunbook(path string) tea.Cmd {
	refuse := func(s string) tea.Cmd { m.rbwin.err = s; return nil }
	switch {
	case m.running:
		return refuse("A query is still running.")
	case !m.write:
		return refuse("A runbook writes: :rw first.")
	case m.tx != db.TxIdle:
		return refuse("A transaction is open: :commit or :rollback it first.")
	case m.unsavedRunbook(path):
		return refuse("Its tab has unsaved changes: space w saves them first.")
	}
	rb, err := runbook.Parse(path)
	if err != nil {
		return refuse(filepath.Base(path) + ": " + err.Error())
	}
	who := runbook.Who{Connection: m.connName}
	for _, c := range m.conns {
		if c.Name == m.connName {
			who.Group = c.Group
		}
	}
	d, logs := m.db, m.rbLogDir
	m.rbwin.open = false
	m.rbwin.pick.close()
	return m.runbookAction(func(ctx context.Context) runbookMsg {
		run, err := runbook.Start(ctx, d, rb, who, logs)
		return runbookMsg{started: run, err: err}
	})
}

// runbookAction runs f off the UI, as a query: "running…" shows and ctrl+c
// cancels it on the server.
func (m *Model) runbookAction(f func(context.Context) runbookMsg) tea.Cmd {
	m.running, m.runningTab, m.started = true, m.tab().id, time.Now()
	m.message = ""
	d := m.db
	return tea.Batch(func() tea.Msg {
		msg := f(context.Background())
		msg.tx = d.TxStatus()
		return msg
	}, tick())
}

func (m *Model) runbookDone(msg runbookMsg) tea.Cmd {
	m.running = false
	cmd := m.setTx(msg.tx)
	switch {
	case msg.started != nil:
		m.rb = &runbookView{run: msg.started}
		m.focus = paneEditor
		m.message = "Runbook started: n runs the first step."
		return cmd
	case m.rb == nil: // the start failed
		m.message = m.st.err.Render("Runbook not started: " + errorText(msg.err))
		return cmd
	}
	if msg.step {
		t := m.tab()
		t.result, t.err, t.elapsed = msg.res, msg.err, msg.elapsed
		t.widths = m.st.colWidths(t.result)
		t.grid = gridCursor{}
	}
	m.message = msg.note
	if msg.err != nil {
		m.message = m.st.err.Render(errorText(msg.err))
	}
	if msg.undo && msg.err == nil {
		m.clearResult("Step undone: its result no longer stands.")
	}
	if r := m.rb.run; r.Ended != "" {
		m.rb = nil
		switch r.Ended {
		case runbook.RolledBack:
			m.clearResult("Runbook rolled back: nothing it did was saved.")
		case runbook.Unknown:
			m.clearResult("Runbook outcome unknown: the connection was lost during COMMIT. Check the data.")
		}
		switch r.Ended {
		case runbook.Committed:
			m.message = "Committed. Log: " + r.LogPath()
			if msg.err != nil { // committed, but the log could not say so
				m.message = "Committed. " + m.st.err.Render(errorText(msg.err)) + " · log: " + r.LogPath()
			}
		case runbook.RolledBack:
			m.message = "Runbook ended. Nothing was saved. Log: " + r.LogPath()
			if msg.err != nil {
				m.message = m.st.err.Render(errorText(msg.err)) + " · log: " + r.LogPath()
			}
		default:
			m.message = m.st.err.Render(errorText(msg.err)) + " · log: " + r.LogPath()
		}
	}
	return cmd
}

func (m *Model) runbookKey(k tea.KeyPressMsg) tea.Cmd {
	v, key := m.rb, k.String()
	if m.running {
		if key == "ctrl+c" {
			return m.interrupt() // cancels the step on the server
		}
		return nil
	}
	switch v.confirm {
	case "abort":
		v.confirm = ""
		m.message = ""
		if key == "y" {
			r := v.run
			return m.runbookAction(func(ctx context.Context) runbookMsg { return runbookMsg{err: r.Abort(ctx)} })
		}
		return nil
	case "commit":
		switch key {
		case "esc", "ctrl+c":
			v.confirm = ""
		case "enter":
			if strings.TrimSpace(v.typed.Value()) != "commit" {
				m.message = m.st.err.Render("Type commit to commit, or esc.")
				return nil
			}
			v.confirm = ""
			r := v.run
			return m.runbookAction(func(ctx context.Context) runbookMsg { return runbookMsg{err: r.Commit(ctx)} })
		default:
			return updateInput(&v.typed, k)
		}
		return nil
	}
	if m.focus == paneOutput {
		if key == "esc" || key == "ctrl+k" {
			m.focus = paneEditor
			return nil
		}
		return m.outputKey(key)
	}
	r := v.run
	m.message = ""
	switch key {
	case "n":
		if r.Next() == len(r.Book.Steps) {
			m.message = "Every step is done: C commits, A aborts."
			return nil
		}
		limit, step := m.rowLimit, r.Book.Steps[r.Next()].Name
		return m.runbookAction(func(ctx context.Context) runbookMsg {
			start := time.Now()
			res, err := r.Step(ctx, limit)
			note := ""
			if err == nil {
				note = fmt.Sprintf("✓ %s · %s", step, res.Tag)
			}
			return runbookMsg{step: true, res: res, err: err, elapsed: time.Since(start), note: note}
		})
	case "u":
		if r.Next() == 0 {
			m.message = "No step to undo."
			return nil
		}
		step := r.Book.Steps[r.Next()-1].Name
		return m.runbookAction(func(ctx context.Context) runbookMsg {
			err := r.Undo(ctx)
			return runbookMsg{err: err, undo: true, note: "Undid " + step + "."}
		})
	case "C":
		if done, all := r.Next(), len(r.Book.Steps); done < all {
			m.message = fmt.Sprintf("Only %d of %d steps done.", done, all)
			return nil
		}
		v.confirm = "commit"
		v.typed = textinput.New()
		v.typed.Prompt = "> "
		return v.typed.Focus()
	case "A", "q":
		v.confirm = "abort"
		m.message = m.st.warn.Render("Abort the runbook? Every step rolls back; nothing is saved. y/n")
	case "ctrl+j":
		m.focus = paneOutput
	case "?":
		return m.openHelp()
	default:
		m.message = "In a runbook: n next step · u undo the last · C commit · A abort · ctrl+j results"
	}
	return nil
}

// runbookPane is the steps, in place of the editor.
func (m Model) runbookPane(width, height int) string {
	v := m.rb
	r := v.run
	b := r.Book
	var lines []string
	lines = append(lines, m.st.header.Render(" Runbook · "+b.Name)+m.st.dim.Render(" · "+b.Database+" · "+filepath.Base(b.File)))
	for i, s := range b.Steps {
		mark, tail := "  ", ""
		style := m.st.dim
		switch {
		case i < r.Next():
			mark, style = "✓ ", lipgloss.NewStyle()
			d := r.Done[i]
			tail = fmt.Sprintf("%s · %s", d.Tag, d.Elapsed.Round(time.Millisecond))
		case i == r.Next():
			mark, style = "▶ ", m.st.header
		}
		name := fmt.Sprintf(" %s%d  %s", mark, i+1, s.Name)
		if s.Load != nil {
			name += m.st.dim.Render("  ← " + filepath.Base(s.Load.File))
		}
		line := style.Render(name)
		if tail != "" {
			line += m.st.dim.Render("   " + tail)
		}
		lines = append(lines, line)
	}
	lines = append(lines, "")
	switch {
	case v.confirm == "commit":
		lines = append(lines, m.st.warn.Render(fmt.Sprintf(" Commit %d steps, transaction open %s:", len(b.Steps), time.Since(r.Started).Truncate(time.Second))))
		for i, d := range r.Done {
			lines = append(lines, fmt.Sprintf("   %d  %-24s %s", i+1, b.Steps[i].Name, d.Tag))
		}
		lines = append(lines, " Type commit and ⏎ to commit · esc back", " "+v.typed.View())
	case r.Next() < len(b.Steps):
		s := b.Steps[r.Next()]
		sql := s.SQL
		if s.Load != nil {
			sql = s.Load.SQL + "   -- from " + s.Load.File
		}
		for _, l := range strings.Split(sql, "\n") {
			lines = append(lines, m.st.dim.Render("   "+l))
		}
	default:
		lines = append(lines, m.st.dim.Render(" Every step is done: C commits, A aborts."))
	}
	// Keep the next step in view when the list is taller than the pane.
	if len(lines) > height {
		from := min(max(r.Next()+1-height/2, 0), len(lines)-height)
		lines = lines[from : from+height]
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, width, "…")
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}
