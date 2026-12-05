package sqltext

import (
	"fmt"
	"strings"
	"testing"
)

func BenchmarkHighlight(b *testing.B) {
	for _, lines := range []int{10, 100, 500} {
		src := strings.Repeat("select a, 'x' from t where b = 1;\n", lines)
		b.Run(fmt.Sprintf("%d-lines", lines), func(b *testing.B) {
			for b.Loop() {
				Highlight(src)
			}
		})
	}
}

// BenchmarkHighlighterEdit is the cost per keystroke in a 500-line buffer:
// one statement changed, the rest cached.
func BenchmarkHighlighterEdit(b *testing.B) {
	src := strings.Repeat("select a, 'x' from t where b = 1;\n", 500)
	h := NewHighlighter()
	h.Spans(src)
	i := 0
	for b.Loop() {
		i++
		h.Spans(src + fmt.Sprintf("select %d", i))
	}
}
