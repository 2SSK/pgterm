package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
)

var (
	nullStyle = lipgloss.NewStyle().Faint(true).Italic(true)
	dimStyle  = lipgloss.NewStyle().Faint(true)
	errStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true)
)

// cell renders one value. SQL NULL is a dim word; an empty string stays blank;
// a literal "NULL" string is plain text, so the three never look alike.
func cell(v []byte) string {
	if v == nil {
		return nullStyle.Render("NULL")
	}
	s := string(v)
	s = strings.NewReplacer("\r\n", "↵", "\n", "↵", "\r", "↵", "\t", " ").Replace(s)
	return s
}

// grid draws a result into at most height lines of at most width cells.
// The last line always states the row count, and says when rows are hidden.
func grid(res db.Result, width, height int) string {
	if height < 2 {
		height = 2
	}

	rows := make([][]string, len(res.Rows))
	for i, r := range res.Rows {
		row := make([]string, len(res.Columns))
		for j := range res.Columns {
			if j < len(r) {
				row[j] = cell(r[j])
			}
		}
		rows[i] = row
	}

	t := table.New().
		Border(lipgloss.NormalBorder()).
		BorderTop(false).BorderBottom(false).BorderLeft(false).BorderRight(false).
		BorderStyle(dimStyle).
		Headers(res.Columns...).
		Rows(rows...)

	lines := strings.Split(t.String(), "\n")
	room := height - 1
	shown := len(lines)
	if shown > room {
		shown = room
	}
	for i := 0; i < shown; i++ {
		lines[i] = ansi.Truncate(lines[i], width, "…")
	}

	footer := fmt.Sprintf("%d rows", len(res.Rows))
	if len(res.Rows) == 1 {
		footer = "1 row"
	}
	if hidden := len(lines) - shown; hidden > 0 {
		footer += fmt.Sprintf(" · %d lines not shown", hidden)
	}

	return strings.Join(append(lines[:shown], dimStyle.Render(footer)), "\n")
}
