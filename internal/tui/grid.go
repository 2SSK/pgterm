package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
)

// maxColWidth caps a column; longer values are cut with "…".
const maxColWidth = 36

// cell renders one value. SQL NULL is a dim word; an empty string stays blank;
// a literal "NULL" string is plain text, so the three never look alike.
func (st styles) cell(v []byte) string {
	if v == nil {
		return st.null.Render("NULL")
	}
	s := strings.NewReplacer("\r\n", "↵", "\n", "↵", "\r", "↵", "\t", " ").Replace(string(v))
	return ansi.Truncate(s, maxColWidth, "…")
}

// colWidths sizes each column once per result, so widths stay put while the
// user scrolls.
func (st styles) colWidths(res db.Result) []int {
	w := make([]int, len(res.Columns))
	for i, c := range res.Columns {
		w[i] = min(ansi.StringWidth(c), maxColWidth)
	}
	for _, row := range res.Rows {
		for i := range w {
			if i < len(row) {
				w[i] = max(w[i], ansi.StringWidth(st.cell(row[i])))
			}
		}
	}
	return w
}

// visibleRows is how many result rows fit in an output pane of height h:
// the header, its rule and the footer take three lines.
func visibleRows(h int) int {
	return max(h-3, 1)
}

// grid draws rows [top, top+visible) of a result into at most height lines
// of at most width cells. The last line states the row count, the time, and
// which rows are shown when not all fit.
func (st styles) grid(res db.Result, widths []int, width, height, top int, elapsed time.Duration) string {
	n := visibleRows(height)
	top = min(max(top, 0), len(res.Rows))
	end := min(top+n, len(res.Rows))

	rows := make([][]string, 0, end-top)
	for _, r := range res.Rows[top:end] {
		row := make([]string, len(res.Columns))
		for j := range res.Columns {
			if j < len(r) {
				row[j] = st.cell(r[j])
			}
		}
		rows = append(rows, row)
	}

	t := table.New().
		Border(lipgloss.NormalBorder()).
		BorderTop(false).BorderBottom(false).BorderLeft(false).BorderRight(false).
		BorderStyle(st.border).
		Headers(res.Columns...).
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			s := lipgloss.NewStyle()
			if col < len(widths) {
				s = s.Width(widths[col]).MaxWidth(widths[col])
			}
			if row == table.HeaderRow {
				s = s.Inherit(st.header)
			}
			return s
		})

	lines := strings.Split(t.String(), "\n")
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], width, "…")
	}

	footer := fmt.Sprintf("%d rows · %s", len(res.Rows), elapsed.Round(time.Millisecond))
	if len(res.Rows) == 1 {
		footer = "1 row · " + elapsed.Round(time.Millisecond).String()
	}
	if top > 0 || end < len(res.Rows) {
		footer += fmt.Sprintf(" · rows %d–%d", top+1, end)
	}
	return strings.Join(append(lines, st.dim.Render(footer)), "\n")
}
