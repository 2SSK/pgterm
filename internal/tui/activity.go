package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
)

// Monitor is a second session used only to watch the server: the main one
// may be busy with the very query to cancel, and inside a transaction
// pg_stat_activity would be a frozen snapshot.
type Monitor interface {
	Activity(ctx context.Context) ([]db.Backend, error)
	CancelBackend(ctx context.Context, pid int) (bool, error)
	TerminateBackend(ctx context.Context, pid int) (bool, error)
	Catalog(ctx context.Context) (db.Catalog, error) // for completion
	Close(ctx context.Context) error
}

// activityRefresh is how often the window reads pg_stat_activity, as
// pg_activity does by default.
const activityRefresh = 2 * time.Second

// activityWindow shows the server's processes as a sheet (space a),
// refreshed every 2 s while it is open.
type activityWindow struct {
	open      bool
	all       bool // every process, idle and the server's own too
	mon       Monitor
	list      []db.Backend
	res       db.Result // what the sheet shows, built from list
	pids      []int     // the pid of each row of res
	cur       gridCursor
	filter    textinput.Model
	filtering bool
	busy      bool // a read or a signal is in flight on mon
	gen       int  // ticks from an earlier opening are ignored
	confirm   *signal
	view      activityView // a window over the sheet: none, the cell or the process
	viewTop   int          // first line of that window shown
	err       string
	updated   time.Time
}

// activityView is what is open over the sheet.
type activityView int

const (
	viewNone    activityView = iota
	viewCell                 // ⏎: the selected cell in full
	viewProcess              // x: every field of the process and its full query
)

// signal is a cancel or terminate waiting for y/n.
type signal struct {
	pid       int
	terminate bool
}

type (
	monitorOpenedMsg struct {
		mon Monitor
		gen int
		err error
	}
	activityMsg struct {
		list []db.Backend
		gen  int
		err  error
	}
	activityTickMsg struct{ gen int }
	signalledMsg    struct {
		note string
		err  error
	}
)

// activityColumns: what identifies a process and what it is doing first,
// so the query is on screen; where it comes from after.
var activityColumns = []string{"pid", "type", "state", "duration", "transaction", "query", "wait", "user", "database", "application", "client", "connected"}

func newActivityWindow() activityWindow {
	ti := textinput.New()
	ti.Prompt = ""
	ti.SetVirtualCursor(false)
	return activityWindow{filter: ti}
}

// openActivity opens the window and, off the update loop, the monitor
// session.
func (m *Model) openActivity() tea.Cmd {
	if m.sw == nil {
		m.message = m.st.err.Render("Live queries are not available.")
		return nil
	}
	a := &m.act
	a.gen++
	a.open, a.busy, a.list, a.confirm, a.err, a.view = true, true, nil, nil, "", viewNone
	a.updated = time.Time{}
	a.all, a.filtering, a.cur = false, false, gridCursor{}
	a.filter.SetValue("")
	m.activityRows()
	sw, gen := m.sw, a.gen
	return func() tea.Msg {
		mon, err := sw.Monitor(context.Background())
		return monitorOpenedMsg{mon: mon, gen: gen, err: err}
	}
}

func (m *Model) closeActivity() tea.Cmd {
	a := &m.act
	a.open, a.confirm, a.view, a.filtering = false, nil, viewNone, false
	a.gen++
	a.filter.Blur()
	mon := a.mon
	a.mon, a.list = nil, nil
	if mon == nil {
		return nil
	}
	return func() tea.Msg {
		_ = mon.Close(context.Background())
		return nil
	}
}

// readActivity reads pg_stat_activity once.
func (m *Model) readActivity() tea.Cmd {
	a := &m.act
	if a.mon == nil || a.busy {
		return nil
	}
	a.busy = true
	mon, gen := a.mon, a.gen
	return func() tea.Msg {
		list, err := mon.Activity(context.Background())
		return activityMsg{list: list, gen: gen, err: err}
	}
}

