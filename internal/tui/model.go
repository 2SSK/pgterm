// Package tui is pgterm's screen: a SQL editor on top, output below, tabs of
// both, and a vim-style command line. It composes no SQL; it only hands the
// editor's text to the database.
package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/editor"
	"github.com/2SSK/pgterm/internal/sqltext"
	"github.com/2SSK/pgterm/internal/theme"
	"github.com/2SSK/pgterm/internal/workspace"
)

type database interface {
	Query(ctx context.Context, sql string) (db.Result, error)
	Batch(ctx context.Context, sql string) (db.Result, error)
	Cancel(ctx context.Context) error
	SetWrite(ctx context.Context, write bool) error
	Begin(ctx context.Context) error
	Commit(ctx context.Context) (string, error)
	Rollback(ctx context.Context) error
	TxStatus() db.TxStatus
}

// saver keeps a connection's tabs between runs.
type saver interface {
	Save(workspace.Workspace) error
}

type pane int

const (
	paneEditor pane = iota
	paneOutput
)

// tab is one editor and the last result run from it.
type tab struct {
	id      int
	name    string
	ed      editor.Editor
	result  db.Result
	widths  []int
	err     error
	elapsed time.Duration
	grid    gridCursor
}

type queryDoneMsg struct {
	tab     int // tab id
	result  db.Result
	err     error
	elapsed time.Duration
	note    string
	tx      db.TxStatus
}

// controlMsg ends a session command (:rw, :ro, :commit, :rollback).
type controlMsg struct {
	note  string
	write bool // the access mode after it
	tx    db.TxStatus
	err   error
}

type cancelSentMsg struct{ err error }

type txTickMsg struct{}

type tickMsg struct{}

type flashEndMsg struct{ tab, seq int }

// saveTickMsg fires saveDelay after a change; only the latest one saves.
type saveTickMsg struct{ gen int }

type savedMsg struct{ err error }

// chrome is the lines outside the panes: tab bar, status bar, message line.
const chrome = 3

const (
	flashTime = 150 * time.Millisecond
	saveDelay = time.Second
)

type Model struct {
	db        database
	label     string
	st        styles
	store     saver // nil: tabs are not saved
	saveGen   int
	saveAfter time.Duration // quiet time before saving

	tabs   []tab
	cur    int // index into tabs
	nextID int

	focus pane
	full  bool // output covers the editor

	running    bool
	runningTab int // tab id; 0 while a session command runs
	started    time.Time

	write   bool        // the session allows writes (:rw)
	tx      db.TxStatus // after the last statement
	txStart time.Time

	cmdline   textinput.Model
	cmdActive bool

	outKey  string // pending first key of "gg" in the output
	message string

	width, height int

	// ctrlEnter is true once the terminal reports key disambiguation (kitty
	// keyboard protocol). Without it, Ctrl+Enter arrives as a plain Enter.
	ctrlEnter bool
}

// New builds the screen for one session. label names it in the status bar;
// ws is the saved tabs to restore, and store (may be nil) saves them.
func New(d database, label string, ws workspace.Workspace, store saver) Model {
	ti := textinput.New()
	ti.Prompt = ":"
	ti.SetVirtualCursor(false) // the terminal's own cursor, like the editor
	m := Model{db: d, label: label, st: newStyles(theme.TokyoNight()), cmdline: ti, store: store, saveAfter: saveDelay, tx: db.TxIdle}
	for i, t := range ws.Tabs {
		m.openTab(i, t.Name)
		m.tab().ed.SetValue(t.SQL)
	}
	if len(m.tabs) == 0 {
		m.openTab(0, "")
	}
	m.cur = min(max(ws.Current, 0), len(m.tabs)-1)
	return m
}

// Workspace is the tabs to save: their names and SQL, and which is current.
func (m Model) Workspace() workspace.Workspace {
	ws := workspace.Workspace{Current: m.cur}
	for _, t := range m.tabs {
		ws.Tabs = append(ws.Tabs, workspace.Tab{Name: t.name, SQL: t.ed.Value()})
	}
	return ws
}

func sameWorkspace(a, b workspace.Workspace) bool {
	if a.Current != b.Current || len(a.Tabs) != len(b.Tabs) {
		return false
	}
	for i := range a.Tabs {
		if a.Tabs[i] != b.Tabs[i] {
			return false
		}
	}
	return true
}

