package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/theme"
)

func TestGrid(t *testing.T) {
	st := newStyles(theme.TokyoNight())

	t.Run("NULL, empty string and the text NULL all look different", func(t *testing.T) {
		null := st.cell(nil)
		empty := st.cell([]byte{})
		text := st.cell([]byte("NULL"))

		if null == empty || null == text || empty == text {
			t.Fatalf("cells collide: null=%q empty=%q text=%q", null, empty, text)
		}
		if empty != "" {
			t.Errorf("empty string renders as %q, want blank", empty)
		}
	})

	t.Run("headers and values appear", func(t *testing.T) {
		res := db.Result{
			Columns: []string{"datname", "x"},
			Rows:    [][][]byte{{[]byte("postgres"), nil}},
			Tag:     "SELECT 1",
		}
		got := st.grid(res, st.colWidths(res), 80, 10, 0, 0)
		for _, want := range []string{"datname", "x", "postgres"} {
			if !strings.Contains(got, want) {
				t.Errorf("grid does not contain %q:\n%s", want, got)
			}
		}
	})

	t.Run("a window of rows fits the height and the footer says which", func(t *testing.T) {
		rows := make([][][]byte, 50)
		for i := range rows {
			rows[i] = [][]byte{[]byte(fmt.Sprintf("r%02d", i+1))}
		}
		res := db.Result{Columns: []string{"c"}, Rows: rows, Tag: "SELECT 50"}
		got := st.grid(res, st.colWidths(res), 40, 8, 10, 0)

		if lines := strings.Count(got, "\n") + 1; lines != 8 {
			t.Errorf("grid has %d lines, want 8", lines)
		}
		if !strings.Contains(got, "r11") || strings.Contains(got, "r10") || strings.Contains(got, "r16") {
			t.Errorf("want rows 11-15 only:\n%s", got)
		}
		if !strings.Contains(got, "50 rows") || !strings.Contains(got, "rows 11–15") {
			t.Errorf("footer must state count and window:\n%s", got)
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
