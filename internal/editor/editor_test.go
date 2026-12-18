package editor

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// keys feeds a vim-style key string: each rune is one key, and <name>
// is a named key such as <esc>, <enter>, <bs>.
func keys(t *testing.T, e *Editor, in string) Action {
	t.Helper()
	var last Action
	for len(in) > 0 {
		var k tea.KeyPressMsg
		if in[0] == '<' {
			end := strings.IndexByte(in, '>')
			name := in[1:end]
			in = in[end+1:]
			switch name {
			case "esc":
				k = tea.KeyPressMsg{Code: tea.KeyEscape}
			case "enter":
				k = tea.KeyPressMsg{Code: tea.KeyEnter}
			case "bs":
				k = tea.KeyPressMsg{Code: tea.KeyBackspace}
			case "del":
				k = tea.KeyPressMsg{Code: tea.KeyDelete}
			case "left":
				k = tea.KeyPressMsg{Code: tea.KeyLeft}
			case "down":
				k = tea.KeyPressMsg{Code: tea.KeyDown}
			case "c-w":
				k = tea.KeyPressMsg{Code: 'w', Mod: tea.ModCtrl}
			case "c-u":
				k = tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
			case "c-e":
				k = tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl}
			case "c-y":
				k = tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl}
			default:
				t.Fatalf("unknown key <%s>", name)
			}
		} else {
			r := []rune(in)[0]
			in = in[len(string(r)):]
			k = tea.KeyPressMsg{Code: r, Text: string(r)}
		}
		last = e.Key(k)
	}
	return last
}

func newWith(text string) *Editor {
	e := New()
	e.SetSize(40, 10)
	e.SetValue(text)
	return &e
}

func TestInsert(t *testing.T) {
	e := newWith("")
	if e.Mode() != Normal {
		t.Fatalf("starts in %v, want Normal", e.Mode())
	}
	keys(t, e, "iselect 1<enter>from t<esc>")
	if got := e.Value(); got != "select 1\nfrom t" {
		t.Errorf("Value = %q", got)
	}
	if e.Mode() != Normal {
		t.Errorf("mode = %v after esc", e.Mode())
	}
	if r, c := e.Cursor(); r != 1 || c != 5 {
		t.Errorf("cursor = %d,%d, want 1,5 (esc steps back one)", r, c)
	}
}

func TestEnter(t *testing.T) {
	e := newWith("select 1")
	if keys(t, e, "<enter>") != Run {
		t.Error("enter in normal mode must run")
	}
	if keys(t, e, "A<enter>") != None {
		t.Error("enter in insert mode must not run")
	}
	if e.Value() != "select 1\n" {
		t.Errorf("enter in insert inserts a newline, got %q", e.Value())
	}
}

func TestBackspaceJoinsLines(t *testing.T) {
	e := newWith("ab\ncd")
	keys(t, e, "jI<bs><esc>")
	if e.Value() != "abcd" {
		t.Errorf("got %q", e.Value())
	}
}

func TestMotions(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		keys    string
		row, co int
	}{
		{"l stops at last char", "abc", "llll", 0, 2},
		{"$ and 0", "abc", "$", 0, 2},
		{"0", "abc", "$0", 0, 0},
		{"^ skips indent", "   abc", "$^", 0, 3},
		{"j keeps column when it can", "abcd\nxy\nabcd", "$jj", 2, 3},
		{"G last line", "a\nb\nc", "G", 2, 0},
		{"gg first line", "a\nb\nc", "Ggg", 0, 0},
		{"w to next word", "select id, name", "w", 0, 7},
		{"w stops at punctuation", "select id, name", "ww", 0, 9},
		{"w crosses lines", "select\n  id", "w", 1, 2},
		{"e end of word", "select id", "e", 0, 5},
		{"b back a word", "select id", "$b", 0, 7},
		{"b crosses lines", "select\nid", "jb", 0, 0},
		{"arrows work in normal", "abc\nabc", "<down>l<left>", 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newWith(tt.text)
			keys(t, e, tt.keys)
			if r, c := e.Cursor(); r != tt.row || c != tt.co {
				t.Errorf("cursor = %d,%d, want %d,%d", r, c, tt.row, tt.co)
			}
		})
	}
}