// openTab inserts a new empty tab at index i and makes it current. An empty
// name becomes "Query N".
func (m *Model) openTab(i int, name string) {
	ed := editor.New()
	ed.SetStyles(m.st.editor)
	m.nextID++
	if name == "" {
		name = fmt.Sprintf("Query %d", m.nextID)
	}
	t := tab{id: m.nextID, name: name, ed: ed}
	m.tabs = append(m.tabs[:i], append([]tab{t}, m.tabs[i:]...)...)
	m.cur = i
}

func (m *Model) tab() *tab { return &m.tabs[m.cur] }

func (m *Model) tabByID(id int) *tab {
	for i := range m.tabs {
		if m.tabs[i].id == id {
			return &m.tabs[i]
		}
	}
	return nil
}

func (m Model) Init() tea.Cmd {
	return nil
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var before workspace.Workspace
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		before = m.Workspace()
	}

	cmd := m.update(msg)
	m.layout()

	if before.Tabs != nil && m.store != nil && !sameWorkspace(before, m.Workspace()) {
		m.saveGen++
		gen := m.saveGen
		cmd = tea.Batch(cmd, tea.Tick(m.saveAfter, func(time.Time) tea.Msg { return saveTickMsg{gen} }))
	}
	return m, cmd
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		cmd = m.key(msg)

	case tea.PasteMsg:
		switch {
		case m.cmdActive:
			m.cmdline, cmd = m.cmdline.Update(msg)
		case m.focus == paneEditor:
			m.tab().ed.Paste(msg.Content)
		}

	case queryDoneMsg:
		m.running = false
		if t := m.tabByID(msg.tab); t != nil {
			t.result, t.err, t.elapsed = msg.result, msg.err, msg.elapsed
			t.widths = m.st.colWidths(t.result)
			t.grid = gridCursor{}
		}
		m.message = msg.note
		var pgErr *pgconn.PgError
		if errors.As(msg.err, &pgErr) {
			switch pgErr.Code {
			case "25006":
				m.message = "Write refused: this session is read-only. :rw allows writes."
			case "57014":
				m.message = "Query cancelled."
			}
		}
		cmd = m.setTx(msg.tx)

	case controlMsg:
		m.running = false
		m.write = msg.write
		m.message = msg.note
		if msg.err != nil {
			m.message = m.st.err.Render(errorText(msg.err))
		}
		cmd = m.setTx(msg.tx)

	case cancelSentMsg:
		if msg.err != nil {
			m.message = m.st.err.Render(msg.err.Error())
		}

	case txTickMsg:
		if m.tx != db.TxIdle {
			cmd = txTick()
		}

	case flashEndMsg:
		if t := m.tabByID(msg.tab); t != nil {
			t.ed.EndFlash(msg.seq)
		}

	case tickMsg:
		if m.running {
			cmd = tick()
		}

	case tea.KeyboardEnhancementsMsg:
		m.ctrlEnter = msg.SupportsKeyDisambiguation()

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.cmdline.SetWidth(max(msg.Width-2, 1))

	case saveTickMsg:
		if msg.gen == m.saveGen && m.store != nil {
			store, ws := m.store, m.Workspace()
			cmd = func() tea.Msg { return savedMsg{err: store.Save(ws)} }
		}

	case savedMsg:
		if msg.err != nil {
			m.message = m.st.err.Render("Tabs not saved: " + msg.err.Error())
		}
	}
	return cmd
}

func (m *Model) key(k tea.KeyPressMsg) tea.Cmd {
	if m.cmdActive {
		return m.cmdKey(k)
	}
	switch k.String() {
	case "ctrl+c":
		return m.interrupt()
	case "ctrl+enter", "ctrl+r":
		return m.run()
	}
	if m.focus == paneOutput {
		m.outputKey(k.String())
		return nil
	}
	if k.String() == "ctrl+j" {
		m.focus = paneOutput
		return nil
	}
	m.message = ""
	t := m.tab()
	switch t.ed.Key(k) {
	case editor.Run:
		return m.run()
	case editor.Command:
		if mode := t.ed.Mode(); mode == editor.Visual || mode == editor.VisualLine {
			t.ed.Key(tea.KeyPressMsg{Code: tea.KeyEscape})
		}
		m.cmdActive = true
		m.cmdline.SetValue("")
		return m.cmdline.Focus()
	case editor.TabNext:
		m.cur = (m.cur + 1) % len(m.tabs)
	case editor.TabPrev:
		m.cur = (m.cur + len(m.tabs) - 1) % len(m.tabs)
	case editor.TabGoto:
		if n := t.ed.Count(); n >= 1 && n <= len(m.tabs) {
			m.cur = n - 1
		}
	case editor.Yanked:
		id, seq := t.id, t.ed.FlashSeq()
		return tea.Tick(flashTime, func(time.Time) tea.Msg { return flashEndMsg{tab: id, seq: seq} })
	}
	return nil
}

