// Package edit turns a change to a result cell into an UPDATE, only when
// the result proves which row the cell came from.
//
// The proof uses where the server says each result column came from (a
// table and a column number; nothing for anything computed) and the
// catalog: the column must come straight from an ordinary or partitioned
// table, appear once, and the result must hold every column of that table's
// primary key, each once. A view, a table without a primary key, a
// self-join, a computed or generated column, and the key columns
// themselves are not editable, and Check says why.
//
// The UPDATE is text for the user to read and run, never run here. It
// guards against lost updates by also matching the value the user saw, and
// is marked to expect exactly one row.
package edit

import (
	"errors"
	"fmt"
	"strings"

	"github.com/2SSK/pgterm/internal/db"
)

// ExpectOneRow starts every generated UPDATE, so a run that changes other
// than one row can be flagged.
const ExpectOneRow = "-- pgterm edit: expects 1 row; the last condition is the value you saw"

// ErrUnchanged is an edit that leaves the value as it was.
var ErrUnchanged = errors.New("the value is unchanged")

// Target is a cell's column, proven editable.
type Target struct {
	Table  string // schema.table, quoted
	Only   bool   // UPDATE ONLY: an ordinary table's inheritance children are other rows
	Column string // quoted
	Col    int    // the column's index in the result
	Keys   []Key  // the primary key, each with its column in the result
}

// Key is a primary-key column and where its value is in the result.
type Key struct {
	Name string // quoted
	Col  int
}

// Check proves that column col of res can be edited, or says why not.
// tables is the catalog entry of every table in res.Sources.
func Check(res db.Result, tables map[uint32]db.Table, col int) (Target, error) {
	if col < 0 || col >= len(res.Sources) {
		return Target{}, errors.New("no such column")
	}
	src := res.Sources[col]
	name := res.Columns[col]
	if src.Table == 0 {
		return Target{}, fmt.Errorf("%s is computed, not a column of a table", name)
	}
	t, ok := tables[src.Table]
	if !ok {
		return Target{}, fmt.Errorf("%s: its table is not in the catalog any more", name)
	}
	switch t.Kind {
	case 'r', 'p':
	case 'v', 'm':
		return Target{}, fmt.Errorf("%s comes from the view %s: edit the table under it", name, t.Name)
	default:
		return Target{}, fmt.Errorf("%s comes from %s, which is not a table", name, t.Name)
	}
	if len(t.Key) == 0 {
		return Target{}, fmt.Errorf("%s has no primary key: pgterm cannot tell its rows apart", t.Name)
	}

	// Where each of the table's columns appears in the result.
	at := map[int16][]int{}
	for i, s := range res.Sources {
		if s.Table == src.Table {
			at[s.Column] = append(at[s.Column], i)
		}
	}
	target := Target{Table: t.Name, Only: t.Kind == 'r', Column: t.Columns[src.Column].Name, Col: col}
	for _, k := range t.Key {
		cols := at[k]
		switch len(cols) {
		case 0:
			return Target{}, fmt.Errorf("the result lacks %s's primary key column %s: add it to the SELECT", t.Name, t.Columns[k].Name)
		case 1:
			target.Keys = append(target.Keys, Key{Name: t.Columns[k].Name, Col: cols[0]})
		default:
			return Target{}, fmt.Errorf("%s's key %s is in the result twice (a self-join?): which row is ambiguous", t.Name, t.Columns[k].Name)
		}
	}
	switch {
	case len(at[src.Column]) > 1:
		return Target{}, fmt.Errorf("%s is in the result twice: which one to change is ambiguous", target.Column)
	case t.Columns[src.Column].Generated:
		return Target{}, fmt.Errorf("%s is generated from other columns", target.Column)
	}
	for _, k := range t.Key {
		if k == src.Column {
			return Target{}, fmt.Errorf("%s is part of the primary key, which identifies the row: change it with your own UPDATE", target.Column)
		}
	}
	return target, nil
}

// Update writes the UPDATE that sets the target column of row to value
// (nil: NULL). It also matches the value the row had when loaded, so a row
// changed since then is not overwritten: the UPDATE then changes 0 rows.
func Update(t Target, row [][]byte, value []byte) (string, error) {
	old := row[t.Col]
	if (old == nil) == (value == nil) && string(old) == string(value) {
		return "", ErrUnchanged
	}
	var b strings.Builder
	b.WriteString(ExpectOneRow + "\nUPDATE ")
	if t.Only {
		b.WriteString("ONLY ")
	}
	b.WriteString(t.Table + "\n   SET " + t.Column + " = " + literal(value) + "\n")
	if err := writeKeys(&b, t, row); err != nil {
		return "", err
	}
	// ::text compares the value as the server printed it, which works for
	// every type, json included (json has no equality operator).
	b.WriteString("   AND " + t.Column + "::text IS NOT DISTINCT FROM " + literal(old) + ";")
	return b.String(), nil
}

// writeKeys writes the WHERE on the row's primary key.
func writeKeys(b *strings.Builder, t Target, row [][]byte) error {
	for i, k := range t.Keys {
		v := row[k.Col]
		if v == nil {
			return fmt.Errorf("this row has no %s row (its key %s is NULL): nothing to edit", t.Table, k.Name)
		}
		if i == 0 {
			b.WriteString(" WHERE ")
		} else {
			b.WriteString("   AND ")
		}
		b.WriteString(k.Name + " = " + literal(v) + "\n")
	}
	return nil
}

// literal quotes a value as PostgreSQL's quote_literal does: quotes doubled,
// and an E” string with doubled backslashes when there is a backslash, so
// it reads the same whatever standard_conforming_strings is. nil is NULL.
func literal(v []byte) string {
	if v == nil {
		return "NULL"
	}
	s := strings.ReplaceAll(string(v), "'", "''")
	if strings.Contains(s, `\`) {
		return "E'" + strings.ReplaceAll(s, `\`, `\\`) + "'"
	}
	return "'" + s + "'"
}