func (m *Model) activityUpdate(msg tea.Msg) tea.Cmd {
	a := &m.act
	switch msg := msg.(type) {
	case monitorOpenedMsg:
		if msg.gen != a.gen || !a.open {
			if msg.mon != nil {
				return func() tea.Msg { _ = msg.mon.Close(context.Background()); return nil }
			}
			return nil
		}
		if msg.err != nil {
			a.busy, a.err = false, "No second session: "+errorText(msg.err)
			return nil
		}
		a.mon, a.busy = msg.mon, false
		return m.readActivity()
	case activityMsg:
		if msg.gen != a.gen {
			return nil
		}
		a.busy = false
		if msg.err != nil {
			a.err = errorText(msg.err)
		} else {
			a.list, a.err, a.updated = msg.list, "", time.Now()
			m.activityRows()
		}
		gen := a.gen
		return tea.Tick(activityRefresh, func(time.Time) tea.Msg { return activityTickMsg{gen} })
	case activityTickMsg:
		if msg.gen != a.gen || !a.open || a.busy {
			return nil
		}
		return m.readActivity()
	case signalledMsg:
		a.busy = false
		if msg.err != nil {
			a.err = errorText(msg.err)
		} else {
			m.message = msg.note
		}
		return m.readActivity()
	}
	return nil
}

// activityRows builds the sheet from the last read: only sessions running
// or inside a transaction unless all; then the filter. The selected process
// stays selected across refreshes.
func (m *Model) activityRows() {
	a := &m.act
	keep := -1
	if a.cur.row < len(a.pids) {
		keep = a.pids[a.cur.row]
	}
	own := m.db.PID()
	q := strings.ToLower(strings.TrimSpace(a.filter.Value()))
	// No types: the header shows names only, and an empty field is blank,
	// not NULL: these are not SQL values.
	res := db.Result{Columns: activityColumns, Types: make([]string, len(activityColumns))}
	a.pids = nil
	for _, b := range a.list {
		if !a.all && b.State != "active" && !strings.HasPrefix(b.State, "idle in transaction") {
			continue
		}
		pid := strconv.Itoa(b.PID)
		if b.PID == own {
			pid += " ●" // this pgterm, where it is always on screen
		}
		cells := []string{pid, b.Type, b.State,
			activityAge(b.QueryAge, b.State == "active"), activityAge(b.XactAge, b.XactAge > 0), b.Query,
			b.Wait, b.User, b.Database, b.Application, b.Client, activityAge(b.Age, true)}
		if q != "" && !strings.Contains(strings.ToLower(strings.Join(cells, " ")), q) {
			continue
		}
		row := make([][]byte, len(cells))
		for i, c := range cells {
			row[i] = []byte(c)
		}
		res.Rows = append(res.Rows, row)
		a.pids = append(a.pids, b.PID)
	}
	a.res = res
	a.cur.row = min(a.cur.row, max(len(a.pids)-1, 0))
	for i, pid := range a.pids {
		if pid == keep {
			a.cur.row = i
		}
	}
}

// activityQuery is the query's column in the sheet.
const activityQuery = 5

// activityGiveWay is the order the other columns narrow in when the line
// is short: what says least about what a process is doing first.
var activityGiveWay = []int{9, 6, 10, 1, 8, 7, 11, 4, 3, 2, 0} // application, wait, client, type, database, user, connected, transaction, duration, state, pid

// activityWidths fits every column into width, so nothing scrolls sideways.
// The query, the column people read, gets what the others leave, up to its
// longest; when that is too little, the other columns narrow, least telling
// first. A value cut with … is whole in the ⏎ view of its cell.
func (m Model) activityWidths(width int) []int {
	res := m.act.res
	w := m.st.colWidths(res)
	const queryMin, floor = 30, 6
	longest := 0
	for _, row := range res.Rows[:min(len(res.Rows), widthSample)] {
		longest = max(longest, ansi.StringWidth(preview(string(row[activityQuery]))))
	}
	room := width - gutterWidth(len(res.Rows)) - colGap*len(w)
	others := func() int {
		s := 0
		for i, cw := range w {
			if i != activityQuery {
				s += cw
			}
		}
		return s
	}
	// The query may take up to half the line from the others: enough to
	// read most statements whole, while every other column stays readable.
	want := min(max(longest, w[activityQuery]), max(queryMin, room/2))
	for _, i := range activityGiveWay {
		for room-others() < want && w[i] > floor {
			w[i]--
		}
	}
	w[activityQuery] = max(min(max(w[activityQuery], longest), room-others()), 1)
	return w
}

// activityAge is a duration for the sheet; "" (drawn as NULL) when it does
// not apply.
func activityAge(d time.Duration, applies bool) string {
	if !applies {
		return ""
	}
	return shortAge(d)
}

// shortAge is a duration in at most two units: 8s, 3m04s, 2h05m, 3d4h.
func shortAge(d time.Duration) string {
	s := int(d.Seconds())
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	case s < 86400:
		return fmt.Sprintf("%dh%02dm", s/3600, s%3600/60)
	}
	return fmt.Sprintf("%dd%dh", s/86400, s%86400/3600)
}

