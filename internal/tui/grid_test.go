package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/theme"
)

func sheet(rows, cols int) db.Result {
	res := db.Result{Tag: fmt.Sprintf("SELECT %d", rows)}
	for c := range cols {
		res.Columns = append(res.Columns, fmt.Sprintf("col%d", c+1))
	}
	for r := range rows {
		row := make([][]byte, cols)
		for c := range cols {
			row[c] = []byte(fmt.Sprintf("r%dc%d", r+1, c+1))
		}
		res.Rows = append(res.Rows, row)
	}
	return res
}

func view(st styles, res db.Result, width, height int, cur gridCursor) string {
	return st.grid(gridView{res: res, widths: st.colWidths(res), width: width, height: height, cur: cur})
}

func TestGrid(t *testing.T) {
	st := newStyles(theme.TokyoNight())

	t.Run("NULL, empty string and the text NULL all look different", func(t *testing.T) {
		null, empty, text := st.cell(nil), st.cell([]byte{}), st.cell([]byte("NULL"))
		if null == empty || null == text || empty == text {
			t.Fatalf("cells collide: null=%q empty=%q text=%q", null, empty, text)
		}
		if empty != "" {
			t.Errorf("empty string renders as %q, want blank", empty)
		}
	})

	t.Run("row numbers, headers and values", func(t *testing.T) {
		got := ansi.Strip(view(st, sheet(2, 2), 80, 10, gridCursor{}))
		lines := strings.Split(got, "\n")
		if !strings.Contains(lines[0], "col1") || !strings.Contains(lines[0], "col2") {
			t.Errorf("header line = %q", lines[0])
		}
		if !strings.Contains(lines[1], "┼") {
			t.Errorf("rule line = %q", lines[1])
		}
		if !strings.HasPrefix(strings.TrimSpace(lines[2]), "1 │ r1c1") {
			t.Errorf("first row = %q, want the row number then the cells", lines[2])
		}
	})

	t.Run("exactly height lines; footer states count, time and position", func(t *testing.T) {
		got := ansi.Strip(view(st, sheet(50, 1), 40, 8, gridCursor{row: 12, top: 10}))
		lines := strings.Split(got, "\n")
		if len(lines) != 8 {
			t.Fatalf("grid has %d lines, want 8", len(lines))
		}
		if !strings.Contains(got, "r11c1") || strings.Contains(got, "r10c1") || strings.Contains(got, "r16c1") {
			t.Errorf("want rows 11-15 only:\n%s", got)
		}
		footer := lines[len(lines)-1]
		for _, want := range []string{"50 rows", "row 13/50"} {
			if !strings.Contains(footer, want) {
				t.Errorf("footer %q lacks %q", footer, want)
			}
		}
	})

	t.Run("columns scroll sideways", func(t *testing.T) {
		res := sheet(1, 10)
		got := ansi.Strip(view(st, res, 30, 6, gridCursor{left: 4, col: 4}))
		if strings.Contains(got, "col1 ") || !strings.Contains(got, "col5") {
			t.Errorf("want columns from col5:\n%s", got)
		}
		for _, l := range strings.Split(got, "\n") {
			if w := ansi.StringWidth(l); w > 30 {
				t.Errorf("line is %d cells wide, want at most 30: %q", w, l)
			}
		}
	})

	t.Run("the cursor cell is drawn differently when focused", func(t *testing.T) {
		res := sheet(2, 2)
		plain := st.grid(gridView{res: res, widths: st.colWidths(res), width: 80, height: 10})
		focused := st.grid(gridView{res: res, widths: st.colWidths(res), width: 80, height: 10, focused: true})
		if plain == focused {
			t.Error("focus must show the cell cursor")
		}
	})

	t.Run("long values are cut and widths are capped", func(t *testing.T) {
		res := db.Result{Columns: []string{"c"}, Rows: [][][]byte{{[]byte(strings.Repeat("x", 100))}}}
		if w := st.colWidths(res)[0]; w != maxColWidth {
			t.Errorf("width = %d, want %d", w, maxColWidth)
		}
		if got := st.cell(res.Rows[0][0]); !strings.HasSuffix(got, "…") {
			t.Errorf("long cell not cut: %q", got)
		}
	})

	t.Run("newlines in a value stay on one line", func(t *testing.T) {
		if got := st.cell([]byte("a\nb")); strings.Contains(got, "\n") {
			t.Errorf("cell = %q", got)
		}
	})
}

func TestFitCursor(t *testing.T) {
	widths := []int{10, 10, 10, 10, 10}
	t.Run("rows follow the cursor", func(t *testing.T) {
		c := fitCursor(gridCursor{row: 20}, 100, widths, 80, 8)
		if n := visibleRows(8); c.top != 20-n+1 {
			t.Errorf("top = %d, want the cursor on the last visible row", c.top)
		}
		c = fitCursor(gridCursor{row: 3, top: 10}, 100, widths, 80, 8)
		if c.top != 3 {
			t.Errorf("top = %d, want 3", c.top)
		}
	})
	t.Run("columns follow the cursor", func(t *testing.T) {
		c := fitCursor(gridCursor{col: 4}, 1, widths, 30, 8)
		if c.left == 0 {
			t.Error("left must move so column 5 is visible")
		}
		c = fitCursor(gridCursor{col: 1, left: 3}, 1, widths, 30, 8)
		if c.left != 1 {
			t.Errorf("left = %d, want 1", c.left)
		}
	})
	t.Run("clamped to the result", func(t *testing.T) {
		c := fitCursor(gridCursor{row: 99, col: 99}, 3, widths, 80, 8)
		if c.row != 2 || c.col != 4 {
			t.Errorf("cursor = %d,%d, want 2,4", c.row, c.col)
		}
		c = fitCursor(gridCursor{row: -5, col: -1}, 3, widths, 80, 8)
		if c.row != 0 || c.col != 0 {
			t.Errorf("cursor = %d,%d, want 0,0", c.row, c.col)
		}
	})
}
