package meta

import (
	"errors"
	"strings"
	"unicode"
)

// Copy is \copy, as psql does it: to a file, the server streams rows with
// COPY … TO STDOUT and pgterm writes them; from a file, pgterm streams it to
// COPY … FROM STDIN.
type Copy struct {
	SQL  string // COPY <target> TO STDOUT … or COPY <table> FROM STDIN …
	Path string // the file on this machine, as written
	From bool   // loading the file into a table
}

// parseCopy reads psql's syntax:
//
//	\copy { table [(columns)] | (query) } to { 'file' | file } [ [with] options ]
//	\copy table [(columns)] from { 'file' | file } [ [with] options ]
//
// The options go to COPY unchanged: csv header, (format csv, header), …
func parseCopy(rest string) (Command, error) {
	rest = strings.TrimSuffix(strings.TrimSpace(rest), ";")
	target, dir, after, ok := splitDirection(rest)
	switch {
	case !ok:
		return Command{}, errors.New(`\copy needs a table or (query), then to or from 'file': \copy (select …) to 'out.csv' csv header`)
	case dir == "from" && strings.HasPrefix(target, "("):
		return Command{}, errors.New(`\copy … from loads into a table, not a (query)`)
	}
	path, options, err := copyFile(after)
	if err != nil {
		return Command{}, err
	}
	switch strings.ToLower(path) {
	case "stdout", "pstdout":
		return Command{}, errors.New(`\copy … to stdout prints nothing in pgterm: run the query instead`)
	case "stdin", "pstdin":
		return Command{}, errors.New(`\copy … from stdin has nothing to read in pgterm: name a file`)
	case "program":
		return Command{}, errors.New(`\copy works with files only: no program`)
	}
	if dir == "from" {
		sql := "COPY " + target + " FROM STDIN"
		if options != "" {
			sql += " " + options
		}
		return Command{Copy: &Copy{SQL: sql, Path: path, From: true}}, nil
	}
	sql := "COPY " + target + " TO STDOUT"
	if options != "" {
		sql += " " + options
	}
	return Command{Copy: &Copy{SQL: sql, Path: path}}, nil
}

// splitDirection finds the first "to" or "from" outside parentheses and
// quotes.
func splitDirection(s string) (target, dir, after string, ok bool) {
	depth, quote := 0, byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth--
		case depth == 0 && (i == 0 || isSpace(s[i-1])):
			for _, w := range []string{"to", "from"} {
				end := i + len(w)
				if end <= len(s) && strings.EqualFold(s[i:end], w) && (end == len(s) || isSpace(s[end])) {
					target = strings.TrimSpace(s[:i])
					return target, w, strings.TrimSpace(s[end:]), target != ""
				}
			}
		}
	}
	return "", "", "", false
}

// copyFile reads the file name, quoted ('it”s.csv') or bare, and returns
// what follows, without a leading "with" that COPY does not need.
func copyFile(s string) (path, options string, err error) {
	switch {
	case s == "":
		return "", "", errors.New(`\copy … to needs a file: to 'out.csv'`)
	case s[0] == '\'':
		var b strings.Builder
		for i := 1; i < len(s); i++ {
			if s[i] == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					b.WriteByte('\'')
					i++
					continue
				}
				path, options = b.String(), strings.TrimSpace(s[i+1:])
				break
			}
			b.WriteByte(s[i])
			if i == len(s)-1 {
				return "", "", errors.New(`\copy: the file name's quote is not closed`)
			}
		}
	default:
		end := strings.IndexFunc(s, unicode.IsSpace)
		if end < 0 {
			end = len(s)
		}
		path, options = s[:end], strings.TrimSpace(s[end:])
	}
	if path == "" {
		return "", "", errors.New(`\copy … to needs a file: to 'out.csv'`)
	}
	if len(options) >= 4 && strings.EqualFold(options[:4], "with") && (len(options) == 4 || !isLetter(options[4])) {
		options = strings.TrimSpace(options[4:])
	}
	return path, options, nil
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
