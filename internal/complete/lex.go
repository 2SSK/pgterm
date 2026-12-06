package complete

import (
	"strings"
	"unicode/utf8"
)

// token is a piece of SQL. Kinds: 'w' word, 'q' quoted identifier,
// 's' string, 'c' comment, 'p' punctuation (one character).
type token struct {
	kind       byte
	text       string
	start, end int
	open       bool // a string or comment that runs to the end of the text
}

func isWordByte(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// lex splits SQL into tokens, enough to know where names, strings and
// comments are; it is not a parser.
func lex(src string) []token {
	var out []token
	i := 0
	for i < len(src) {
		c := src[i]
		start := i
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
			continue
		case strings.HasPrefix(src[i:], "--"):
			end := strings.IndexByte(src[i:], '\n')
			open := end < 0
			if open {
				end = len(src) - i
			}
			i += end
			out = append(out, token{kind: 'c', start: start, end: i, open: open})
			continue
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			open := end < 0
			if open {
				i = len(src)
			} else {
				i += end + 4
			}
			out = append(out, token{kind: 'c', start: start, end: i, open: open})
			continue
		case c == '\'' || c == '"':
			i++
			open := true
			for i < len(src) {
				if src[i] == c {
					if i+1 < len(src) && src[i+1] == c {
						i += 2
						continue
					}
					i++
					open = false
					break
				}
				i++
			}
			kind := byte('s')
			if c == '"' {
				kind = 'q'
			}
			out = append(out, token{kind: kind, text: src[start:i], start: start, end: i, open: open})
			continue
		case c == '$':
			if tag, ok := dollarTag(src[i:]); ok {
				end := strings.Index(src[i+len(tag):], tag)
				open := end < 0
				if open {
					i = len(src)
				} else {
					i += len(tag) + end + len(tag)
				}
				out = append(out, token{kind: 's', start: start, end: i, open: open})
				continue
			}
		}
		if isWordByte(c) {
			for i < len(src) && isWordByte(src[i]) {
				i++
			}
			out = append(out, token{kind: 'w', text: src[start:i], start: start, end: i})
			continue
		}
		_, size := utf8.DecodeRuneInString(src[i:])
		i += size
		out = append(out, token{kind: 'p', text: src[start:i], start: start, end: i})
	}
	return out
}

// dollarTag reads $tag$ at the start of s.
func dollarTag(s string) (string, bool) {
	for j := 1; j < len(s); j++ {
		switch c := s[j]; {
		case c == '$':
			return s[:j+1], true
		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || j > 1 && c >= '0' && c <= '9':
		default:
			return "", false
		}
	}
	return "", false
}

// name is a word or quoted identifier as the server sees it: unquoted
// words fold to lower case.
func (t token) name() string {
	if t.kind == 'q' {
		return strings.ReplaceAll(strings.Trim(t.text, `"`), `""`, `"`)
	}
	return strings.ToLower(t.text)
}

func (t token) is(words ...string) bool {
	if t.kind != 'w' {
		return false
	}
	l := strings.ToLower(t.text)
	for _, w := range words {
		if l == w {
			return true
		}
	}
	return false
}
