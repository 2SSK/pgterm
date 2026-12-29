package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/script"
)

// A bash tab is a query tab whose text is bash. ⏎ runs it with bash -c,
// with the session's connection in libpq's variables, so a bare psql is
// connected and psql -d "$db" reaches another database. Its output streams
// into the tab's output pane; it uses its own connections, so pgterm stays
// usable meanwhile. In READ every psql is read-only, in WRITE every psql
// commits.

const (
	maxBashLines = 10000     // output kept in memory
	maxBashText  = 128 << 10 // Linux's limit on one argument
	killAfter    = time.Second
)

// bashStarter is a new bash tab's text: the connection, the rule, a loop.
const bashStarter = `# bash · psql is connected: %s
# READ: every psql is read-only · WRITE (space m): every psql commits
for db in $(psql -XAt -c "select datname from pg_database
                         where not datistemplate order by 1"); do
  echo "== $db"
  psql -X -d "$db" -c "select current_database()"
done
`

// bashRun is the running or finished run of one tab.
type bashRun struct {
	tab     int // the tab whose output pane shows it
	mode    string
	started time.Time
	run     *script.Run
	shell   Shell

	lines   []string
	dropped int
	partial string
	top     int  // first line shown, unless follow
	follow  bool // keep the end in view

	stopping bool
	done     bool
	exit     int
	err      error
	elapsed  time.Duration
}

// bashStartMsg brings the checked text and its environment, made off the
// update loop (bash -n, and a tunnel may have to be dialled).
type bashStartMsg struct {
	tab   int
	text  string
	shell Shell
	err   error
}

// bashOutputMsg is what the run printed since the last one.
type bashOutputMsg struct {
	run    *script.Run
	events []script.Event
}

// bashKillMsg ends a run that ctrl+c did not stop within killAfter.
type bashKillMsg struct{ run *script.Run }

// openBashTab is :bash [name] and space tb: a new bash tab with the starter.
func (m *Model) openBashTab(name string) {
	m.openTab(m.cur+1, name)
	if name == "" {
		m.tab().name = fmt.Sprintf("bash %d", m.tab().id)
	}
	m.setKind(m.tab(), kindBash)
	m.tab().ed.SetValue(fmt.Sprintf(bashStarter, m.label))
	m.focus = paneEditor
}

// setKind makes t a SQL or bash tab: its comments follow.
func (m *Model) setKind(t *tab, k tabKind) {
	t.kind = k
	if k == kindBash {
		t.ed.SetComment("#")
	}
}

// runBash is ⏎ in a bash tab: the selection, or the whole tab, after a
// syntax check. On a production connection in WRITE it asks first.
func (m *Model) runBash() tea.Cmd {
	t := m.tab()
	text := t.ed.Value()
	if s, e, ok := t.ed.Selection(); ok {
		text = text[s:e]
	}
	switch {
	case m.sw == nil:
		m.message = m.st.err.Render("bash tabs are not available here.")
		return nil
	case m.bashRunning():
		m.message = m.st.err.Render("bash is running in " + m.bashTabName() + ": ctrl+c stops it (one run at a time).")
		return nil
	case m.running && m.runningTab == t.id:
		m.message = "A query is still running in this tab."
		return nil
	case strings.TrimSpace(text) == "":
		m.message = "Nothing to run."
		return nil
	case len(text) > maxBashText:
		m.message = m.st.err.Render(fmt.Sprintf("The tab holds %d KiB; bash -c takes at most %d KiB: put the work in a file and run that.", len(text)>>10, maxBashText>>10))
		return nil
	}
	if m.write && m.production() {
		m.bashAsk = text
		m.message = m.st.warn.Render("Run this bash tab in WRITE on a production connection? Every psql commits.") + " y/n"
		return nil
	}
	return m.startBash(text)
}

// production reports a connection in the production group.
func (m Model) production() bool {
	for _, c := range m.conns {
		if c.Name == m.connName && m.connName != "" {
			return strings.EqualFold(c.Group, "production")
		}
	}
	return false
}

// bashAskKey answers the production question: y runs, anything else not.
func (m *Model) bashAskKey(k tea.KeyPressMsg) tea.Cmd {
	text := m.bashAsk
	m.bashAsk = ""
	if k.String() != "y" {
		m.message = "Not run."
		return nil
	}
	return m.startBash(text)
}

