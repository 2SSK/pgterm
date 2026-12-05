package tui

import (
	"strings"
	"testing"

	"github.com/2SSK/pgterm/internal/db"
)

func TestGrid(t *testing.T) {
	t.Run("NULL, empty string and the text NULL all look different", func(t *testing.T) {
		null := cell(nil)
		empty := cell([]byte{})
		text := cell([]byte("NULL"))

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
		got := grid(res, 80, 10)
		for _, want := range []string{"datname", "x", "postgres"} {
			if !strings.Contains(got, want) {
				t.Errorf("grid does not contain %q:\n%s", want, got)
			}
		}
	})

	t.Run("output is clipped to its height and says so", func(t *testing.T) {
		rows := make([][][]byte, 50)
		for i := range rows {
			rows[i] = [][]byte{[]byte("v")}
		}
		got := grid(db.Result{Columns: []string{"c"}, Rows: rows, Tag: "SELECT 50"}, 40, 8)

		if lines := strings.Count(got, "\n") + 1; lines > 8 {
			t.Errorf("grid has %d lines, want at most 8", lines)
		}
		if !strings.Contains(got, "50 rows") {
			t.Errorf("clipped grid must state the row count:\n%s", got)
		}
	})
}
