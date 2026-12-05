// Package sqltext finds statement boundaries in SQL text without parsing it.
// A line starting with a backslash is a psql meta-command, a statement of
// its own up to the newline.
//
// It understands only what can hide a semicolon: single-quoted strings
// (including E” escapes), double-quoted identifiers, dollar quotes, line
// comments and nested block comments. Bodies of BEGIN ATOMIC … END functions
// are not recognised and split at their inner semicolons.
package sqltext

import "strings"

// Statement is a byte range of the source: Start is the first non-blank byte,
// End is exclusive and includes the terminating semicolon when there is one.
type Statement struct {
	Start, End int
}

// Split returns the statements in src in order. Ranges holding only
// whitespace, comments or semicolons are dropped.
func Split(src string) []Statement {
	var (
		out      []Statement
		segStart int
		hasCode  bool
	)
	emit := func(end int) {
		if hasCode {
			s := Statement{Start: segStart, End: end}
			for s.Start < s.End && isSpace(src[s.Start]) {
				s.Start++
			}
			for s.End > s.Start && isSpace(src[s.End-1]) {
				s.End--
			}
			out = append(out, s)
		}
		hasCode = false
	}

	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '\\' && !hasCode:
			// A psql meta-command (\dt, \d name) is a statement of its own
			// that ends at the newline, as in psql.
			end := skipTo(src, i, "\n")
			stmt := Statement{Start: i, End: end}
			for stmt.End > stmt.Start && isSpace(src[stmt.End-1]) {
				stmt.End--
			}
			out = append(out, stmt)
			segStart = end
			i = end - 1
		case c == ';':
			emit(i + 1)
			segStart = i + 1
		case c == '-' && next(src, i) == '-':
			i = skipTo(src, i+2, "\n") - 1
		case c == '/' && next(src, i) == '*':
			i = skipBlockComment(src, i+2) - 1
		case c == '\'':
			hasCode = true
			i = skipString(src, i+1, isEscapeString(src, i)) - 1
		case c == '"':
			hasCode = true
			i = skipQuoted(src, i+1, '"') - 1
		case c == '$' && (i == 0 || !isIdent(src[i-1])):
			hasCode = true
			if tag, ok := dollarTag(src, i); ok {
				i = skipTo(src, i+len(tag), tag) - 1
			}
		case !isSpace(c):
			hasCode = true
		}
	}
	emit(len(src))
	return out
}

// At returns the statement under offset: the one containing it, else the
// nearest one before it, else the first one.
func At(stmts []Statement, offset int) (Statement, bool) {
	if len(stmts) == 0 {
		return Statement{}, false
	}
	found := stmts[0]
	for _, s := range stmts {
		if s.Start > offset {
			break
		}
		found = s
	}
	return found, true
}

func next(src string, i int) byte {
	if i+1 < len(src) {
		return src[i+1]
	}
	return 0
}

// skipTo returns the index just past the first occurrence of end at or after
// from, or len(src) if there is none.
func skipTo(src string, from int, end string) int {
	if from > len(src) {
		return len(src)
	}
	j := strings.Index(src[from:], end)
	if j < 0 {
		return len(src)
	}
	return from + j + len(end)
}

func skipBlockComment(src string, i int) int {
	depth := 1
	for i < len(src) {
		switch {
		case src[i] == '/' && next(src, i) == '*':
			depth++
			i += 2
		case src[i] == '*' && next(src, i) == '/':
			depth--
			i += 2
			if depth == 0 {
				return i
			}
		default:
			i++
		}
	}
	return len(src)
}

// skipString returns the index past the closing quote. A doubled quote is an
// escaped quote; in E” strings a backslash escapes the next byte.
func skipString(src string, i int, backslash bool) int {
	for i < len(src) {
		switch {
		case backslash && src[i] == '\\':
			i += 2
		case src[i] == '\'' && next(src, i) == '\'':
			i += 2
		case src[i] == '\'':
			return i + 1
		default:
			i++
		}
	}
	return len(src)
}

func skipQuoted(src string, i int, q byte) int {
	for i < len(src) {
		if src[i] == q {
			if next(src, i) == q {
				i += 2
				continue
			}
			return i + 1
		}
		i++
	}
	return len(src)
}

func isEscapeString(src string, quote int) bool {
	if quote == 0 || (src[quote-1] != 'E' && src[quote-1] != 'e') {
		return false
	}
	return quote == 1 || !isIdent(src[quote-2])
}

// dollarTag returns the opening tag ($$ or $name$) starting at i.
func dollarTag(src string, i int) (string, bool) {
	j := i + 1
	if j < len(src) && src[j] >= '0' && src[j] <= '9' {
		return "", false // $1 is a parameter
	}
	for j < len(src) && isIdent(src[j]) && src[j] != '$' {
		j++
	}
	if j < len(src) && src[j] == '$' {
		return src[i : j+1], true
	}
	return "", false
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

func isIdent(c byte) bool {
	return c == '_' || c == '$' || c >= 0x80 ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}
