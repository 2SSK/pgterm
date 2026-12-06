package tui

import (
	"fmt"
	"testing"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/theme"
)

func bigResult(n int) db.Result {
	res := db.Result{Columns: []string{"id", "name", "country", "status", "amount", "created_at", "meta"},
		Types: []string{"int8", "text", "text", "text", "numeric", "timestamptz", "jsonb"}}
	for i := range n {
		res.Rows = append(res.Rows, [][]byte{[]byte(fmt.Sprint(i)), []byte("Elena Haddad"), []byte("US"), []byte("refunded"),
			[]byte("424.92"), []byte("2026-10-28 14:36:21.629531+05:30"), []byte(`{"gift": false, "coupon": null, "channel": "web"}`)})
	}
	return res
}

func BenchmarkColWidths250k(b *testing.B) {
	st := newStyles(theme.TokyoNight(), "NULL")
	res := bigResult(250000)
	b.ResetTimer()
	for range b.N {
		st.colWidths(res)
	}
}

func TestColWidthsMeasureTheFirstRows(t *testing.T) {
	st := newStyles(theme.TokyoNight(), "NULL")
	res := bigResult(widthSample + 1)
	res.Rows[widthSample][1] = []byte("a longer name than before")
	if w := st.colWidths(res)[1]; w != len("Elena Haddad") {
		t.Errorf("a row past the sample does not widen the column: %d", w)
	}
	res.Rows[0][1] = []byte("a longer name than before")
	if w := st.colWidths(res)[1]; w != len("a longer name than before") {
		t.Errorf("the first rows do: %d", w)
	}
}
