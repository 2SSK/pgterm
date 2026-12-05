// Package tui is pgterm's screen: a SQL editor on top, output below.
// It composes no SQL; it only hands the editor's text to the database.
package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/db"
)

type database interface {
	Query(ctx context.Context, sql string) (db.Result, error)
}

type queryDoneMsg struct {
	result db.Result
	err    error
}

type Model struct {
	db      database
	input   textarea.Model
	running bool
	result  db.Result
	err     error
	width   int
	height  int

	// ctrlEnter is true once the terminal reports key disambiguation (kitty
	// keyboard protocol). Without it, Ctrl+Enter arrives as a plain Enter.
	ctrlEnter bool
}

func New(d database) Model {
	ti := textarea.New()
	ti.Placeholder = "SQL…"
	ti.ShowLineNumbers = true
	ti.Focus()
	return Model{db: d, input: ti}
}

func (m Model) Init() tea.Cmd {
	return nil
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c":
			return m, tea.Quit
		case "ctrl+enter", "ctrl+r":
			return m.run()
		}

	case queryDoneMsg:
		m.running = false
		m.result, m.err = msg.result, msg.err
		return m, nil

	case tea.KeyboardEnhancementsMsg:
		m.ctrlEnter = msg.SupportsKeyDisambiguation()
		return m, nil

	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		editor, _ := m.split()
		m.input.SetWidth(msg.Width)
		m.input.SetHeight(editor)

	case tea.BackgroundColorMsg:
		m.input.SetStyles(textarea.DefaultStyles(msg.IsDark()))
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// run starts the editor's SQL off the event loop. One connection means one
// query at a time, so the key is ignored while a query runs.
func (m Model) run() (tea.Model, tea.Cmd) {
	sql := m.input.Value()
	if m.running || strings.TrimSpace(sql) == "" {
		return m, nil
	}
	m.running = true
	d := m.db
	return m, func() tea.Msg {
		res, err := d.Query(context.Background(), sql)
		return queryDoneMsg{result: res, err: err}
	}
}

// split returns the editor and output heights: 70/30 of the screen minus
// the hint line.
func (m Model) split() (editor, output int) {
	body := max(m.height-1, 2)
	editor = max(body*70/100, 1)
	return editor, body - editor
}

func (m Model) hint() string {
	run := "ctrl+r"
	if m.ctrlEnter {
		run = "ctrl+enter"
	}
	return run + " run · ctrl+c quit"
}

// output is what the lower pane shows, fitted to width × height.
func (m Model) output(width, height int) string {
	switch {
	case m.running:
		return dimStyle.Render("running…")
	case m.err != nil:
		return errStyle.Render(errorText(m.err))
	case len(m.result.Columns) > 0:
		return grid(m.result, width, height)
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

func (m Model) View() tea.View {
	_, out := m.split()
	pane := lipgloss.NewStyle().Width(m.width).Height(out).MaxHeight(out)

	v := tea.NewView(lipgloss.JoinVertical(lipgloss.Left,
		m.input.View(),
		pane.Render(m.output(m.width, out)),
		dimStyle.Render(m.hint()),
	))
	v.AltScreen = true
	return v
}