func (m *Model) activityKey(k tea.KeyPressMsg) tea.Cmd {
	a := &m.act
	key := k.String()
	switch {
	case a.confirm != nil:
		c := *a.confirm
		a.confirm = nil
		if key == "y" {
			return m.sendSignal(c)
		}
		return nil
	case a.view != viewNone:
		switch key {
		case "esc", "q", "enter", "x":
			a.view = viewNone
		case "j", "down":
			a.viewTop++
		case "k", "up":
			a.viewTop--
		case "y":
			if a.view == viewProcess {
				return m.copyActivityQuery()
			}
			return m.copyActivityCell()
		}
		return nil
	case a.filtering:
		switch key {
		case "esc":
			a.filter.SetValue("")
			fallthrough
		case "enter":
			a.filtering = false
			a.filter.Blur()
			m.activityRows()
			return nil
		}
		cmd := updateInput(&a.filter, k)
		a.cur.row = 0
		m.activityRows()
		return cmd
	}
	a.err = ""
	pid := -1
	if a.cur.row < len(a.pids) {
		pid = a.pids[a.cur.row]
	}
	rows, cols := len(a.res.Rows), len(a.res.Columns)
	switch key {
	case "esc", "ctrl+c", "q":
		return m.closeActivity()
	case "/":
		a.filtering = true
		return a.filter.Focus()
	case "tab", "shift+tab":
		a.all = !a.all
		m.activityRows()
	case "j", "down":
		a.cur.row = min(a.cur.row+1, max(rows-1, 0))
	case "k", "up":
		a.cur.row = max(a.cur.row-1, 0)
	case "h", "left":
		a.cur.col = max(a.cur.col-1, 0)
	case "l", "right":
		a.cur.col = min(a.cur.col+1, cols-1)
	case "0", "home":
		a.cur.col = 0
	case "$", "end":
		a.cur.col = cols - 1
	case "g":
		a.cur.row = 0
	case "G":
		a.cur.row = max(rows-1, 0)
	case "enter":
		if _, ok := cellValue(a.res, a.cur); ok {
			a.view, a.viewTop = viewCell, 0
		}
	case "x":
		if a.cur.row < rows {
			a.view, a.viewTop = viewProcess, 0
		}
	case "y":
		return m.copyActivityCell()
	case "Y":
		m.askRowCopy(m.activityRow(), 0)
	case "t":
		return m.activityToTab(pid)
	case "c", "K":
		switch {
		case pid < 0:
		case pid == m.db.PID() && key == "c":
			a.err = "That is this pgterm: ctrl+c cancels its query."
		case pid == m.db.PID():
			a.err = "That is this pgterm's own session: :qa ends it."
		default:
			a.confirm = &signal{pid: pid, terminate: key == "K"}
		}
	}
	return nil
}

// activityToTab copies a process's query into a new tab, to read or
// EXPLAIN it.
func (m *Model) activityToTab(pid int) tea.Cmd {
	for _, b := range m.act.list {
		if b.PID == pid && strings.TrimSpace(b.Query) != "" && !strings.HasPrefix(b.Query, "<") {
			cmd := m.closeActivity()
			m.openTab(m.cur+1, "")
			m.tab().ed.SetValue(b.Query)
			m.focus = paneEditor
			return cmd
		}
	}
	m.act.err = "No query to open."
	return nil
}

func (m *Model) copyActivityCell() tea.Cmd {
	v, ok := cellValue(m.act.res, m.act.cur)
	if !ok || len(v) == 0 {
		m.message = "The cell is empty: nothing to copy."
		return nil
	}
	m.message = "Sent the cell to the terminal clipboard."
	return tea.SetClipboard(string(v))
}

func (m *Model) copyActivityQuery() tea.Cmd {
	a := m.act
	if a.cur.row >= len(a.res.Rows) || len(a.res.Rows[a.cur.row][activityQuery]) == 0 {
		m.message = "This process has no query to copy."
		return nil
	}
	m.message = "Sent the query to the terminal clipboard."
	return tea.SetClipboard(string(a.res.Rows[a.cur.row][activityQuery]))
}

// activityRow is the selected process as a one-row result to copy, its
// pid without the ● that marks this pgterm.
func (m Model) activityRow() db.Result {
	a := m.act
	res := db.Result{Columns: a.res.Columns, Types: a.res.Types}
	if a.cur.row < len(a.res.Rows) {
		row := append([][]byte{}, a.res.Rows[a.cur.row]...)
		row[0] = []byte(strings.TrimSuffix(string(row[0]), " ●"))
		res.Rows = [][][]byte{row}
	}
	return res
}

