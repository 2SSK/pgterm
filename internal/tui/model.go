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
)

type database interface {
	Query(ctx context.Context, sql string) (db.Result, error)
	Batch(ctx context.Context, sql string) (db.Result, error)
}

type pane int

const (
	paneEditor pane = iota
	paneOutput
)

// tab is one editor and the last result run from it.
type tab struct {
	id      int
	ed      editor.Editor
	result  db.Result
	widths  []int
	err     error
	elapsed time.Duration
	outTop  int // first result row shown
}

type queryDoneMsg struct {
	tab     int // tab id
	result  db.Result
	err     error
	elapsed time.Duration
	note    string
}

type tickMsg struct{}

type flashEndMsg struct{ tab, seq int }

// chrome is the lines outside the panes: status bar and message line.
const chrome = 2

const flashTime = 150 * time.Millisecond

type Model struct {
	db    database
	label string
	st    styles

	tabs   []tab
	cur    int // index into tabs
	nextID int

	focus pane
	full  bool // output covers the editor

	running    bool
	runningTab int // tab id
	started    time.Time

	cmdline   textinput.Model
	cmdActive bool

	outKey  string // pending first key of "gg" in the output
	message string

	width, height int

	// ctrlEnter is true once the terminal reports key disambiguation (kitty
	// keyboard protocol). Without it, Ctrl+Enter arrives as a plain Enter.
	ctrlEnter bool
}

// New builds the screen for one session. label names it in the status bar.
func New(d database, label string) Model {
	ti := textinput.New()
	ti.Prompt = ":"
	ti.SetVirtualCursor(false) // the terminal's own cursor, like the editor
	m := Model{db: d, label: label, st: newStyles(theme.TokyoNight()), cmdline: ti}
	m.openTab(0)
	return m
}

// openTab inserts a new empty tab at index i and makes it current.
func (m *Model) openTab(i int) {
	ed := editor.New()
	ed.SetStyles(m.st.editor)
	m.nextID++
	t := tab{id: m.nextID, ed: ed}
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
			t.outTop = 0
		}
		m.message = msg.note
		var pgErr *pgconn.PgError
		if errors.As(msg.err, &pgErr) && pgErr.Code == "25006" {
			m.message = "Write refused: this session is read-only."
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
	}

	m.layout()
	return m, cmd
}

func (m *Model) key(k tea.KeyPressMsg) tea.Cmd {
	if m.cmdActive {
		return m.cmdKey(k)
	}
	switch k.String() {
	case "ctrl+c":
		return tea.Quit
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

// execute runs an ex command. Names follow vim, with its abbreviations.
func (m *Model) execute(line string) tea.Cmd {
	switch line {
	case "":
		return nil
	case "q", "quit", "q!", "quit!", "qa", "qall", "qa!", "wq", "x":
		return tea.Quit
	case "tabnew", "tabe", "tabedit":
		m.openTab(m.cur + 1)
		m.focus = paneEditor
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

func (m *Model) outputKey(key string) {
	pending := m.outKey
	m.outKey = ""
	_, out := m.split()
	page := max(visibleRows(out)/2, 1)
	t := m.tab()

	switch key {
	case "ctrl+k", "esc":
		m.focus, m.full = paneEditor, false
	case "f":
		m.full = !m.full
	case "j", "down":
		t.outTop++
	case "k", "up":
		t.outTop--
	case "ctrl+d":
		t.outTop += page
	case "ctrl+u":
		t.outTop -= page
	case "G":
		t.outTop = len(t.result.Rows)
	case "g":
		if pending == "g" {
			t.outTop = 0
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
		t.outTop = min(max(t.outTop, 0), max(len(t.result.Rows)-visibleRows(out), 0))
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
	m.running, m.runningTab = true, m.tab().id
	m.started = time.Now()
	m.message = ""

	d, id := m.db, m.tab().id
	query := func() tea.Msg {
		start := time.Now()
		var (
			res  db.Result
			err  error
			note string
		)
		if n > 1 {
			res, err = d.Batch(context.Background(), sql)
			note = fmt.Sprintf("%d statements ran · last result shown", n)
		} else {
			res, err = d.Query(context.Background(), sql)
		}
		return queryDoneMsg{tab: id, result: res, err: err, elapsed: time.Since(start), note: note}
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
		return "j/k scroll · gg/G top/bottom · f full size · ctrl+k editor"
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
		return m.st.grid(t.result, t.widths, width, height, t.outTop, t.elapsed)
	default:
		return t.result.Tag
	}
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
	for i := range m.tabs {
		label := fmt.Sprintf(" %d ", i+1)
		if i == m.cur {
			left += m.st.tabCurrent.Render(label)
		} else {
			left += m.st.tabOther.Render(label)
		}
	}
	right := m.st.status.Render(ed.Pending()+" ") + m.st.read.Render("READ")

	room := max(m.width-ansi.StringWidth(left)-ansi.StringWidth(right), 0)
	mid := ansi.Truncate(" "+m.label, room, "…")
	mid += strings.Repeat(" ", room-ansi.StringWidth(mid))
	return ansi.Truncate(left+m.st.status.Render(mid)+right, m.width, "")
}

func (m Model) View() tea.View {
	ed, out := m.split()
	pane := lipgloss.NewStyle().Width(m.width).Height(out).MaxHeight(out)
	t := m.tabs[m.cur]

	var parts []string
	if !m.full {
		parts = append(parts, t.ed.View(m.highlight()))
	}
	parts = append(parts, m.statusLine(), pane.Render(m.output(m.width, out)))

	switch {
	case m.cmdActive:
		parts = append(parts, m.cmdline.View())
	case m.message != "":
		parts = append(parts, ansi.Truncate(m.message, m.width, "…"))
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
		c := tea.NewCursor(x, y)
		if t.ed.Mode() == editor.Insert {
			c.Shape = tea.CursorBar
		}
		v.Cursor = c
	}
	return v
}
