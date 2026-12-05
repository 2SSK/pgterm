package sqltext

import (
	"strings"
	"unicode"
)

// keywords returns the leading words of a statement, lowercased, skipping
// comments. It stops at the first character that is not part of a word, so
// identifiers in quotes or parentheses end the scan.
func keywords(stmt string, n int) []string {
	var out []string
	i := 0
	for len(out) < n && i < len(stmt) {
		c := stmt[i]
		switch {
		case isSpace(c):
			i++
		case c == '-' && next(stmt, i) == '-':
			i = skipTo(stmt, i+2, "\n")
		case c == '/' && next(stmt, i) == '*':
			i = skipBlockComment(stmt, i+2)
		case unicode.IsLetter(rune(c)) || c == '_':
			j := i
			for j < len(stmt) && (isIdent(stmt[j]) && stmt[j] != '$') {
				j++
			}
			out = append(out, strings.ToLower(stmt[i:j]))
			i = j
		default:
			return out
		}
	}
	return out
}

// TransactionControl reports whether stmt begins, ends or marks a
// transaction itself, so pgterm must not wrap it in a BEGIN of its own.
func TransactionControl(stmt string) bool {
	k := keywords(stmt, 1)
	if len(k) == 0 {
		return false
	}
	switch k[0] {
	case "begin", "start", "commit", "end", "rollback", "abort", "savepoint", "release":
		return true
	}
	return false
}

// NoTransaction reports whether stmt cannot run inside a transaction block
// (SQLSTATE 25001): VACUUM, CONCURRENTLY index builds and drops, REINDEX
// SYSTEM/DATABASE/CONCURRENTLY, CREATE/DROP DATABASE and TABLESPACE, ALTER
// SYSTEM.
func NoTransaction(stmt string) bool {
	k := keywords(stmt, 5)
	has := func(w string) bool {
		for _, x := range k {
			if x == w {
				return true
			}
		}
		return false
	}
	if len(k) == 0 {
		return false
	}
	switch k[0] {
	case "vacuum":
		return true
	case "reindex":
		return has("concurrently") || has("system") || has("database")
	case "alter":
		return len(k) > 1 && k[1] == "system"
	case "create", "drop":
		if len(k) > 1 && (k[1] == "database" || k[1] == "tablespace") {
			return true
		}
		// CREATE [UNIQUE] INDEX CONCURRENTLY, DROP INDEX CONCURRENTLY
		return has("index") && has("concurrently")
	}
	return false
}
