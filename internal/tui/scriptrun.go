package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/script"
)

// A script (or :sh command) runs through pipes into the output pane of the
// tab it started in, with the session's connection set as :sh sets it. It
// uses its own connections, so pgterm stays usable meanwhile. Rows it
// writes to $PGTERM_RESULT become that tab's result sheet: its summary.

// maxScriptLines bounds the output kept in memory.
const maxScriptLines = 10000

// scriptSpec is what to run: a program and its arguments, and its title.
type scriptSpec struct {
	title string
	name  string
	args  []string
}

// scriptRun is the running or finished script of one tab.
type scriptRun struct {
	spec    scriptSpec
	tab     int // the tab whose results area shows it
	mode    string
	started time.Time
	run     *script.Run
	shell   Shell
	result  string // the $PGTERM_RESULT file

	lines   []string
	dropped int
	partial string
	top     int  // first line shown, unless follow
	follow  bool // keep the end in view

	done    bool
	exit    int
	err     error
	elapsed time.Duration

	summary   bool // the pane shows the summary sheet
	answering bool
	answer    textinput.Model
	stopAt    time.Time // the last ctrl+c: a second one within 3 s kills
}

// scriptStartMsg brings the environment, made off the update loop.
type scriptStartMsg struct {
	spec  scriptSpec
	shell Shell
	err   error
}

// scriptOutputMsg is what the run printed since the last one.
type scriptOutputMsg struct {
	run    *script.Run
	events []script.Event
}

// runScript starts spec in the current tab's output pane.
func (m *Model) runScript(spec scriptSpec) tea.Cmd {
	switch {
	case m.sw == nil || m.scripts == "":
		m.message = m.st.err.Render("Scripts are not available here.")
		return nil
	case m.script != nil && !m.script.done:
		m.message = m.st.err.Render("A script is running: ctrl+c stops it (one at a time).")
		return nil
	case m.running && m.runningTab == m.tab().id:
		m.message = "A query is still running in this tab."
		return nil
	}
	sw, readOnly := m.sw, !m.write
	m.message = "Starting " + spec.title + "…"
	return func() tea.Msg {
		sh, err := sw.Shell(context.Background(), readOnly)
		return scriptStartMsg{spec: spec, shell: sh, err: err}
	}
}

// scriptStart runs the program once its environment is ready.
func (m *Model) scriptStart(msg scriptStartMsg) tea.Cmd {
	if msg.err != nil {
		m.message = m.st.err.Render("Not started: " + msg.err.Error())
		return nil
	}
	fail := func(err error) tea.Cmd {
		_ = msg.shell.Close()
		m.message = m.st.err.Render("Not started: " + err.Error())
		return nil
	}
	if err := seedScripts(m.scripts); err != nil {
		return fail(err)
	}
	f, err := os.CreateTemp("", "pgterm-result-*.tsv")
	if err != nil {
		return fail(err)
	}
	result := f.Name()
	_ = f.Close()
	mode := "READ"
	if m.write {
		mode = "WRITE"
	}
	env := append(append([]string{}, msg.shell.Env...),
		"PGTERM_RESULT="+result, "PGTERM_MODE="+mode, "PGTERM_CONNECTION="+m.connName,
		"PAGER=cat", "PSQL_PAGER=cat")
	run, err := script.Start(msg.spec.name, msg.spec.args, env, m.scripts)
	if err != nil {
		_ = os.Remove(result)
		return fail(err)
	}
	t := m.tab()
	t.result, t.err, t.widths, t.grid = db.Result{}, nil, nil, gridCursor{}
	ti := textinput.New()
	ti.Prompt = "› "
	m.script = &scriptRun{spec: msg.spec, tab: t.id, mode: mode, started: time.Now(), run: run,
		shell: msg.shell, result: result, follow: true, answer: ti}
	m.message = ""
	return m.script.listen()
}

// listen waits for the run's next output, and takes whatever else is
// already there, so a fast script is drawn in batches.
func (s *scriptRun) listen() tea.Cmd {
	run := s.run
	return func() tea.Msg {
		ev, ok := <-run.Events()
		if !ok {
			return nil
		}
		evs := []script.Event{ev}
		for len(evs) < 256 && !ev.Done {
			select {
			case ev, ok = <-run.Events():
				if !ok {
					return scriptOutputMsg{run: run, events: evs}
				}
				evs = append(evs, ev)
			default:
				return scriptOutputMsg{run: run, events: evs}
			}
		}
		return scriptOutputMsg{run: run, events: evs}
	}
}

