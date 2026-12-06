package editor

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

// Each case starts in normal mode at 0,0, types keys (see keys() for <name>
// syntax) and checks the text and, when given, the cursor.
func TestVimGrammar(t *testing.T) {
	tests := []struct {
		name, text, keys, want string
		row, col               int // checked when row >= 0
	}{
		// operators with motions
		{"dw", "select id, name", "dw", "id, name", 0, 0},
		{"dw on the last word stays on its line", "a b\nc", "wdw", "a \nc", 0, 1},
		{"d2w", "a b c d", "d2w", "c d", -1, 0},
		{"2dw", "a b c d", "2dw", "c d", -1, 0},
		{"2d2w multiplies", "a b c d e f", "2d2w", "e f", -1, 0},
		{"de is inclusive", "select id", "de", " id", -1, 0},
		{"d$", "select id", "wd$", "select ", -1, 0},
		{"d0", "select id", "wd0", "id", -1, 0},
		{"db", "select id", "$db", "select d", -1, 0},
		{"dj is linewise", "a\nb\nc", "dj", "c", 0, 0},
		{"dk is linewise", "a\nb\nc", "jjdk", "a", 0, 0},
		{"dG", "a\nb\nc", "jdG", "a", 0, 0},
		{"dgg", "a\nb\nc", "jdgg", "c", 0, 0},
		{"df", "select (a, b)", "df(", "a, b)", -1, 0},
		{"dt", "select (a, b)", "dt(", "(a, b)", -1, 0},
		{"dF is exclusive", "a.b.c", "$dF.", "a.bc", -1, 0},
		{"d; deletes through the next find", "a,b,c,d", "f,d;", "ac,d", -1, 0},
		{"cw acts like ce", "select id", "cwfrom<esc>", "from id", 0, 3},
		{"c$", "select id", "wc$x<esc>", "select x", -1, 0},
		{"C", "select id", "wCx<esc>", "select x", -1, 0},
		{"s", "abc", "sX<esc>", "Xbc", -1, 0},
		{"S keeps indent", "  abc\nd", "Sx<esc>", "  x\nd", -1, 0},
		{"cc", "a\nb", "ccz<esc>", "z\nb", -1, 0},
		{"3x", "abcdef", "3x", "def", -1, 0},

		// insert-mode deletions, as in vim
		{"i ctrl+w deletes the word before", "select id", "A<c-w><esc>", "select ", 0, 6},
		{"i ctrl+w takes spaces, then the word", "select id  ", "A<c-w><esc>", "select ", -1, 0},
		{"i ctrl+w stops at punctuation", "where o.id", "A<c-w><esc>", "where o.", -1, 0},
		{"i ctrl+w deletes a run of punctuation", "a >=", "A<c-w><esc>", "a ", -1, 0},
		{"i ctrl+w at the start joins lines", "a\nb", "jI<c-w><esc>", "ab", -1, 0},
		{"i ctrl+u deletes to the line start", "select id\nx", "A<c-u><esc>", "\nx", -1, 0},
		{"X", "abc", "$X", "ac", -1, 0},
		{"2dd", "a\nb\nc", "2dd", "c", -1, 0},
		{"d3j clamps to the last line", "a\nb", "d3j", "", -1, 0},

		// text objects
		{"diw", "select foo_bar from t", "wdiw", "select  from t", -1, 0},
		{"daw takes trailing space", "select foo from t", "wdaw", "select from t", -1, 0},
		{"ciw", "select foo from t", "wciwbar<esc>", "select bar from t", -1, 0},
		{`di"`, `say "hi there" now`, `fhdi"`, `say "" now`, -1, 0},
		{`da"`, `say "hi" now`, `fhda"`, `say  now`, -1, 0},
		{`ci" from before the quotes`, `x = "a"`, `ci"b<esc>`, `x = "b"`, -1, 0},
		{"di(", "count(a, b)", "fadi(", "count()", -1, 0},
		{"da(", "f(a(b)c)", "fbda(", "f(ac)", -1, 0},
		{"di( across lines", "in (\n  1,\n  2\n)", "jdi(", "in ()", -1, 0},
		{"dib", "f(x)", "fxdib", "f()", -1, 0},
		{"ci{", "{a}", "lci{b<esc>", "{b}", -1, 0},

		// put
		{"yyp", "a\nb", "yyp", "a\na\nb", 1, 0},
		{"yyP", "a\nb", "jyyP", "a\nb\nb", 1, 0},
		{"ddp swaps lines", "a\nb", "ddp", "b\na", 1, 0},
		{"xp swaps chars", "ab", "xp", "ba", 0, 1},
		{"yw then P", "ab cd", "wywP", "ab cdcd", -1, 0},
		{"3p", "a", "yl3p", "aaaa", -1, 0},
		{"Y is linewise", "a\nb", "Yjp", "a\nb\na", -1, 0},

		// small commands
		{"J joins with a space", "select\n   1", "J", "select 1", 0, 6},
		{"3J", "a\nb\nc\nd", "3J", "a b c\nd", -1, 0},
		{"r", "abc", "rx", "xbc", -1, 0},
		{"3r", "abcd", "3rx", "xxxd", 0, 2},
		{"r past the end does nothing", "ab", "3rx", "ab", -1, 0},
		{"~", "abC", "3~", "ABc", -1, 0},

		// dot repeat
		{". repeats dw", "a b c d", "dw..", "d", -1, 0},
		{". repeats an insert", "x", "Ay<esc>.", "xyy", -1, 0},
		{". repeats ciw", "a b", "ciwz<esc>w.", "z z", -1, 0},
		{". repeats dd", "a\nb\nc", "dd.", "c", -1, 0},
		{"motions are not repeated", "a b c", "dww.", "b ", -1, 0},

		// undo
		{"u undoes a whole change", "select id", "cwfrom<esc>u", "select id", -1, 0},
		{"u undoes p", "a", "yyp" + "u", "a", -1, 0},

		// counts on motions
		{"3l", "abcdef", "3lx", "abcef", -1, 0},
		{"2j", "a\nb\nc", "2jx", "a\nb\n", -1, 0},
		{"3G goes to line 3", "a\nb\nc\nd", "3Gx", "a\nb\n\nd", -1, 0},
		{"2w", "a b c", "2wx", "a b ", -1, 0},
		{"$ then j keeps the line end", "abcd\nxy\nabcdef", "$jjx", "abcd\nxy\nabcde", -1, 0},

		// visual
		{"viw d", "select foo from", "wviwd", "select  from", -1, 0},
		{"vi( y then P", "(ab)", "lvi(y$p", "(ab)ab", -1, 0},
		{"v o swaps ends", "abcd", "lvlohd", "d", -1, 0},
		{"V y p", "a\nb", "Vyp", "a\na\nb", -1, 0},
		{"v c", "abcd", "vlcX<esc>", "Xcd", -1, 0},

		// cancelled commands change nothing
		{"esc cancels an operator", "abc", "d<esc>x", "bc", -1, 0},
		{"unknown text object", "abc", "diz", "abc", -1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newWith(tt.text)
			keys(t, e, tt.keys)
			if got := e.Value(); got != tt.want {
				t.Errorf("Value = %q, want %q", got, tt.want)
			}
			if tt.row >= 0 {
				if r, c := e.Cursor(); r != tt.row || c != tt.col {
					t.Errorf("cursor = %d,%d, want %d,%d", r, c, tt.row, tt.col)
				}
			}
			if e.Mode() != Normal {
				t.Errorf("mode = %v, want Normal", e.Mode())
			}
		})
	}
}

