// Package tui is pgterm's screen: a SQL editor on top, output below.
// It composes no SQL; it only hands the editor's text to the database.
package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/editor"
	"github.com/2SSK/pgterm/internal/sqltext"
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

type queryDoneMsg struct {
	result  db.Result
	err     error
	elapsed time.Duration
	note    string
}

type tickMsg struct{}

// chrome is the lines outside the panes: top line, status bar, message line.
const chrome = 3

type Model struct {
	db    database
	label string
	ed    editor.Editor
	focus pane
	full  bool // output covers the editor

	running bool
	started time.Time

	result  db.Result
	widths  []int
	err     error
	elapsed time.Duration
	outTop  int    // first result row shown
	outKey  string // pending first key of "gg" in the output
	message string

	width, height int

	// ctrlEnter is true once the terminal reports key disambiguation (kitty
	// keyboard protocol). Without it, Ctrl+Enter arrives as a plain Enter.
	ctrlEnter bool
}

// New builds the screen for one session. label names it in the status bar.
func New(d database, label string) Model {
	return Model{db: d, label: label, ed: editor.New()}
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
		if m.focus == paneEditor {
			m.ed.Paste(msg.Content)
		}

	case queryDoneMsg:
		m.running = false
		m.result, m.err, m.elapsed = msg.result, msg.err, msg.elapsed
		m.widths = colWidths(m.result)
		m.outTop = 0
		m.message = msg.note
		var pgErr *pgconn.PgError
		if errors.As(msg.err, &pgErr) && pgErr.Code == "25006" {
			m.message = "Write refused: this session is read-only."
		}

	case tickMsg:
		if m.running {
			cmd = tick()
		}

	case tea.KeyboardEnhancementsMsg:
		m.ctrlEnter = msg.SupportsKeyDisambiguation()

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	}

	m.layout()
	return m, cmd
}

func (m *Model) key(k tea.KeyPressMsg) tea.Cmd {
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
	if m.ed.Key(k) == editor.Run {
		return m.run()
	}
	return nil
}

func (m *Model) outputKey(key string) {
	pending := m.outKey
	m.outKey = ""
	_, out := m.split()
	page := max(visibleRows(out)/2, 1)

	switch key {
	case "ctrl+k", "esc":
		m.focus, m.full = paneEditor, false
	case "f":
		m.full = !m.full
	case "j", "down":
		m.outTop++
	case "k", "up":
		m.outTop--
	case "ctrl+d":
		m.outTop += page
	case "ctrl+u":
		m.outTop -= page
	case "G":
		m.outTop = len(m.result.Rows)
	case "g":
		if pending == "g" {
			m.outTop = 0
		} else {
			m.outKey = "g"
		}
	}
}

// layout pushes sizes and focus into the editor and keeps the output scroll
// in range.
func (m *Model) layout() {
	ed, out := m.split()
	if ed > 0 { // a hidden editor keeps its size and scroll
		m.ed.SetSize(m.width, ed)
	}
	m.ed.SetFocused(m.focus == paneEditor)
	m.outTop = min(max(m.outTop, 0), max(len(m.result.Rows)-visibleRows(out), 0))
}

// target returns the SQL a run key would send: the visual selection when
// there is one, else the statement under the cursor.
func (m Model) target() (sql string, statements int) {
	value := m.ed.Value()
	if s, e, ok := m.ed.Selection(); ok {
		sel := value[s:e]
		return sel, len(sqltext.Split(sel))
	}
	st, ok := sqltext.At(sqltext.Split(value), m.ed.Offset())
	if !ok {
		return "", 0
	}
	return value[st.Start:st.End], 1
}

// run starts the target SQL off the event loop. One connection means one
// query at a time, so the key is ignored while a query runs.
func (m *Model) run() tea.Cmd {
	sql, n := m.target()
	if m.running || n == 0 {
		return nil
	}
	m.running = true
	m.started = time.Now()
	m.message = ""

	d := m.db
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
		return queryDoneMsg{result: res, err: err, elapsed: time.Since(start), note: note}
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
		return 0, max(m.height-2, 1)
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
	switch {
	case m.focus == paneOutput:
		return "j/k scroll · gg/G top/bottom · f full size · ctrl+k editor"
	case m.ed.Mode() == editor.Insert:
		return "esc normal · " + run + " run"
	case m.ed.Mode() == editor.Normal:
		return "i insert · enter run · v/V select · ctrl+j output · ctrl+c quit"
	default:
		return run + " run selection · d delete · esc cancel"
	}
}

// output is what the lower pane shows, fitted to width × height.
func (m Model) output(width, height int) string {
	switch {
	case m.running:
		return dimStyle.Render(fmt.Sprintf("running… %.1fs", time.Since(m.started).Seconds()))
	case m.err != nil:
		return errStyle.Render(errorText(m.err))
	case len(m.result.Columns) > 0:
		return grid(m.result, m.widths, width, height, m.outTop, m.elapsed)
	default:
		return m.result.Tag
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
	if _, _, sel := m.ed.Selection(); sel {
		return editor.Highlight{}
	}
	stmts := sqltext.Split(m.ed.Value())
	st, ok := sqltext.At(stmts, m.ed.Offset())
	return editor.Highlight{Start: st.Start, End: st.End, On: ok, DimOthers: len(stmts) > 1}
}

func (m Model) topLine() string {
	name := m.label[strings.LastIndex(m.label, "/")+1:]
	left := lipgloss.NewStyle().Underline(true).Render("1:" + name)
	right := dimStyle.Render("READ")
	gap := max(m.width-ansi.StringWidth(left)-ansi.StringWidth(right), 1)
	return left + strings.Repeat(" ", gap) + right
}

func (m Model) statusLine() string {
	mode := m.ed.Mode().String()
	if m.focus == paneOutput {
		mode = "OUTPUT"
	}
	return ansi.Truncate(dimStyle.Render("scratch · ")+mode+dimStyle.Render(" · "+m.label), m.width, "…")
}

func (m Model) View() tea.View {
	ed, out := m.split()
	pane := lipgloss.NewStyle().Width(m.width).Height(out).MaxHeight(out)

	parts := []string{m.topLine()}
	if !m.full {
		parts = append(parts, m.ed.View(m.highlight()), m.statusLine())
	}
	msg := m.message
	if msg == "" {
		msg = dimStyle.Render(m.hint())
	}
	parts = append(parts, pane.Render(m.output(m.width, out)), ansi.Truncate(msg, m.width, "…"))

	v := tea.NewView(lipgloss.JoinVertical(lipgloss.Left, parts...))
	v.AltScreen = true
	if m.focus == paneEditor && !m.full && ed > 0 {
		x, y := m.ed.ScreenCursor()
		c := tea.NewCursor(x, y+1) // below the top line
		if m.ed.Mode() == editor.Insert {
			c.Shape = tea.CursorBar
		}
		v.Cursor = c
	}
	return v
}
