package tui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
)

const (
	maxColWidth = 36 // longer values are cut with "…"
	colGap      = 2  // spaces between columns: the sheet has no rules
)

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
	// status replaces the footer's count and time, as the activity window
	// does; its keys are then in the window's border.
	status string
}

// numeric types are right-aligned, as in a spreadsheet.
var numeric = map[string]bool{
	"int2": true, "int4": true, "int8": true, "numeric": true,
	"float4": true, "float8": true, "oid": true, "money": true,
}

func isNumeric(res db.Result, col int) bool {
	return col < len(res.Types) && numeric[res.Types[col]]
}

// cellText is a value as one line; the column's width cuts it. NULL is
// reported separately so it can be drawn as a dim word: an empty string
// stays blank and the text "NULL" stays plain, so the three never look
// alike.
func (st styles) cellText(v []byte) (text string, null bool) {
	if v == nil {
		return st.nullText, true
	}
	return strings.NewReplacer("\r\n", "↵", "\n", "↵", "\r", "↵", "\t", " ").Replace(string(v)), false
}

// headerText is a column's name and type, as drawn in the header.
func headerText(res db.Result, col int) (name, typ string) {
	name = res.Columns[col]
	if col < len(res.Types) {
		typ = res.Types[col]
	}
	return name, typ
}

// colWidths sizes each column once per result, so widths stay put while the
// user scrolls. A column fits its header (name and type) and its values, up
// to the cap.
// widthSample is how many rows colWidths measures.
const widthSample = 1000

func (st styles) colWidths(res db.Result) []int {
	w := make([]int, len(res.Columns))
	for i := range res.Columns {
		name, typ := headerText(res, i)
		w[i] = ansi.StringWidth(name) + 1 + ansi.StringWidth(typ)
	}
	// The first rows decide the widths: measuring every cell of a large
	// result would freeze the screen (10 s for 250,000 rows). A wider value
	// further down is cut with … like any long value; ⏎ shows it whole.
	for _, row := range res.Rows[:min(len(res.Rows), widthSample)] {
		for i := range w {
			if i < len(row) {
				text, _ := st.cellText(row[i])
				w[i] = max(w[i], ansi.StringWidth(text))
			}
		}
	}
	for i := range w {
		w[i] = min(w[i], maxColWidth)
	}
	return w
}

// visibleRows is how many result rows fit in an output pane of height h:
// the header and the footer take one line each.
func visibleRows(h int) int {
	return max(h-2, 1)
}

func gutterWidth(rows int) int {
	return len(strconv.Itoa(max(rows, 1))) + 3 // " 12  "
}

