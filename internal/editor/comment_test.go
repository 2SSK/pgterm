package editor

import (
	"strings"
	"testing"
)

// TestScrollLines: ctrl+e and ctrl+y scroll the view a line (or a count of
// lines); the cursor moves only when it would leave the screen.
func TestScrollLines(t *testing.T) {
	text := ""
	for i := range 30 {
		text += strings.Repeat("x", i%3+1) + "\n"
	}
	e := newWith(text + "last") // 10 rows high

	keys(t, e, "jj<c-e>")
	if e.top != 1 || e.cur.row != 2 {
		t.Errorf("ctrl+e: top=%d row=%d, want 1 and the cursor where it was", e.top, e.cur.row)
	}
	keys(t, e, "<c-e><c-e>")
	if e.top != 3 || e.cur.row != 3 {
		t.Errorf("ctrl+e past the cursor: top=%d row=%d, want the cursor dragged to the top", e.top, e.cur.row)
	}
	keys(t, e, "5<c-e>")
	if e.top != 8 || e.cur.row != 8 {
		t.Errorf("5 ctrl+e: top=%d row=%d", e.top, e.cur.row)
	}
	keys(t, e, "<c-y>")
	if e.top != 7 || e.cur.row != 8 {
		t.Errorf("ctrl+y: top=%d row=%d", e.top, e.cur.row)
	}
	keys(t, e, "G")
	keys(t, e, "20<c-y>")
	if e.top != 1 || e.cur.row != 10 {
		t.Errorf("ctrl+y past the cursor: top=%d row=%d, want the cursor dragged to the bottom row", e.top, e.cur.row)
	}
	keys(t, e, "50<c-y>")
	if e.top != 0 {
		t.Errorf("ctrl+y stops at the first line: top=%d", e.top)
	}
	keys(t, e, "100<c-e>")
	if e.top != len(e.buf.lines)-10 {
		t.Errorf("ctrl+e stops with the last line at the bottom: top=%d", e.top)
	}
	if e.Value() != text+"last" {
		t.Error("scrolling changed the text")
	}
}

// TestComment: gc toggles SQL line comments, as Neovim's gc does: gcc on a
// line, gc{motion}, gc on a visual selection.
func TestComment(t *testing.T) {
	tests := []struct{ name, text, keys, want string }{
		{"gcc comments", "select 1", "gcc", "-- select 1"},
		{"gcc uncomments", "-- select 1", "gcc", "select 1"},
		{"gcc uncomments without a space", "--select 1", "gcc", "select 1"},
		{"gcc keeps the indent", "  where id = 1", "gcc", "  -- where id = 1"},
		{"3gcc", "a\nb\nc\nd", "3gcc", "-- a\n-- b\n-- c\nd"},
		{"gcj", "a\nb\nc", "gcj", "-- a\n-- b\nc"},
		{"gcip comments the paragraph", "a\nb\n\nc", "gcip", "-- a\n-- b\n\nc"},
		{"mixed lines are all commented", "-- a\nb", "gcj", "-- -- a\n-- b"},
		{"at the shallowest indent", "select\n  id\nfrom t", "gc2j", "-- select\n--   id\n-- from t"},
		{"blank lines stay blank", "a\n\nb", "gc2j", "-- a\n\n-- b"},
		{"all commented: uncomment", "-- a\n\n-- b", "gc2j", "a\n\nb"},
		{"visual line", "a\nb\nc", "Vjgc", "-- a\n-- b\nc"},
		{"visual char works on whole lines", "abc\ndef", "lvjgc", "-- abc\n-- def"},
		{"undo", "a", "gccu", "a"},
		{"dot repeats", "a\nb", "gccj.", "-- a\n-- b"},
		{"gc then esc does nothing", "a", "gc<esc>", "a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newWith(tt.text)
			keys(t, e, tt.keys)
			if got := e.Value(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			if e.Mode() != Normal {
				t.Errorf("mode %v, want normal", e.Mode())
			}
		})
	}

	e := newWith("a")
	keys(t, e, "yygcc")
	if e.Register() != "a\n" {
		t.Errorf("gc must not touch the register: %q", e.Register())
	}
}

// TestParagraphObject: ip and ap are whole lines, for every operator and in
// visual mode.
func TestParagraphObject(t *testing.T) {
	tests := []struct{ name, text, keys, want string }{
		{"dip", "a\nb\n\nc", "dip", "\nc"},
		{"dap takes the blank line after", "a\nb\n\nc", "dap", "c"},
		{"dap at the end takes the blank before", "a\n\nb", "Gdap", "a"},
		{"dip in the middle", "a\n\nb\nc\n\nd", "jjdip", "a\n\n\nd"},
		{"yip then P", "a\nb\n\nc", "yipGP", "a\nb\n\na\nb\nc"},
		{"vip selects the lines", "a\nb\n\nc", "vipd", "\nc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newWith(tt.text)
			keys(t, e, tt.keys)
			if got := e.Value(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// TestCommentPrefix: a script tab comments with #, as bash does.
func TestCommentPrefix(t *testing.T) {
	for _, tt := range []struct{ text, keys, want string }{
		{"echo hi", "gcc", "# echo hi"},
		{"  # echo hi", "gcc", "  echo hi"},
		{"a\nb", "gcj", "# a\n# b"},
	} {
		e := newWith(tt.text)
		e.SetComment("#")
		keys(t, e, tt.keys)
		if got := e.Value(); got != tt.want {
			t.Errorf("%q %s: got %q, want %q", tt.text, tt.keys, got, tt.want)
		}
	}
}
