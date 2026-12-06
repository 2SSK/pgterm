package db

import (
	"context"
	"sort"
	"strconv"
	"strings"
)

// Table is what pgterm needs to know about a table to edit its rows.
type Table struct {
	Name    string // schema.table, quoted by the server where needed
	Kind    byte   // pg_class.relkind: 'r' table, 'p' partitioned, 'v' view, …
	Key     []int16
	Columns map[int16]Column
}

// Column is one column of a Table.
type Column struct {
	Name      string // quoted by the server where needed
	Generated bool   // GENERATED ALWAYS: cannot be set
}

// Tables reads the catalog entries of the tables with these oids: kind,
// primary key and columns. Names are quoted with quote_ident by the server,
// which knows its keywords. A table without a primary key has no Key.
func (db *DB) Tables(ctx context.Context, oids []uint32) (map[uint32]Table, error) {
	out := map[uint32]Table{}
	if len(oids) == 0 {
		return out, nil
	}
	list := make([]string, len(oids))
	for i, oid := range oids {
		list[i] = strconv.FormatUint(uint64(oid), 10) // numbers only: nothing to quote
	}
	res, err := db.Query(ctx, `SELECT c.oid, quote_ident(n.nspname) || '.' || quote_ident(c.relname), c.relkind,
       a.attnum, quote_ident(a.attname), a.attgenerated <> '',
       coalesce(a.attnum = ANY (i.indkey::int2[]), false)
  FROM pg_class c
  JOIN pg_namespace n ON n.oid = c.relnamespace
  JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
  LEFT JOIN pg_index i ON i.indrelid = c.oid AND i.indisprimary
 WHERE c.oid IN (`+strings.Join(list, ", ")+`)`, 0)
	if err != nil {
		return nil, err
	}
	for _, r := range res.Rows {
		oid, _ := strconv.ParseUint(string(r[0]), 10, 32)
		attnum, _ := strconv.Atoi(string(r[3]))
		t, ok := out[uint32(oid)]
		if !ok {
			t = Table{Name: string(r[1]), Kind: r[2][0], Columns: map[int16]Column{}}
		}
		t.Columns[int16(attnum)] = Column{Name: string(r[4]), Generated: string(r[5]) == "t"}
		if string(r[6]) == "t" {
			t.Key = append(t.Key, int16(attnum))
		}
		out[uint32(oid)] = t
	}
	for oid, t := range out {
		sort.Slice(t.Key, func(i, j int) bool { return t.Key[i] < t.Key[j] })
		out[oid] = t
	}
	return out, nil
}