// interrupt is Ctrl+C: cancel the running query, else quit as :q does.
func (m *Model) interrupt() tea.Cmd {
	switch {
	case m.running && m.runningTab != 0:
		m.message = "Cancelling…"
		d := m.db
		return func() tea.Msg { return cancelSentMsg{err: d.Cancel(context.Background())} }
	case m.running:
		return nil // a :commit or :rollback is in flight; let it finish
	}
	return m.quit(false)
}

// quit leaves pgterm unless a transaction is open; force discards it (the
// server rolls back when the connection closes).
func (m *Model) quit(force bool) tea.Cmd {
	if m.tx != db.TxIdle && !force {
		m.message = m.st.err.Render("Open transaction: :commit or :rollback first (:q! discards it).")
		return nil
	}
	return tea.Quit
}

func (m *Model) cmdKey(k tea.KeyPressMsg) tea.Cmd {
	switch k.String() {
	case "esc", "ctrl+c":
		m.closeCmdline()
		return nil
	case "enter":
		line := strings.TrimSpace(m.cmdline.Value())
		m.closeCmdline()
		return m.execute(line)
	case "backspace":
		if m.cmdline.Value() == "" { // vim leaves the command line
			m.closeCmdline()
			return nil
		}
	}
	var cmd tea.Cmd
	m.cmdline, cmd = m.cmdline.Update(k)
	return cmd
}

func (m *Model) closeCmdline() {
	m.cmdActive = false
	m.cmdline.Blur()
}

// execute runs an ex command. Names follow vim, with its abbreviations;
// :tabname is pgterm's own.
func (m *Model) execute(line string) tea.Cmd {
	name, arg, _ := strings.Cut(line, " ")
	arg = strings.TrimSpace(arg)
	switch name {
	case "":
		return nil
	case "q", "quit", "qa", "qall", "wq", "x":
		return m.quit(false)
	case "q!", "quit!", "qa!", "qall!":
		return m.quit(true)
	case "rw", "ro":
		return m.setAccess(name == "rw")
	case "commit", "rollback":
		return m.endTransaction(name == "commit")
	case "tabnew", "tabe", "tabedit":
		m.openTab(m.cur+1, arg)
		m.focus = paneEditor
	case "tabname":
		if arg == "" {
			m.message = m.st.err.Render(":tabname needs a name")
			return nil
		}
		m.tab().name = arg
	case "tabc", "tabclose", "tabc!", "tabclose!":
		m.closeTab()
	case "tabn", "tabnext":
		m.cur = (m.cur + 1) % len(m.tabs)
	case "tabp", "tabprevious", "tabN", "tabNext":
		m.cur = (m.cur + len(m.tabs) - 1) % len(m.tabs)
	case "tabo", "tabonly":
		if m.running && m.runningTab != m.tab().id {
			m.message = m.st.err.Render("A query is running in another tab.")
			return nil
		}
		m.tabs = []tab{*m.tab()}
		m.cur = 0
	default:
		m.message = m.st.err.Render("Not a command: " + line)
	}
	return nil
}

// control runs a session command off the event loop. Like a query it holds
// the one connection, so nothing else may run meanwhile.
func (m *Model) control(f func(d database) controlMsg) tea.Cmd {
	if m.running {
		m.message = m.st.err.Render("A query is running: wait or Ctrl+C.")
		return nil
	}
	m.running, m.runningTab = true, 0
	d := m.db
	return func() tea.Msg { return f(d) }
}

