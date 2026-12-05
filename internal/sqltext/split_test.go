package sqltext

import (
	"reflect"
	"testing"
)

func texts(src string) []string {
	var out []string
	for _, s := range Split(src) {
		out = append(out, src[s.Start:s.End])
	}
	return out
}

func TestSplit(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{"empty", "", nil},
		{"only whitespace", " \n\t ", nil},
		{"one without semicolon", "select 1", []string{"select 1"}},
		{"one with semicolon", "select 1;", []string{"select 1;"}},
		{"two", "select 1; select 2;", []string{"select 1;", "select 2;"}},
		{"leading and trailing space trimmed", "\n  select 1 ;  \n", []string{"select 1 ;"}},
		{"empty statements dropped", ";; select 1;;", []string{"select 1;"}},
		{"only a comment is not a statement", "-- just a note\n", nil},
		{"semicolon in single quotes", "select 'a;b'; select 2", []string{"select 'a;b';", "select 2"}},
		{"doubled quote inside string", "select 'it''s;'; select 2", []string{"select 'it''s;';", "select 2"}},
		{"backslash escape in E string", `select E'a\';b'; select 2`, []string{`select E'a\';b';`, "select 2"}},
		{"backslash is literal in plain string", `select 'a\'; select 2`, []string{`select 'a\';`, "select 2"}},
		{"semicolon in identifier", `select 1 as "a;b"; select 2`, []string{`select 1 as "a;b";`, "select 2"}},
		{"semicolon in line comment", "select 1 -- x;y\n; select 2", []string{"select 1 -- x;y\n;", "select 2"}},
		{"semicolon in block comment", "select /* ; */ 1; select 2", []string{"select /* ; */ 1;", "select 2"}},
		{"nested block comment", "select /* a /* ; */ ; */ 1; select 2", []string{"select /* a /* ; */ ; */ 1;", "select 2"}},
		{"dollar quote", "do $$ begin perform 1; end $$; select 2", []string{"do $$ begin perform 1; end $$;", "select 2"}},
		{"tagged dollar quote", "select $f$ a; $$ b $f$; select 2", []string{"select $f$ a; $$ b $f$;", "select 2"}},
		{"positional parameter is not a dollar quote", "select $1; select 2", []string{"select $1;", "select 2"}},
		{"dollar inside identifier is not a quote", "select a$b; select 2", []string{"select a$b;", "select 2"}},
		{"unterminated string swallows the rest", "select 'abc; select 2", []string{"select 'abc; select 2"}},
		{"comment before statement belongs to it", "-- count\nselect 1;", []string{"-- count\nselect 1;"}},
		{"a meta-command ends at the newline", "\\dt\nselect 1;", []string{"\\dt", "select 1;"}},
		{"a meta-command with an argument", "select 1;\n  \\d orders \n\\l", []string{"select 1;", "\\d orders", "\\l"}},
		{"a backslash inside a statement is not a meta-command", "select '\\dt', 1;", []string{"select '\\dt', 1;"}},
		{"a meta-command at the end of the buffer", "\\x", []string{"\\x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := texts(tt.src); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Split(%q)\n got %q\nwant %q", tt.src, got, tt.want)
			}
		})
	}
}

func TestAt(t *testing.T) {
	src := "select 1;\n\nselect 2;\n"
	//      0123456789 0 1234567890
	stmts := Split(src)

	tests := []struct {
		name   string
		offset int
		want   string
		ok     bool
	}{
		{"start of first", 0, "select 1;", true},
		{"on the semicolon", 8, "select 1;", true},
		{"right after the semicolon", 9, "select 1;", true},
		{"blank line between belongs to the previous", 10, "select 1;", true},
		{"start of second", 11, "select 2;", true},
		{"end of buffer", len(src), "select 2;", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, ok := At(stmts, tt.offset)
			if ok != tt.ok {
				t.Fatalf("ok = %v, want %v", ok, tt.ok)
			}
			if got := src[s.Start:s.End]; got != tt.want {
				t.Errorf("At(%d) = %q, want %q", tt.offset, got, tt.want)
			}
		})
	}

	t.Run("cursor before the first statement picks the first", func(t *testing.T) {
		src := "\n\n  select 1"
		s, ok := At(Split(src), 0)
		if !ok || src[s.Start:s.End] != "select 1" {
			t.Errorf("got %q ok=%v", src[s.Start:s.End], ok)
		}
	})

	t.Run("no statements", func(t *testing.T) {
		if _, ok := At(nil, 0); ok {
			t.Error("want ok=false")
		}
	})
}

// FuzzSplit checks the invariants the editor relies on: ranges are inside
// the source, ordered, non-overlapping and never start or end on blanks.
func FuzzSplit(f *testing.F) {
	for _, s := range []string{"select 1; select 2", "$$;$$", "'';", `E'\'`, "/* /* */", "--;\n;", "$a$;$a", "\"\";"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		prev := 0
		for _, s := range Split(src) {
			if s.Start < prev || s.Start >= s.End || s.End > len(src) {
				t.Fatalf("bad range %+v after %d in %q", s, prev, src)
			}
			if isSpace(src[s.Start]) || isSpace(src[s.End-1]) {
				t.Fatalf("range %+v has blank edges in %q", s, src)
			}
			prev = s.End
		}
	})
}