// processText is the selected process in full: one line per field, then
// the whole query, for the x view.
func (m Model) processText() (title, text string) {
	a := m.act
	row := a.res.Rows[a.cur.row]
	nameW := 0
	for _, c := range activityColumns {
		nameW = max(nameW, len(c))
	}
	var b strings.Builder
	for i, c := range activityColumns {
		if i == activityQuery || i == 0 {
			continue
		}
		fmt.Fprintf(&b, "%s  %s\n", fit(c, nameW, false), row[i])
	}
	b.WriteString("\nquery\n" + string(row[activityQuery]))
	return m.st.header.Render("pid " + string(row[0])), b.String()
}

// sendSignal cancels a query or ends a session, then reads the list again.
func (m *Model) sendSignal(s signal) tea.Cmd {
	a := &m.act
	if a.mon == nil {
		return nil
	}
	a.busy = true
	mon := a.mon
	return func() tea.Msg {
		ctx := context.Background()
		var (
			sent bool
			err  error
		)
		if s.terminate {
			sent, err = mon.TerminateBackend(ctx, s.pid)
		} else {
			sent, err = mon.CancelBackend(ctx, s.pid)
		}
		switch {
		case err != nil:
			return signalledMsg{err: err}
		case !sent:
			return signalledMsg{note: fmt.Sprintf("pid %d is gone: nothing to signal.", s.pid)}
		case s.terminate:
			return signalledMsg{note: fmt.Sprintf("Ended session %d: its transaction, if any, rolled back.", s.pid)}
		}
		return signalledMsg{note: fmt.Sprintf("Asked pid %d to cancel its query.", s.pid)}
	}
}

const activityKeys = "⏎ view · x process · y copy · Y copy row · t to a tab · c cancel query · K end session · / filter · tab %s · esc close"

// activityBox draws the window: the sheet in a frame, the question or an
// error in the bottom border. It returns where the filter's cursor goes,
// or -1.
func (m Model) activityBox() (box string, cx, cy int) {
	a := m.act
	w, h := pickerSize(m.width, m.height)
	inner := w - 4
	title := m.st.header.Render("Active") + m.st.frameLine.Render(" ─ ") + m.st.dim.Render("All processes")
	if a.all {
		title = m.st.dim.Render("Active") + m.st.frameLine.Render(" ─ ") + m.st.header.Render("All processes")
	}
	filter := m.st.dim.Render("/ filter")
	if a.filtering || a.filter.Value() != "" {
		filter = m.st.header.Render("/ " + a.filter.Value())
	}

	var body []string
	switch {
	case a.mon == nil && a.err == "":
		body = []string{m.st.dim.Render("Opening a second session…")}
	case len(a.res.Rows) == 0 && !a.updated.IsZero():
		empty := "No other session is running a query or holding a transaction. tab shows every process."
		if a.all || a.filter.Value() != "" {
			empty = "No process matches."
		}
		body = []string{m.st.dim.Render(empty)}
	default:
		widths := m.activityWidths(inner)
		cur := fitCursor(a.cur, len(a.res.Rows), widths, inner, h-2)
		status := fmt.Sprintf(" %d processes · live, every %ds · ● this pgterm", len(a.res.Rows), int(activityRefresh.Seconds()))
		if len(a.res.Rows) > 0 {
			status += fmt.Sprintf(" · row %d of %d", cur.row+1, len(a.res.Rows))
		}
		grid := m.st.grid(gridView{res: a.res, widths: widths, width: inner, height: h - 2, cur: cur, focused: true, status: status})
		body = strings.Split(grid, "\n")
	}

	other := "all"
	if a.all {
		other = "active"
	}
	hint := m.st.dim.Render(fmt.Sprintf(activityKeys, other))
	switch {
	case a.confirm != nil && a.confirm.terminate:
		hint = m.st.warn.Render(fmt.Sprintf("End session %d? Its transaction rolls back and its client is cut off.", a.confirm.pid)) + " y ends it · any other key keeps it"
	case a.confirm != nil:
		hint = m.st.warn.Render(fmt.Sprintf("Cancel the query of pid %d?", a.confirm.pid)) + " y cancels · any other key keeps it"
	case a.err != "":
		hint = m.st.err.Render(a.err)
	case a.filtering:
		hint = m.st.dim.Render("⏎ keep the filter · esc clear it")
	}
	box = m.st.frame(w, h, title, filter, hint, "", body)
	if !a.filtering {
		return box, -1, 0
	}
	cx = w - 2
	return box, cx, 0
}
