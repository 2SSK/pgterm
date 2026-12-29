package sqltext

import (
	"strings"
	"testing"
)

func kinds(src string) map[string]Kind {
	out := map[string]Kind{}
	for _, s := range Highlight(src) {
		out[src[s.Start:s.End]] = s.Kind
	}
	return out
}

func TestHighlight(t *testing.T) {
	src := "select date_trunc('day', a)::int8, $1 -- note\nfrom t where x > 10 /* c */"
	got := kinds(src)
	want := map[string]Kind{
		"select": Keyword, "from": Keyword, "where": Keyword,
		"date_trunc": Function, "'day'": String, "int8": Type, "$1": Variable,
		"-- note\n": Comment, "/* c */": Comment, "10": Number, ">": Operator, "::": Operator,
	}
	for text, k := range want {
		if got[text] != k {
			t.Errorf("%q: kind %v, want %v (all: %v)", text, got[text], k, got)
		}
	}
	if _, ok := got["a"]; ok {
		t.Error("plain names get no span")
	}

	t.Run("spans are ordered, inside the source, and merged", func(t *testing.T) {
		prev := 0
		for _, s := range Highlight(src) {
			if s.Start < prev || s.End <= s.Start || s.End > len(src) {
				t.Fatalf("bad span %+v", s)
			}
			prev = s.End
		}
	})

	t.Run("escaped quotes stay one string", func(t *testing.T) {
		src := "select 'it''s'"
		if got := kinds(src)["'it''s'"]; got != String {
			t.Errorf("kinds = %v", kinds(src))
		}
	})

	t.Run("large input is fine", func(t *testing.T) {
		big := strings.Repeat("select a, 'x' from t where b = 1;\n", 500)
		if n := len(Highlight(big)); n < 500 {
			t.Errorf("only %d spans", n)
		}
	})
}

func TestHighlighter(t *testing.T) {
	h := NewHighlighter()
	src := "-- first\nselect 1;\n/* gap */\nselect 'a' from t;"
	got := h.Spans(src)
	want := Highlight(src)
	if len(got) != len(want) {
		t.Fatalf("piecewise spans %v differ from whole-buffer spans %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("span %d: %+v, want %+v", i, got[i], want[i])
		}
	}
	if len(h.cache) == 0 {
		t.Error("pieces must be cached")
	}
	h.Spans("select 2;")
	if len(h.cache) > 2 {
		t.Errorf("pieces no longer in the buffer must be forgotten: %d cached", len(h.cache))
	}
}

// TestHighlightBash: a script is coloured as bash, not as SQL.
func TestHighlightBash(t *testing.T) {
	src := "# settings\nif [[ $mode == try ]]; then\n  echo 'select 1'\nfi\n"
	got := map[string]Kind{}
	for _, s := range HighlightBash(src) {
		got[src[s.Start:s.End]] = s.Kind
	}
	for text, k := range map[string]Kind{"# settings": Comment, "if": Keyword, "'select 1'": String, "$mode": Variable, "fi": Keyword} {
		if got[text] != k {
			t.Errorf("%q: kind %v, want %v (all: %v)", text, got[text], k, got)
		}
	}
	if _, ok := got["select"]; ok {
		t.Error("SQL keywords inside bash are not SQL")
	}
}