func TestEdits(t *testing.T) {
	tests := []struct {
		name, text, keys, want string
	}{
		{"x deletes a char", "abc", "x", "bc"},
		{"dd deletes a line", "a\nb\nc", "jdd", "a\nc"},
		{"dd on the last line", "a\nb", "jdd", "a"},
		{"dd on the only line", "abc", "dd", ""},
		{"D deletes to end", "abc", "lD", "a"},
		{"o opens below", "a", "ob<esc>", "a\nb"},
		{"O opens above", "a", "Ob<esc>", "b\na"},
		{"a appends after cursor", "ac", "ab<esc>", "abc"},
		{"A appends at end", "ab", "Ac<esc>", "abc"},
		{"I inserts at first non-blank", "  b", "$Ia<esc>", "  ab"},
		{"u undoes an insert", "a", "Abc<esc>u", "a"},
		{"u undoes dd", "a\nb", "ddu", "a\nb"},
		{"u twice", "abc", "xxuu", "abc"},
		{"visual d is inclusive", "select 1", "ved", " 1"},
		{"visual line d", "a\nb\nc", "Vjd", "c"},
		{"del in insert", "abc", "i<del><esc>", "bc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newWith(tt.text)
			keys(t, e, tt.keys)
			if got := e.Value(); got != tt.want {
				t.Errorf("Value = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSelection(t *testing.T) {
	e := newWith("select 1;\nselect 2;")
	if _, _, ok := e.Selection(); ok {
		t.Fatal("no selection in normal mode")
	}

	keys(t, e, "vw")
	s, end, ok := e.Selection()
	if !ok || e.Value()[s:end] != "select 1" {
		t.Errorf("charwise selection = %q", e.Value()[s:end])
	}

	keys(t, e, "<esc>Vj")
	s, end, ok = e.Selection()
	if !ok || e.Value()[s:end] != "select 1;\nselect 2;" {
		t.Errorf("linewise selection = %q", e.Value()[s:end])
	}

	keys(t, e, "<esc>")
	if e.Mode() != Normal {
		t.Errorf("esc leaves visual, mode = %v", e.Mode())
	}
}

func TestOffset(t *testing.T) {
	e := newWith("ab\ncé\nx")
	keys(t, e, "jl")
	if got := e.Offset(); got != len("ab\nc") {
		t.Errorf("Offset = %d, want %d", got, len("ab\nc"))
	}
}

func TestPaste(t *testing.T) {
	e := newWith("select ;")
	keys(t, e, "$")
	e.Paste("1,\n2")
	if got := e.Value(); got != "select 1,\n2;" {
		t.Errorf("Value = %q", got)
	}
	e.Key(tea.KeyPressMsg{Code: 'u', Text: "u"})
	if got := e.Value(); got != "select ;" {
		t.Errorf("paste is one undo step, got %q", got)
	}
}

func TestScroll(t *testing.T) {
	e := newWith(strings.Repeat("x\n", 30) + "last")
	keys(t, e, "G")
	if _, y := e.ScreenCursor(); y != 9 {
		t.Errorf("cursor row on screen = %d, want 9 (bottom of 10)", y)
	}
	if !strings.Contains(e.View(Highlight{}), "last") {
		t.Error("last line not visible after G")
	}

	long := newWith(strings.Repeat("a", 100) + "END")
	keys(t, long, "$")
	if x, _ := long.ScreenCursor(); x >= 40 {
		t.Errorf("cursor x = %d, beyond width 40", x)
	}
	if !strings.Contains(long.View(Highlight{}), "END") {
		t.Error("end of long line not visible after $")
	}
}

func TestViewHighlight(t *testing.T) {
	e := newWith("select 1;\nselect 2;")
	plain := e.View(Highlight{})
	hl := e.View(Highlight{Start: 0, End: 9, On: true, DimOthers: true})
	if plain == hl {
		t.Fatal("highlight must change the rendering")
	}
	if !strings.Contains(plain, "select 2;") {
		t.Errorf("text missing from view:\n%s", plain)
	}
	if lines := strings.Count(plain, "\n") + 1; lines != 10 {
		t.Errorf("view has %d lines, want the full height 10", lines)
	}
}

func TestScrollRecoversAfterShrink(t *testing.T) {
	e := newWith("a\nb\nc\nd")
	keys(t, e, "G")
	e.SetSize(40, 1) // e.g. hidden behind a full-size output
	e.SetSize(40, 10)
	first := strings.SplitN(ansi.Strip(e.View(Highlight{})), "\n", 2)[0]
	if strings.TrimSpace(first) != "1 a" {
		t.Errorf("first line must be visible again when there is room:\n%s", e.View(Highlight{}))
	}
}

func TestViewBeforeSize(t *testing.T) {
	e := New()
	e.SetValue("select 1")
	_ = e.View(Highlight{}) // must not panic before the first SetSize
	if x, y := e.ScreenCursor(); y != 0 || x < 0 {
		t.Errorf("cursor = %d,%d", x, y)
	}
}

func TestSyntaxColours(t *testing.T) {
	e := newWith("select 1;\nselect 2;")
	red := lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	s := DefaultStyles()
	s.Syntax = []lipgloss.Style{{}, red}
	e.SetStyles(s)
	tokens := []Token{{Start: 0, End: 6, Kind: 1}, {Start: 10, End: 16, Kind: 1}}

	plain := e.View(Highlight{})
	coloured := e.View(Highlight{Tokens: tokens})
	if plain == coloured {
		t.Fatal("tokens must colour the text")
	}
	if !strings.Contains(coloured, red.Render("select")) {
		t.Error("a keyword outside any highlight is drawn in its colour")
	}
	current := e.View(Highlight{Start: 0, End: 9, On: true, DimOthers: true, Tokens: tokens})
	if !strings.Contains(current, red.Bold(true).Render("select")) {
		t.Error("the statement that will run keeps its colours, bold")
	}
	if strings.Count(current, red.Render("select")) != 0 {
		t.Error("the other statement is dimmed, not coloured")
	}
	if ansi.Strip(current) != ansi.Strip(plain) {
		t.Error("colouring must not change the text")
	}
}

func TestReplaceRange(t *testing.T) {
	e := newWith("select 1;\nselect  a,b from t;\nselect 3;")
	start := len("select 1;\n")
	end := start + len("select  a,b from t;")
	e.ReplaceRange(start, end, "select a, b\n  from t;")
	if want := "select 1;\nselect a, b\n  from t;\nselect 3;"; e.Value() != want {
		t.Fatalf("Value = %q, want %q", e.Value(), want)
	}
	if r, c := e.Cursor(); r != 1 || c != 0 {
		t.Errorf("cursor = %d,%d, want the start of the new text", r, c)
	}
	keys(t, e, "u")
	if e.Value() != "select 1;\nselect  a,b from t;\nselect 3;" {
		t.Errorf("one undo restores the original: %q", e.Value())
	}
	if keys(t, e, "=") != Format {
		t.Error("= asks for formatting")
	}
	if keys(t, e, "f=") == Format {
		t.Error("f= is a find, not a format")
	}
}

func TestRelativeNumber(t *testing.T) {
	e := newWith("a\nb\nc\nd")
	e.SetRelativeNumber(true)
	keys(t, e, "jj")
	nums := []string{}
	for _, l := range strings.Split(ansi.Strip(e.View(Highlight{})), "\n")[:4] {
		nums = append(nums, strings.Fields(l)[0])
	}
	if strings.Join(nums, " ") != "2 1 3 1" {
		t.Errorf("numbers = %v, want distances with the cursor line absolute (2 1 3 1)", nums)
	}
}

func TestInsertEscape(t *testing.T) {
	clock := time.Unix(0, 0)
	e := newWith("")
	e.now = func() time.Time { return clock }
	e.SetInsertEscape("jk")

	keys(t, e, "iab")
	keys(t, e, "j")
	clock = clock.Add(200 * time.Millisecond)
	keys(t, e, "k")
	if e.Mode() != Normal || e.Value() != "ab" {
		t.Fatalf("jk typed quickly leaves insert mode: mode=%v value=%q", e.Mode(), e.Value())
	}
	if r, c := e.Cursor(); r != 0 || c != 1 {
		t.Errorf("cursor = %d,%d, want on the last typed character", r, c)
	}

	keys(t, e, "A")
	keys(t, e, "j")
	clock = clock.Add(2 * time.Second)
	keys(t, e, "k")
	if e.Mode() != Insert || e.Value() != "abjk" {
		t.Errorf("jk typed slowly is text: mode=%v value=%q", e.Mode(), e.Value())
	}
	keys(t, e, "jx")
	clock = clock.Add(100 * time.Millisecond)
	keys(t, e, "k")
	if e.Value() != "abjkjxk" {
		t.Errorf("another key between j and k breaks the sequence: %q", e.Value())
	}
}

func TestCompleteWord(t *testing.T) {
	e := newWith("select * from or\nlimit 1")
	keys(t, e, "A")
	e.CompleteWord(14, "orders")
	if e.Value() != "select * from orders\nlimit 1" || e.Mode() != Insert || e.Offset() != 20 {
		t.Fatalf("value %q mode %v offset %d", e.Value(), e.Mode(), e.Offset())
	}
	keys(t, e, " o<esc>u")
	if e.Value() != "select * from or\nlimit 1" {
		t.Errorf("one undo takes back the whole insert, the completion too: %q", e.Value())
	}
}