// colsFit counts the columns, starting at left, that fit whole in width.
// It is at least 1, so a column wider than the pane still shows.
func colsFit(widths []int, left, width, gutter int) int {
	avail := width - gutter
	n := 0
	for i := left; i < len(widths); i++ {
		need := widths[i] + colGap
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
	for c.left < c.col && c.col >= c.left+colsFit(widths, c.left, width, g+pinnedWidth(widths, c.left+1)) {
		c.left++
	}
	return c
}

// frozenMax caps the first column while it is pinned, so a wide first
// column cannot crowd out the rest.
const frozenMax = 20

// pinnedWidth is the room the first column takes when the view starts at
// column left: scrolled right, it stays pinned on the left so every row
// keeps its identity (usually an id); otherwise nothing.
func pinnedWidth(widths []int, left int) int {
	if left <= 0 || len(widths) == 0 {
		return 0
	}
	return min(widths[0], frozenMax) + colGap + 1 // " │ " instead of the gap
}

// line builds one full-width row of the sheet. Every segment carries the
// row's background, so stripes and the cursor band run edge to edge.
type line struct {
	b  strings.Builder
	w  int
	bg color.Color
}

func (l *line) add(s string, style lipgloss.Style) {
	if l.bg != nil {
		style = style.Background(l.bg)
	}
	l.b.WriteString(style.Render(s))
	l.w += ansi.StringWidth(s)
}

// addOwn adds a segment that keeps its own background (the cursor cell).
func (l *line) addOwn(s string, style lipgloss.Style) {
	l.b.WriteString(style.Render(s))
	l.w += ansi.StringWidth(s)
}

func (l *line) String(width int) string {
	if l.w < width {
		l.add(strings.Repeat(" ", width-l.w), lipgloss.NewStyle())
	}
	return ansi.Truncate(l.b.String(), width, "")
}

// fit cuts s to w cells and pads it, on the left when right-aligned.
func fit(s string, w int, right bool) string {
	s = ansi.Truncate(s, w, "…")
	pad := strings.Repeat(" ", max(w-ansi.StringWidth(s), 0))
	if right {
		return pad + s
	}
	return s + pad
}

// grid draws a result as a sheet of exactly height lines: a header of names
// and types, striped rows that span the full width, blank filler, and a
// footer with the count, the time and, when focused, the keys.
func (st styles) grid(v gridView) string {
	res, c := v.res, v.cur
	rows := len(res.Rows)
	g := gutterWidth(rows)
	n := visibleRows(v.height)
	gap := strings.Repeat(" ", colGap)

	// Scrolled right, the first column stays pinned on the left, cut to
	// frozenMax, with a rule after it.
	widths := v.widths
	pinned := c.left > 0 && len(widths) > 0
	if pinned {
		widths = append([]int{}, v.widths...)
		widths[0] = min(widths[0], frozenMax)
	}
	var cols []int
	used := g
	if pinned {
		cols = append(cols, 0)
		used += pinnedWidth(v.widths, c.left)
	}
	for col := c.left; col < len(res.Columns) && used < v.width; col++ {
		cols = append(cols, col)
		used += widths[col] + colGap
	}
	after := func(col int, l *line) {
		if pinned && col == 0 {
			l.add(" ", lipgloss.NewStyle())
			l.add("│", st.border)
			l.add(" ", lipgloss.NewStyle())
			return
		}
		l.add(gap, lipgloss.NewStyle())
	}

	out := make([]string, 0, v.height)

	var h line
	h.add(strings.Repeat(" ", g), lipgloss.NewStyle())
	for _, col := range cols {
		name, typ := headerText(res, col)
		w := widths[col]
		name = ansi.Truncate(name, w, "…")
		rest := w - ansi.StringWidth(name)
		h.add(name, st.header)
		if rest > 1 && typ != "" {
			typ = ansi.Truncate(typ, rest-1, "…")
			h.add(" "+typ, st.dim)
			rest -= 1 + ansi.StringWidth(typ)
		}
		h.add(strings.Repeat(" ", rest), lipgloss.NewStyle())
		after(col, &h)
	}
	out = append(out, h.String(v.width))

	for r := c.top; r < min(c.top+n, rows); r++ {
		current := v.focused && r == c.row
		var l line
		switch {
		case current:
			l.bg = st.theme.RowBand
		case r%2 == 1:
			l.bg = st.theme.Stripe
		}
		num := fmt.Sprintf(" %*d  ", g-3, r+1)
		if current {
			l.add(num, st.editor.CursorLineNr)
		} else {
			l.add(num, st.editor.LineNr)
		}
		row := res.Rows[r]
		for _, col := range cols {
			var val []byte
			if col < len(row) {
				val = row[col]
			}
			text, null := st.cellText(val)
			cell := fit(text, widths[col], isNumeric(res, col) && !null)
			switch {
			case current && col == c.col:
				l.addOwn(cell, st.cursorCell)
			case null:
				l.add(cell, st.null)
			default:
				l.add(cell, lipgloss.NewStyle())
			}
			after(col, &l)
		}
		out = append(out, l.String(v.width))
	}
	for len(out) < v.height-1 {
		out = append(out, "")
	}
	out = append(out, st.footer(res, c, v))
	return strings.Join(out, "\n")
}

// footer is the bar under the sheet: count and time on the left, the keys
// (when the sheet has focus) on the right.
func (st styles) footer(res db.Result, c gridCursor, v gridView) string {
	if v.status != "" {
		return st.dim.Render(ansi.Truncate(v.status, v.width, "…"))
	}
	rows := len(res.Rows)
	left := fmt.Sprintf(" %d rows · %s", rows, v.elapsed.Round(time.Millisecond))
	if rows == 1 {
		left = " 1 row · " + v.elapsed.Round(time.Millisecond).String()
	}
	if res.More {
		// The limit cut the result: say so where the count is, so the count
		// is never mistaken for the whole.
		left = fmt.Sprintf(" first %d rows · more not loaded · :all loads every row · %s", rows, v.elapsed.Round(time.Millisecond))
	}
	right := "ctrl+j browse "
	if v.focused {
		if rows > 0 {
			left += fmt.Sprintf(" · row %d of %d", c.row+1, rows)
		}
		right = "⏎ view  x record  y copy  Y row  f full  esc editor "
	}
	room := v.width - ansi.StringWidth(left)
	if ansi.StringWidth(right) > room {
		right = ""
	}
	return st.dim.Render(left + strings.Repeat(" ", max(room-ansi.StringWidth(right), 0)) + right)
}