// startBash checks the text and prepares the environment, off the loop.
func (m *Model) startBash(text string) tea.Cmd {
	sw, readOnly, id := m.sw, !m.write, m.tab().id
	m.message = "Starting bash…"
	return func() tea.Msg {
		if err := script.Check(context.Background(), text); err != nil {
			return bashStartMsg{tab: id, err: fmt.Errorf("not run, bash says: %w", err)}
		}
		sh, err := sw.Shell(context.Background(), readOnly)
		if err != nil {
			return bashStartMsg{tab: id, err: fmt.Errorf("not run: %w", err)}
		}
		return bashStartMsg{tab: id, text: text, shell: sh}
	}
}

// bashStart runs the text once its environment is ready.
func (m *Model) bashStart(msg bashStartMsg) tea.Cmd {
	if msg.err != nil {
		m.message = m.st.err.Render(msg.err.Error())
		return nil
	}
	t := m.tabByID(msg.tab)
	if t == nil || m.bashRunning() {
		_ = msg.shell.Close()
		return nil
	}
	mode := "READ"
	if m.write {
		mode = "WRITE"
	}
	env := append(append([]string{}, msg.shell.Env...), "PGAPPNAME=pgterm-bash", "PAGER=cat", "PSQL_PAGER=cat")
	run, err := script.Start("bash", []string{"-c", msg.text, "bash-tab"}, env, "")
	if err != nil {
		_ = msg.shell.Close()
		m.message = m.st.err.Render("Not run: " + err.Error())
		return nil
	}
	t.result, t.err, t.widths, t.grid = db.Result{}, nil, nil, gridCursor{}
	m.bash = &bashRun{tab: t.id, mode: mode, started: time.Now(), run: run, shell: msg.shell, follow: true}
	m.message = ""
	return tea.Batch(m.bash.listen(), bashTick())
}

// bashTick redraws the running clock once a second.
func bashTick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return bashTickMsg{} })
}

type bashTickMsg struct{}

// listen waits for the run's next output, and takes whatever else is
// already there, so a fast run is drawn in batches.
func (b *bashRun) listen() tea.Cmd {
	run := b.run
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
					return bashOutputMsg{run: run, events: evs}
				}
				evs = append(evs, ev)
			default:
				return bashOutputMsg{run: run, events: evs}
			}
		}
		return bashOutputMsg{run: run, events: evs}
	}
}

// bashOutput adds what the run printed; at the end it closes what the run
// was given (the tunnel's port, the password file).
func (m *Model) bashOutput(msg bashOutputMsg) tea.Cmd {
	b := m.bash
	if b == nil || b.run != msg.run {
		return nil
	}
	for _, ev := range msg.events {
		b.lines = append(b.lines, ev.Lines...)
		b.partial = ev.Partial
		if ev.Done {
			b.done, b.exit, b.err, b.elapsed = true, ev.Exit, ev.Err, time.Since(b.started)
			b.partial = ""
		}
	}
	if over := len(b.lines) - maxBashLines; over > 0 {
		b.lines, b.dropped = b.lines[over:], b.dropped+over
		b.top = max(b.top-over, 0)
	}
	if !b.done {
		return b.listen()
	}
	_ = b.shell.Close()
	if b.tab != m.tab().id {
		m.message = "bash in " + m.bashTabName() + " ended: " + b.status()
	}
	return nil
}

// status is how the run ended, or that it runs.
func (b *bashRun) status() string {
	d := b.elapsed
	if !b.done {
		d = time.Since(b.started)
	}
	clock := fmt.Sprintf("%d:%02d", int(d.Minutes()), int(d.Seconds())%60)
	switch {
	case !b.done:
		return "running " + clock
	case b.err != nil:
		return "failed: " + b.err.Error()
	case b.stopping:
		return "stopped with ctrl+c · " + clock
	case b.exit < 0:
		return "killed · " + clock
	}
	return fmt.Sprintf("exit %d · %s", b.exit, clock)
}

// bashRunning reports a run that has not ended.
func (m Model) bashRunning() bool { return m.bash != nil && !m.bash.done }

