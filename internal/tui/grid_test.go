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
	st := newStyles(theme.TokyoNight(), "NULL")

	t.Run("NULL, empty string and the text NULL all look different", func(t *testing.T) {
		render := func(v []byte) string {
			res := db.Result{Columns: []string{"a"}, Types: []string{"text"}, Rows: [][][]byte{{v}}}
			return view(st, res, 40, 4, gridCursor{})
		}
		null, empty, text := render(nil), render([]byte{}), render([]byte("NULL"))
		if null == empty || null == text || empty == text {
			t.Fatal("NULL, '' and 'NULL' must render differently")
		}
		if strings.Contains(strings.Split(ansi.Strip(empty), "\n")[1], "NULL") {
			t.Error("an empty string must stay blank")
		}
	})

	t.Run("header has names and types; rows have numbers; no rules", func(t *testing.T) {
		res := sheet(2, 2)
		res.Types = []string{"int4", "text"}
		lines := strings.Split(ansi.Strip(view(st, res, 80, 10, gridCursor{})), "\n")
		if !strings.Contains(lines[0], "col1 int4") || !strings.Contains(lines[0], "col2 text") {
			t.Errorf("header = %q", lines[0])
		}
		if !strings.HasPrefix(strings.TrimSpace(lines[1]), "1  ") {
			t.Errorf("first row = %q, want the row number first", lines[1])
		}
		for _, l := range lines {
			if strings.ContainsAny(l, "│┼─") {
				t.Errorf("the sheet has no rules: %q", l)
			}
		}
	})

	t.Run("numbers are right-aligned", func(t *testing.T) {
		res := db.Result{Columns: []string{"amount"}, Types: []string{"int8"},
			Rows: [][][]byte{{[]byte("7")}, {[]byte("12345")}}}
		lines := strings.Split(ansi.Strip(view(st, res, 40, 6, gridCursor{})), "\n")
		if !strings.HasSuffix(strings.TrimRight(lines[1], " "), "    7") {
			t.Errorf("row = %q, want 7 under the last digit of 12345", lines[1])
		}
	})

	t.Run("every line spans the full width", func(t *testing.T) {
		for i, l := range strings.Split(view(st, sheet(3, 1), 50, 8, gridCursor{}), "\n") {
			if i > 0 && i < 4 && ansi.StringWidth(l) != 50 {
				t.Errorf("row %d is %d cells wide, want 50", i, ansi.StringWidth(l))
			}
		}
	})

	t.Run("exactly height lines; footer states count and position", func(t *testing.T) {
		res := sheet(50, 1)
		got := ansi.Strip(st.grid(gridView{res: res, widths: st.colWidths(res), width: 60, height: 8,
			cur: gridCursor{row: 12, top: 10}, focused: true}))
		lines := strings.Split(got, "\n")
		if len(lines) != 8 {
			t.Fatalf("grid has %d lines, want 8", len(lines))
		}
		if !strings.Contains(got, "r11c1") || strings.Contains(got, "r10c1") || strings.Contains(got, "r17c1") {
			t.Errorf("want rows 11-16 only:\n%s", got)
		}
		footer := lines[len(lines)-1]
		for _, want := range []string{"50 rows", "row 13 of 50"} {
			if !strings.Contains(footer, want) {
				t.Errorf("footer %q lacks %q", footer, want)
			}
		}
	})

	t.Run("columns scroll sideways", func(t *testing.T) {
		got := ansi.Strip(view(st, sheet(1, 10), 30, 6, gridCursor{left: 4, col: 4}))
		if !strings.Contains(got, "col1") || !strings.Contains(got, "│ col5") || strings.Contains(got, "col2") {
			t.Errorf("want the first column pinned, then columns from col5:\n%s", got)
		}
		for _, l := range strings.Split(got, "\n") {
			if w := ansi.StringWidth(l); w > 30 {
				t.Errorf("line is %d cells wide, want at most 30: %q", w, l)
			}
		}
	})

	t.Run("the cursor cell shows only when focused", func(t *testing.T) {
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
		drawn := ansi.Strip(st.grid(gridView{res: res, widths: st.colWidths(res), width: 80, height: 5}))
		if !strings.Contains(drawn, strings.Repeat("x", maxColWidth-1)+"…") || strings.Contains(drawn, strings.Repeat("x", maxColWidth+1)) {
			t.Errorf("a long cell is cut at its column's width:\n%s", drawn)
		}
	})

	t.Run("newlines in a value stay on one line", func(t *testing.T) {
		if got, _ := st.cellText([]byte("a\nb")); strings.Contains(got, "\n") {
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

func TestRecordViewSaysWhatIsHidden(t *testing.T) {
	st := newStyles(theme.TokyoNight(), "NULL")
	res := bigResult(3) // 7 columns
	small := ansi.Strip(st.recordView(res, gridCursor{}, 80, 6))
	if !strings.Contains(small, "… 4 more fields · f shows them all") || strings.Contains(small, "created_at") {
		t.Errorf("a short pane says how many fields it hides:\n%s", small)
	}
	tall := ansi.Strip(st.recordView(res, gridCursor{}, 80, 20))
	if strings.Contains(tall, "more fields") || !strings.Contains(tall, "meta") {
		t.Errorf("a tall pane shows them all:\n%s", tall)
	}
}

func TestFrozenFirstColumn(t *testing.T) {
	st := newStyles(theme.TokyoNight(), "NULL")
	res := db.Result{Columns: []string{"id", "a", "b", "c", "d", "e"}, Types: []string{"int4", "text", "text", "text", "text", "text"}}
	for i := range 3 {
		res.Rows = append(res.Rows, [][]byte{[]byte(fmt.Sprint(100 + i)), []byte(strings.Repeat("a", 15)), []byte(strings.Repeat("b", 15)),
			[]byte(strings.Repeat("c", 15)), []byte(strings.Repeat("d", 15)), []byte("last")})
	}
	widths := st.colWidths(res)
	const width = 50
	cur := fitCursor(gridCursor{col: 5}, len(res.Rows), widths, width, 8)
	if cur.left == 0 {
		t.Fatal("the view scrolls right to show the last column")
	}
	drawn := ansi.Strip(st.grid(gridView{res: res, widths: widths, width: width, height: 8, cur: cur, focused: true}))
	lines := strings.Split(drawn, "\n")
	if !strings.Contains(lines[0], "id int4 │") || !strings.Contains(lines[0], "e text") {
		t.Errorf("the first column stays, then a rule, and the cursor's column is in view:\n%s", drawn)
	}
	if !strings.Contains(lines[1], "100 │") || !strings.Contains(lines[1], "last") {
		t.Errorf("rows keep their id:\n%s", drawn)
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > width {
			t.Errorf("a line is wider than the pane: %q", l)
		}
	}
	unscrolled := ansi.Strip(st.grid(gridView{res: res, widths: widths, width: width, height: 8}))
	if strings.Contains(unscrolled, "│") {
		t.Errorf("not scrolled, nothing is pinned:\n%s", unscrolled)
	}

	t.Run("a wide first column is cut while pinned", func(t *testing.T) {
		wide := res
		wide.Rows = [][][]byte{{[]byte(strings.Repeat("z", 30)), []byte("a"), []byte("b"), []byte("c"), []byte("d"), []byte("e")}}
		w := st.colWidths(wide)
		cur := fitCursor(gridCursor{col: 5}, 1, w, 40, 6)
		drawn := ansi.Strip(st.grid(gridView{res: wide, widths: w, width: 40, height: 6, cur: cur}))
		if !strings.Contains(drawn, strings.Repeat("z", frozenMax-1)+"… │") {
			t.Errorf("cut to %d:\n%s", frozenMax, drawn)
		}
	})
}