func (m *Model) setAccess(write bool) tea.Cmd {
	if m.tx != db.TxIdle {
		m.message = m.st.err.Render("Access mode needs an idle session: :commit or :rollback first.")
		return nil
	}
	return m.control(func(d database) controlMsg {
		ctx := context.Background()
		if err := d.SetWrite(ctx, write); err != nil {
			return controlMsg{write: !write, tx: d.TxStatus(), err: err}
		}
		note := "Read-only session."
		if write {
			note = "Writes allowed. Each change runs in a transaction: :commit or :rollback."
		}
		return controlMsg{note: note, write: write, tx: d.TxStatus()}
	})
}

func (m *Model) endTransaction(commit bool) tea.Cmd {
	switch {
	case m.tx == db.TxIdle:
		m.message = "No transaction is open."
		return nil
	case commit && m.tx == db.TxFailed:
		m.message = m.st.err.Render("Failed transaction: only :rollback works now.")
		return nil
	}
	write := m.write
	return m.control(func(d database) controlMsg {
		ctx := context.Background()
		if !commit {
			err := d.Rollback(ctx)
			return controlMsg{note: "Rolled back. Nothing was saved.", write: write, tx: d.TxStatus(), err: err}
		}
		tag, err := d.Commit(ctx)
		note := "Committed."
		if tag == "ROLLBACK" {
			note = "Rolled back: the transaction had failed."
		}
		return controlMsg{note: note, write: write, tx: d.TxStatus(), err: err}
	})
}

// setTx records the server's transaction state and starts the header timer
// when a transaction opens.
func (m *Model) setTx(s db.TxStatus) tea.Cmd {
	opened := m.tx == db.TxIdle && s != db.TxIdle
	m.tx = s
	if !opened {
		return nil
	}
	m.txStart = time.Now()
	return txTick()
}

func txTick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return txTickMsg{} })
}

func (m *Model) closeTab() {
	switch {
	case len(m.tabs) == 1:
		m.message = m.st.err.Render("Cannot close the last tab. :q quits.")
	case m.running && m.runningTab == m.tab().id:
		m.message = m.st.err.Render("A query is running in this tab.")
	default:
		m.tabs = append(m.tabs[:m.cur], m.tabs[m.cur+1:]...)
		m.cur = min(m.cur, len(m.tabs)-1)
	}
}

// outputKey moves the grid's cell cursor; layout() then scrolls to it.
func (m *Model) outputKey(key string) {
	pending := m.outKey
	m.outKey = ""
	_, out := m.split()
	page := max(visibleRows(out)/2, 1)
	g := &m.tab().grid

	switch key {
	case "ctrl+k", "esc":
		m.focus, m.full = paneEditor, false
	case "f":
		m.full = !m.full
	case "j", "down":
		g.row++
	case "k", "up":
		g.row--
	case "h", "left":
		g.col--
	case "l", "right":
		g.col++
	case "0", "home":
		g.col = 0
	case "$", "end":
		g.col = len(m.tab().result.Columns) - 1
	case "ctrl+d":
		g.row += page
	case "ctrl+u":
		g.row -= page
	case "G":
		g.row = len(m.tab().result.Rows) - 1
	case "g":
		if pending == "g" {
			g.row = 0
		} else {
			m.outKey = "g"
		}
	}
}

// layout pushes sizes and focus into every tab's editor and keeps the output
// scroll in range.
func (m *Model) layout() {
	ed, out := m.split()
	for i := range m.tabs {
		t := &m.tabs[i]
		if ed > 0 { // a hidden editor keeps its size and scroll
			t.ed.SetSize(m.width, ed)
		}
		t.ed.SetFocused(i == m.cur && m.focus == paneEditor && !m.cmdActive)
		t.grid = fitCursor(t.grid, len(t.result.Rows), t.widths, m.width, out)
	}
}

// target returns the SQL a run key would send: the visual selection when
// there is one, else the statement under the cursor.
func (m Model) target() (sql string, statements int) {
	ed := m.tabs[m.cur].ed
	value := ed.Value()
	if s, e, ok := ed.Selection(); ok {
		sel := value[s:e]
		return sel, len(sqltext.Split(sel))
	}
	st, ok := sqltext.At(sqltext.Split(value), ed.Offset())
	if !ok {
		return "", 0
	}
	return value[st.Start:st.End], 1
}