func TestActions(t *testing.T) {
	tests := []struct {
		keys  string
		want  Action
		count int
	}{
		{":", Command, 0},
		{"gt", TabNext, 0},
		{"gT", TabPrev, 0},
		{"3gt", TabGoto, 3},
		{"yy", Yanked, 0},
		{"yiw", Yanked, 0},
		{"<enter>", Run, 0},
		{"vl<enter>", Run, 0},
	}
	for _, tt := range tests {
		t.Run(tt.keys, func(t *testing.T) {
			e := newWith("abc def")
			if got := keys(t, e, tt.keys); got != tt.want {
				t.Errorf("action = %v, want %v", got, tt.want)
			}
			if tt.want == TabGoto && e.Count() != tt.count {
				t.Errorf("Count = %d, want %d", e.Count(), tt.count)
			}
		})
	}
}

func TestYankFlash(t *testing.T) {
	e := newWith("abc def")
	keys(t, e, "yiw")
	plain := newWith("abc def")
	if e.View(Highlight{}) == plain.View(Highlight{}) {
		t.Fatal("a yank must flash")
	}
	seq := e.FlashSeq()
	keys(t, e, "wyiw") // a newer flash
	e.EndFlash(seq)
	if !e.flashOn {
		t.Error("ending an old flash must not end the newer one")
	}
	e.EndFlash(e.FlashSeq())
	if e.flashOn {
		t.Error("EndFlash must end the current flash")
	}
}

func TestPending(t *testing.T) {
	e := newWith("abc")
	keys(t, e, "2d")
	if got := e.Pending(); got != "2d" {
		t.Errorf("Pending = %q, want 2d", got)
	}
	keys(t, e, "<esc>")
	if got := e.Pending(); got != "" {
		t.Errorf("Pending after esc = %q", got)
	}
}

func TestPasteIsTextNotKeys(t *testing.T) {
	e := newWith("")
	keys(t, e, "i")
	e.Paste("enter")
	if e.Value() != "enter" {
		t.Errorf("pasting the word enter gave %q", e.Value())
	}
	e.Key(tea.KeyPressMsg{Code: tea.KeyEscape})
	if e.Mode() != Normal {
		t.Fatal("esc must leave insert")
	}
}