// scriptOutput adds what the run printed, refreshes the summary, and at the
// end closes what the run was given.
func (m *Model) scriptOutput(msg scriptOutputMsg) tea.Cmd {
	s := m.script
	if s == nil || s.run != msg.run {
		return nil
	}
	for _, ev := range msg.events {
		s.lines = append(s.lines, ev.Lines...)
		s.partial = ev.Partial
		if ev.Done {
			s.done, s.exit, s.err, s.elapsed = true, ev.Exit, ev.Err, time.Since(s.started)
			s.partial, s.answering = "", false
		}
	}
	if over := len(s.lines) - maxScriptLines; over > 0 {
		s.lines, s.dropped = s.lines[over:], s.dropped+over
		s.top = max(s.top-over, 0)
	}
	m.readSummary()
	if !s.done {
		return s.listen()
	}
	_ = s.shell.Close()
	_ = os.Remove(s.result)
	if s.tab != m.tab().id {
		m.message = fmt.Sprintf("%s ended: %s", s.spec.title, s.status())
	}
	return nil
}

// readSummary loads $PGTERM_RESULT, tab-separated with a header line, into
// the script tab's result. An empty field is NULL.
func (m *Model) readSummary() {
	s := m.script
	t := m.tabByID(s.tab)
	if t == nil {
		return
	}
	data, err := os.ReadFile(s.result)
	if err != nil || len(data) == 0 {
		return
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	res := db.Result{Columns: strings.Split(lines[0], "\t")}
	res.Types = make([]string, len(res.Columns))
	for i := range res.Types {
		res.Types[i] = "text"
	}
	for _, line := range lines[1:] {
		if line == "" || line == lines[0] { // a second run appends its header again
			continue
		}
		fields := strings.Split(line, "\t")
		row := make([][]byte, len(res.Columns))
		for i := range row {
			if i < len(fields) && fields[i] != "" {
				row[i] = []byte(fields[i])
			}
		}
		res.Rows = append(res.Rows, row)
	}
	res.Tag = fmt.Sprintf("SUMMARY %d", len(res.Rows))
	t.result, t.widths = res, m.st.colWidths(res)
	t.grid.row = min(t.grid.row, max(len(res.Rows)-1, 0))
	t.grid.col = min(t.grid.col, max(len(res.Columns)-1, 0))
}

// counts is "3 OK · 1 ERROR" from the summary's status column.
func (m Model) scriptCounts() string {
	var t tab
	for _, x := range m.tabs {
		if x.id == m.script.tab {
			t = x
		}
	}
	col := -1
	for i, c := range t.result.Columns {
		if c == "status" {
			col = i
		}
	}
	if col < 0 {
		return ""
	}
	var order []string
	n := map[string]int{}
	for _, r := range t.result.Rows {
		v := string(r[col])
		if n[v] == 0 {
			order = append(order, v)
		}
		n[v]++
	}
	parts := make([]string, len(order))
	for i, v := range order {
		parts[i] = fmt.Sprintf("%d %s", n[v], v)
	}
	return strings.Join(parts, " · ")
}

// status is how the run ended, or that it runs.
func (s *scriptRun) status() string {
	switch {
	case !s.done:
		return "running " + time.Since(s.started).Truncate(time.Second).String()
	case s.err != nil:
		return "failed: " + s.err.Error()
	case s.exit < 0:
		return "stopped · " + s.elapsed.Round(time.Millisecond).String()
	}
	return fmt.Sprintf("exit %d · %s", s.exit, s.elapsed.Round(time.Millisecond))
}

// scriptShown reports whether the current tab's results area belongs to a
// script.
func (m Model) scriptShown() bool {
	return m.script != nil && m.script.tab == m.tabs[m.cur].id
}

// scriptPane draws the run: a title line, then the output, the prompt
// last; or the summary sheet.
func (m Model) scriptPane(width, height int) string {
	s := m.script
	title := s.spec.title + " · " + s.mode + " · " + s.status()
	if !s.done {
		title = "▶ " + title
	}
	if c := m.scriptCounts(); c != "" {
		title += " · " + c
	}
	head := m.st.header.Render(ansi.Truncate(title, width, "…"))
	room := max(height-1, 1)
	if s.answering {
		room = max(room-1, 1)
	}
	lines := s.lines
	if s.partial != "" {
		lines = append(lines[:len(lines):len(lines)], s.partial)
	}
	top := s.top
	if s.follow || top > len(lines)-room {
		top = max(len(lines)-room, 0)
	}
	end := min(top+room, len(lines))
	out := []string{head}
	for _, l := range lines[top:end] {
		out = append(out, ansi.Truncate(strings.ReplaceAll(l, "\t", "  "), width, "…"))
	}
	for len(out) < room+1 {
		out = append(out, "")
	}
	if s.answering {
		s.answer.SetWidth(max(width-3, 1))
		out = append(out, s.answer.View())
	}
	return lipgloss.JoinVertical(lipgloss.Left, out...)
}

// scriptKey works the output pane: scroll, switch to the summary, answer.
func (m *Model) scriptKey(key string) tea.Cmd {
	s := m.script
	_, out := m.split()
	page := max(out/2, 1)
	lines := len(s.lines)
	if s.partial != "" {
		lines++
	}
	from := s.top
	if s.follow {
		from = max(lines-(out-1), 0)
	}
	switch key {
	case "ctrl+k", "esc":
		m.focus = paneEditor
	case "j", "down":
		s.top, s.follow = min(from+1, max(lines-1, 0)), false
	case "k", "up":
		s.top, s.follow = max(from-1, 0), false
	case "ctrl+d":
		s.top, s.follow = min(from+page, max(lines-1, 0)), false
	case "ctrl+u":
		s.top, s.follow = max(from-page, 0), false
	case "g":
		s.top, s.follow = 0, false
	case "G":
		s.follow = true
	case "tab":
		if len(m.tab().result.Columns) == 0 {
			m.message = "No summary: the script wrote nothing to $PGTERM_RESULT."
			return nil
		}
		s.summary = true
	case "i":
		if s.done {
			m.message = "The script has ended."
			return nil
		}
		s.answering = true
		s.answer.SetValue("")
		return s.answer.Focus()
	case "f":
		m.full = !m.full
	}
	return nil
}

// summaryKey is the summary sheet's own keys; the rest are the results'.
func (m *Model) summaryKey(key string) (tea.Cmd, bool) {
	s := m.script
	switch key {
	case "tab":
		s.summary = false
		return nil, true
	case "o":
		t := m.tab()
		if len(t.result.Rows) == 0 {
			return nil, true
		}
		name := string(t.result.Rows[t.grid.row][0])
		for i, l := range s.lines {
			if strings.HasPrefix(l, "── "+name+" ") || l == "── "+name {
				s.top, s.follow, s.summary = i, false, false
				return nil, true
			}
		}
		m.message = "No output lines for " + name + "."
		return nil, true
	}
	return nil, false
}

// answerKey types a line for the script's stdin.
func (m *Model) answerKey(k tea.KeyPressMsg) tea.Cmd {
	s := m.script
	switch k.String() {
	case "esc":
		s.answering = false
		return nil
	case "enter":
		line := s.answer.Value()
		s.answering = false
		if err := s.run.Send(line); err != nil {
			m.message = m.st.err.Render("Not sent: " + err.Error())
		}
		return nil
	}
	return updateInput(&s.answer, k)
}

// stopScript is ctrl+c on a running script: SIGINT to its process group;
// a second ctrl+c within 3 s kills it.
func (m *Model) stopScript() {
	s := m.script
	if time.Since(s.stopAt) < 3*time.Second {
		_ = s.run.Kill()
		m.message = "Killed " + s.spec.title + "."
		return
	}
	s.stopAt = time.Now()
	_ = s.run.Interrupt()
	m.message = "Sent ctrl+c to " + s.spec.title + " · again within 3 s kills it."
}

// scriptRunning reports a script that has not ended.
func (m Model) scriptRunning() bool { return m.script != nil && !m.script.done }

// endScript kills a running script and closes what it was given: pgterm is
// leaving.
func (m *Model) endScript() {
	if !m.scriptRunning() {
		return
	}
	_ = m.script.run.Kill()
	_ = m.script.shell.Close()
	_ = os.Remove(m.script.result)
}
