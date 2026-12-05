package tui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
)

// maxColWidth caps a column; longer values are cut with "…".
const maxColWidth = 36

// gridCursor is the selected cell and the scroll position: top is the first
// row shown, left the first column.
type gridCursor struct {
	row, col  int
	top, left int
}

type gridView struct {
	res     db.Result
	widths  []int
	width   int
	height  int
	cur     gridCursor
	focused bool
	elapsed time.Duration
}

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

func gutterWidth(rows int) int {
	return len(strconv.Itoa(max(rows, 1)))
}

// colsFit counts the columns, starting at left, that fit whole in width.
// It is at least 1, so a column wider than the pane still shows.
func colsFit(widths []int, left, width, gutter int) int {
	avail := width - (gutter + 2)
	n := 0
	for i := left; i < len(widths); i++ {
		need := widths[i] + 3 // "│ " + value + " "
		if avail < need {
			break
		}
		avail -= need
		n++
	}
	return max(n, 1)
}

// fitCursor clamps the cursor to the result and scrolls so it is visible.
func fitCursor(c gridCursor, rows int, widths []int, width, height int) gridCursor {
	c.row = min(max(c.row, 0), max(rows-1, 0))
	c.col = min(max(c.col, 0), max(len(widths)-1, 0))

	n := visibleRows(height)
	if c.row < c.top {
		c.top = c.row
	}
	if c.row >= c.top+n {
		c.top = c.row - n + 1
	}
	c.top = min(max(c.top, 0), max(rows-n, 0))

	if c.col < c.left {
		c.left = c.col
	}
	g := gutterWidth(rows)
	for c.left < c.col && c.col >= c.left+colsFit(widths, c.left, width, g) {
		c.left++
	}
	return c
}

// grid draws a result as a sheet of exactly height lines: header, rule, the
// visible rows, blank filler, and a footer with count, time and position.
func (st styles) grid(v gridView) string {
	res, c := v.res, v.cur
	rows := len(res.Rows)
	g := gutterWidth(rows)
	n := visibleRows(v.height)
	bar := st.border.Render("│")

	// line joins a gutter and cells from column c.left onwards.
	line := func(gutter string, cell func(col int) string) string {
		var b strings.Builder
		b.WriteString(gutter)
		for col := c.left; col < len(res.Columns); col++ {
			b.WriteString(bar)
			b.WriteString(cell(col))
			if ansi.StringWidth(b.String()) > v.width {
				break
			}
		}
		return ansi.Truncate(b.String(), v.width, "")
	}
	pad := func(s string, w int) string {
		return " " + s + strings.Repeat(" ", max(w-ansi.StringWidth(s), 0)) + " "
	}

	out := make([]string, 0, v.height)
	out = append(out, line(strings.Repeat(" ", g+2), func(col int) string {
		return st.header.Render(pad(ansi.Truncate(res.Columns[col], maxColWidth, "…"), v.widths[col]))
	}))
	out = append(out, ansi.Truncate(st.border.Render(strings.Repeat("─", g+2)+ruleCells(v.widths[c.left:])), v.width, ""))

	for r := c.top; r < min(c.top+n, rows); r++ {
		num := fmt.Sprintf(" %*d ", g, r+1)
		if v.focused && r == c.row {
			num = st.editor.CursorLineNr.Render(num)
		} else {
			num = st.editor.LineNr.Render(num)
		}
		row := res.Rows[r]
		out = append(out, line(num, func(col int) string {
			var val []byte
			if col < len(row) {
				val = row[col]
			}
			s := pad(st.cell(val), v.widths[col])
			if v.focused && r == c.row && col == c.col {
				return st.cursorCell.Render(ansi.Strip(s))
			}
			return s
		}))
	}
	for len(out) < v.height-1 {
		out = append(out, "")
	}
	out = append(out, st.dim.Render(ansi.Truncate(footer(res, c, v.elapsed), v.width, "…")))
	return strings.Join(out, "\n")
}

func ruleCells(widths []int) string {
	var b strings.Builder
	for _, w := range widths {
		b.WriteString("┼")
		b.WriteString(strings.Repeat("─", w+2))
	}
	return b.String()
}

func footer(res db.Result, c gridCursor, elapsed time.Duration) string {
	rows := len(res.Rows)
	s := fmt.Sprintf("%d rows · %s", rows, elapsed.Round(time.Millisecond))
	if rows == 1 {
		s = "1 row · " + elapsed.Round(time.Millisecond).String()
	}
	if rows > 0 && c.col < len(res.Columns) {
		s += fmt.Sprintf(" · row %d/%d · col %d/%d %s", c.row+1, rows, c.col+1, len(res.Columns), res.Columns[c.col])
	}
	return s
}
