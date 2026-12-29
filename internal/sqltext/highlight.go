package sqltext

import (
	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/chroma/v3/lexers"
)

// Kind is what a piece of SQL is, for colouring. Plain names and spaces
// have no kind and get no span.
type Kind int

const (
	Plain Kind = iota
	Keyword
	String
	Number
	Comment
	Operator
	Function
	Type
	Variable
)

// Span is a coloured byte range [Start, End) of the source.
type Span struct {
	Start, End int
	Kind       Kind
}

var (
	lexer     = lexers.Get("postgresql")
	bashLexer = lexers.Get("bash")
)

// Highlight colours SQL with chroma's PostgreSQL lexer. Adjacent tokens of
// the same kind merge into one span. It never fails: on a lexer error it
// returns what it has so far.
func Highlight(src string) []Span { return highlight(lexer, src) }

// HighlightBash colours a script with chroma's bash lexer, in the same kinds.
func HighlightBash(src string) []Span { return highlight(bashLexer, src) }

func highlight(lexer chroma.Lexer, src string) (spans []Span) {
	defer func() {
		_ = recover() // chroma's iterator panics if lexing fails mid-stream
	}()
	it, err := lexer.Tokenise(src, chroma.WithEnsureLF(false))
	if err != nil {
		return nil
	}

	var toks []chroma.Token
	for tok := range it {
		toks = append(toks, tok)
	}

	off := 0
	for i, tok := range toks {
		start := off
		off += len(tok.Value)
		k := kindOf(tok.Type)
		if tok.Type == chroma.Name && nextIsParen(toks[i+1:]) {
			k = Function
		}
		if k == Plain || off == start {
			continue
		}
		if n := len(spans); n > 0 && spans[n-1].Kind == k && spans[n-1].End == start {
			spans[n-1].End = off
			continue
		}
		spans = append(spans, Span{Start: start, End: off, Kind: k})
	}
	return spans
}

func nextIsParen(rest []chroma.Token) bool {
	for _, t := range rest {
		if t.Value == "" {
			continue
		}
		return t.Value == "("
	}
	return false
}

func kindOf(t chroma.TokenType) Kind {
	switch {
	case t == chroma.NameBuiltin || t == chroma.KeywordType:
		return Type
	case t == chroma.NameVariable:
		return Variable
	case t.InCategory(chroma.Keyword):
		return Keyword
	case t.InCategory(chroma.Comment):
		return Comment
	case t.InSubCategory(chroma.LiteralString):
		return String
	case t.InSubCategory(chroma.LiteralNumber):
		return Number
	case t.InCategory(chroma.Operator):
		return Operator
	case t == chroma.NameFunction:
		return Function
	}
	return Plain
}

// Highlighter colours a whole buffer statement by statement, remembering
// each piece by its text: an edit re-lexes only the statement it touched.
// Pieces that leave the buffer are forgotten on the next call.
type Highlighter struct {
	cache map[string][]Span
}

func NewHighlighter() *Highlighter {
	return &Highlighter{cache: map[string][]Span{}}
}

// Spans returns the spans for src, with offsets into src.
func (h *Highlighter) Spans(src string) []Span {
	next := make(map[string][]Span, len(h.cache))
	var out []Span
	piece := func(from, to int) {
		if from >= to {
			return
		}
		text := src[from:to]
		spans, ok := h.cache[text]
		if !ok {
			spans = Highlight(text)
		}
		next[text] = spans
		for _, s := range spans {
			out = append(out, Span{Start: from + s.Start, End: from + s.End, Kind: s.Kind})
		}
	}
	at := 0
	for _, st := range Split(src) {
		piece(at, st.Start) // comments and blanks between statements
		piece(st.Start, st.End)
		at = st.End
	}
	piece(at, len(src))
	h.cache = next
	return out
}