// run starts the target SQL off the event loop. One connection means one
// query at a time, across all tabs.
func (m *Model) run() tea.Cmd {
	if m.running {
		if m.runningTab != m.tab().id {
			m.message = "A query is still running in another tab."
		}
		return nil
	}
	sql, n := m.target()
	if n == 0 {
		return nil
	}
	// Q1: VACUUM and friends cannot run in a transaction block, so they never
	// get pgterm's BEGIN and are refused while one is open.
	noTx := n == 1 && sqltext.NoTransaction(sql)
	if noTx && m.tx != db.TxIdle {
		m.message = m.st.err.Render("This statement cannot run inside a transaction: :commit or :rollback first.")
		return nil
	}
	// D1: in write mode the first statement opens a transaction, unless the
	// SQL manages transactions itself.
	begin := m.write && m.tx == db.TxIdle && !noTx && !sqltext.TransactionControl(sql)

	m.running, m.runningTab = true, m.tab().id
	m.started = time.Now()
	m.message = ""

	d, id := m.db, m.tab().id
	query := func() tea.Msg {
		ctx := context.Background()
		start := time.Now()
		done := queryDoneMsg{tab: id}
		if begin {
			if err := d.Begin(ctx); err != nil {
				done.err, done.tx = err, d.TxStatus()
				return done
			}
		}
		if n > 1 {
			done.result, done.err = d.Batch(ctx, sql)
			done.note = fmt.Sprintf("%d statements ran · last result shown", n)
		} else {
			done.result, done.err = d.Query(ctx, sql)
		}
		done.elapsed, done.tx = time.Since(start), d.TxStatus()
		return done
	}
	return tea.Batch(query, tick())
}

func tick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

// split returns the editor and output heights: 70/30 of what the chrome
// leaves, or everything for the output when it is full size.
func (m Model) split() (editor, output int) {
	if m.full {
		return 0, max(m.height-chrome, 1)
	}
	body := max(m.height-chrome, 2)
	editor = max(body*70/100, 1)
	return editor, body - editor
}

func (m Model) hint() string {
	run := "ctrl+r"
	if m.ctrlEnter {
		run = "ctrl+enter"
	}
	switch mode := m.tabs[m.cur].ed.Mode(); {
	case m.focus == paneOutput:
		return "hjkl move · gg/G first/last row · 0/$ first/last column · f full size · ctrl+k editor"
	case mode == editor.Insert:
		return "esc normal · " + run + " run"
	case mode == editor.Normal:
		return "i insert · enter run · v/V select · :tabnew · gt next tab · ctrl+j output"
	default:
		return run + " run selection · y yank · d delete · esc cancel"
	}
}

// output is what the lower pane shows for the current tab.
func (m Model) output(width, height int) string {
	t := m.tabs[m.cur]
	switch {
	case m.running && m.runningTab == t.id:
		return m.st.dim.Render(fmt.Sprintf("running… %.1fs", time.Since(m.started).Seconds()))
	case t.err != nil:
		return m.st.err.Render(errorText(t.err))
	case len(t.result.Columns) > 0:
		return m.st.grid(gridView{
			res: t.result, widths: t.widths, width: width, height: height,
			cur: t.grid, focused: m.focus == paneOutput, elapsed: t.elapsed,
		})
	default:
		return t.result.Tag
	}
}

// cellLine is the selected cell in full, for the message line: the grid
// cuts long values.
func (m Model) cellLine() string {
	t := m.tabs[m.cur]
	g := t.grid
	var v []byte
	if row := t.result.Rows[g.row]; g.col < len(row) {
		v = row[g.col]
	}
	text := m.st.null.Render("NULL")
	if v != nil {
		text = strings.NewReplacer("\r\n", "↵", "\n", "↵", "\r", "↵", "\t", " ").Replace(string(v))
	}
	return m.st.header.Render(t.result.Columns[g.col]+": ") + text
}

func errorText(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return fmt.Sprintf("%s %s %s", pgErr.Severity, pgErr.Code, pgErr.Message)
	}
	return "error: " + err.Error()
}

func (m Model) highlight() editor.Highlight {
	ed := m.tabs[m.cur].ed
	if _, _, sel := ed.Selection(); sel {
		return editor.Highlight{}
	}
	stmts := sqltext.Split(ed.Value())
	st, ok := sqltext.At(stmts, ed.Offset())
	return editor.Highlight{Start: st.Start, End: st.End, On: ok, DimOthers: len(stmts) > 1}
}