// bashShown reports whether the current tab's output pane belongs to a run.
func (m Model) bashShown() bool { return m.bash != nil && m.bash.tab == m.tabs[m.cur].id }

// bashTabName names the run's tab, for messages.
func (m Model) bashTabName() string {
	for _, t := range m.tabs {
		if m.bash != nil && t.id == m.bash.tab {
			return "$ " + t.name
		}
	}
	return "a closed tab"
}

// bashPane draws the output, the end in view unless scrolled, with a
// footer: running or how it ended, and how many lines.
func (m Model) bashPane(width, height int) string {
	b := m.bash
	room := max(height-1, 1)
	lines := b.lines
	if b.partial != "" {
		lines = append(lines[:len(lines):len(lines)], b.partial)
	}
	top := b.top
	if b.follow || top > len(lines)-room {
		top = max(len(lines)-room, 0)
	}
	var out []string
	for _, l := range lines[top:min(top+room, len(lines))] {
		l = ansi.Truncate(strings.ReplaceAll(l, "\t", "    "), width, "…")
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "ERROR:") || strings.HasPrefix(t, "FATAL:") || strings.Contains(t, ": ERROR:") || strings.Contains(t, ": FATAL:") {
			l = m.st.err.Render(l)
		}
		out = append(out, l)
	}
	for len(out) < room {
		out = append(out, "")
	}
	foot := fmt.Sprintf("%s · %s · %d lines", b.mode, b.status(), len(lines)+b.dropped)
	switch {
	case b.dropped > 0:
		foot += fmt.Sprintf(" · %d earlier lines dropped", b.dropped)
	case !b.done && b.follow:
		foot += " · following"
	case !b.done:
		foot += " · paused: G follows"
	}
	style := m.st.dim
	if b.done && (b.exit != 0 || b.err != nil) {
		style = m.st.err
	}
	return lipgloss.JoinVertical(lipgloss.Left, append(out, style.Render(ansi.Truncate(" "+foot, width, "…")))...)
}

// bashKey scrolls the output pane.
func (m *Model) bashKey(key string) tea.Cmd {
	b := m.bash
	_, out := m.split()
	page := max(out/2, 1)
	lines := len(b.lines)
	if b.partial != "" {
		lines++
	}
	from := b.top
	if b.follow {
		from = max(lines-(out-1), 0)
	}
	switch key {
	case "ctrl+k", "esc":
		m.focus = paneEditor
	case "j", "down":
		b.top, b.follow = min(from+1, max(lines-1, 0)), false
	case "k", "up":
		b.top, b.follow = max(from-1, 0), false
	case "ctrl+d":
		b.top, b.follow = min(from+page, max(lines-1, 0)), false
	case "ctrl+u":
		b.top, b.follow = max(from-page, 0), false
	case "g":
		b.top, b.follow = 0, false
	case "G":
		b.follow = true
	case "f":
		m.full = !m.full
	}
	return nil
}

// stopBash is ctrl+c on a run: SIGINT to its whole group (psql cancels its
// query), and SIGKILL a second later if it has not ended: psql catches
// SIGINT, so a loop would otherwise go on to the next database.
func (m *Model) stopBash() tea.Cmd {
	b := m.bash
	b.stopping = true
	_ = b.run.Interrupt()
	m.message = "Stopping bash…"
	run := b.run
	return tea.Tick(killAfter, func(time.Time) tea.Msg { return bashKillMsg{run: run} })
}

func (m *Model) bashKill(msg bashKillMsg) {
	if m.bash != nil && m.bash.run == msg.run && !m.bash.done {
		_ = msg.run.Kill()
	}
}

// endBash kills a running run and closes what it was given: pgterm is
// leaving.
func (m *Model) endBash() {
	if !m.bashRunning() {
		return
	}
	_ = m.bash.run.Kill()
	_ = m.bash.shell.Close()
}

// bashClock is the status bar's marker while a run goes on.
func (m Model) bashClock() string {
	if !m.bashRunning() {
		return ""
	}
	d := time.Since(m.bash.started)
	return m.st.write.Render(fmt.Sprintf("BASH %d:%02d", int(d.Minutes()), int(d.Seconds())%60)) + " "
}
