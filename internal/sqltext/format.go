package sqltext

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/dimitri/sqlfmt/format"
)

// ErrChanged means the formatter's output would change the query itself,
// not only its layout; the caller keeps the original.
var ErrChanged = errors.New("the formatter would change the query, not just its layout")

// Format lays out SQL in the "river" style of dimitri/sqlfmt. It checks its
// own work: apart from whitespace and the case of keywords and names, the
// result must be the same text, and every string literal must be byte for
// byte the same. Otherwise it returns ErrChanged.
func Format(sql string) (string, error) {
	out, err := formatSafely(sql)
	if err != nil {
		return "", fmt.Errorf("format: %w", err)
	}
	out = strings.TrimRight(out, "\n")
	if !sameQuery(sql, out) {
		return "", ErrChanged
	}
	return out, nil
}

func formatSafely(sql string) (out string, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("formatter failed: %v", r)
		}
	}()
	return format.Format(strings.NewReader(sql))
}

func sameQuery(a, b string) bool {
	squash := func(s string) string {
		return strings.ToLower(strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, s))
	}
	if squash(a) != squash(b) {
		return false
	}
	return strings.Join(literals(a), "\x00") == strings.Join(literals(b), "\x00")
}

func literals(s string) []string {
	var out []string
	for _, sp := range Highlight(s) {
		if sp.Kind == String {
			out = append(out, s[sp.Start:sp.End])
		}
	}
	return out
}