// tabBar draws the tabs as pages across the top. When they overflow, tabs
// are dropped from the side away from the current one.
func (m Model) tabBar() string {
	labels := make([]string, len(m.tabs))
	for i, t := range m.tabs {
		if i == m.cur {
			labels[i] = m.st.tabCurrent.Render(" " + t.name + " ")
		} else {
			labels[i] = m.st.tabOther.Render(" " + t.name + " ")
		}
	}
	sep := m.st.border.Render("│")
	width := func(from, to int) int {
		w := 0
		for _, l := range labels[from:to] {
			w += ansi.StringWidth(l) + 1
		}
		return w
	}
	from, to := 0, len(labels)
	for width(from, to) > m.width && to-from > 1 {
		if m.cur-from > to-1-m.cur {
			from++
		} else {
			to--
		}
	}
	bar := strings.Join(labels[from:to], sep) + sep
	if from > 0 {
		bar = m.st.dim.Render("‹") + bar
	}
	if to < len(labels) {
		bar += m.st.dim.Render("›")
	}
	return ansi.Truncate(bar, m.width, "")
}

// statusLine is the band between editor and output: the mode block, the
// tabs, the session, a half-typed command and the access mode.
func (m Model) statusLine() string {
	ed := m.tabs[m.cur].ed
	word, bg := ed.Mode().String(), m.st.theme.Normal
	switch {
	case m.cmdActive:
		word = "COMMAND"
	case m.focus == paneOutput:
		word, bg = "OUTPUT", m.st.theme.Output
	case ed.Mode() == editor.Insert:
		bg = m.st.theme.Insert
	case ed.Mode() == editor.Visual || ed.Mode() == editor.VisualLine:
		bg = m.st.theme.Visual
	}
	left := m.st.mode.Background(bg).Render(word)
	right := m.st.status.Render(ed.Pending()+" ") + m.accessText()

	room := max(m.width-ansi.StringWidth(left)-ansi.StringWidth(right), 0)
	mid := ansi.Truncate(" "+m.label, room, "…")
	mid += strings.Repeat(" ", room-ansi.StringWidth(mid))
	return ansi.Truncate(left+m.st.status.Render(mid)+right, m.width, "")
}

// accessText is the right end of the status bar: the transaction, if any,
// then the access mode. Each state is a word, never colour alone.
func (m Model) accessText() string {
	s := ""
	switch m.tx {
	case db.TxOpen:
		d := time.Since(m.txStart).Truncate(time.Second)
		s = m.st.write.Render(fmt.Sprintf("TRANSACTION %02d:%02d", int(d.Minutes()), int(d.Seconds())%60))
	case db.TxFailed:
		s = m.st.failed.Render("FAILED TRANSACTION")
	}
	if m.write {
		return s + m.st.write.Render("WRITE")
	}
	return s + m.st.read.Render("READ")
}

func (m Model) View() tea.View {
	ed, out := m.split()
	pane := lipgloss.NewStyle().Width(m.width).Height(out).MaxHeight(out)
	t := m.tabs[m.cur]

	parts := []string{m.tabBar()}
	if !m.full {
		parts = append(parts, t.ed.View(m.highlight()))
	}
	parts = append(parts, m.statusLine(), pane.Render(m.output(m.width, out)))

	switch {
	case m.cmdActive:
		parts = append(parts, m.cmdline.View())
	case m.message != "":
		parts = append(parts, ansi.Truncate(m.message, m.width, "…"))
	case m.focus == paneOutput && len(t.result.Columns) > 0 && len(t.result.Rows) > 0:
		parts = append(parts, ansi.Truncate(m.cellLine(), m.width, "…"))
	default:
		parts = append(parts, ansi.Truncate(m.st.dim.Render(m.hint()), m.width, "…"))
	}

	v := tea.NewView(lipgloss.JoinVertical(lipgloss.Left, parts...))
	v.AltScreen = true
	v.BackgroundColor = m.st.theme.Bg
	v.ForegroundColor = m.st.theme.Fg
	switch {
	case m.cmdActive:
		if c := m.cmdline.Cursor(); c != nil {
			c.Y = m.height - 1 // the message line
			c.Shape = tea.CursorBar
			v.Cursor = c
		}
	case m.focus == paneEditor && !m.full && ed > 0:
		x, y := t.ed.ScreenCursor()
		c := tea.NewCursor(x, y+1) // below the tab bar
		if t.ed.Mode() == editor.Insert {
			c.Shape = tea.CursorBar
		}
		v.Cursor = c
	}
	return v
}
