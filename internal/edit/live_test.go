package edit

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/2SSK/pgterm/internal/db"
)

// TestLive runs generated UPDATEs on a real server, in a transaction that
// is rolled back: values round-trip exactly, one row changes, and a row
// changed since it was read is left alone.
func TestLive(t *testing.T) {
	dsn := os.Getenv("PGTERM_DSN")
	if dsn == "" {
		t.Skip("PGTERM_DSN not set")
	}
	ctx := context.Background()
	conn, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	must := func(sql string) db.Result {
		t.Helper()
		res, err := conn.Query(ctx, sql, 0)
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return res
	}
	if err := conn.SetWrite(ctx, true); err != nil {
		t.Fatal(err)
	}
	must("BEGIN")
	defer func() { _ = conn.Rollback(ctx) }()
	must(`CREATE TEMP TABLE "Edit Me" (id int, k text, t text, j json, jb jsonb, ts timestamptz, b bytea, n numeric, PRIMARY KEY (id, k))`)
	must(`INSERT INTO "Edit Me" VALUES (1, 'a', 'old', '{"x": 1}', '{"x": 1}', '2026-01-01 10:00+00', '\x00ff', 1.50), (2, 'a', 'other', null, null, null, null, null)`)

	read := func() db.Result {
		t.Helper()
		return must(`SELECT id, k, t, j, jb, ts, b, n FROM "Edit Me" WHERE id = 1`)
	}
	res := read()
	var oids []uint32
	for _, s := range res.Sources {
		oids = append(oids, s.Table)
	}
	tables, err := conn.Tables(ctx, oids)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		col   int
		value string
	}{
		{2, `it's a "quote" and a \backslash and ünïcode ✓`},
		{3, `{"y": [1, 2], "z": "a'b"}`},
		{4, `{"y": [1, 2]}`},
		{5, "2026-12-06 11:42:38.5+05:30"},
		{6, `\xdeadbeef`},
		{7, "12345678901234567890.123456789"},
	} {
		res := read()
		target, err := Check(res, tables, tc.col)
		if err != nil {
			t.Fatal(err)
		}
		sql, err := Update(target, res.Rows[0], []byte(tc.value))
		if err != nil {
			t.Fatal(err)
		}
		if got := must(sql).Tag; got != "UPDATE 1" {
			t.Fatalf("%s\n→ %s, want UPDATE 1", sql, got)
		}
		back := must(`SELECT (SELECT ` + res.Columns[tc.col] + ` FROM "Edit Me" WHERE id = 1)::text = ` + literal([]byte(tc.value)) + `::` + strings.Fields(res.Types[tc.col])[0] + `::text`)
		if string(back.Rows[0][0]) != "t" {
			t.Errorf("column %s did not round-trip %q", res.Columns[tc.col], tc.value)
		}
	}

	t.Run("a row changed since it was read is not overwritten", func(t *testing.T) {
		res := read()
		target, _ := Check(res, tables, 2)
		sql, _ := Update(target, res.Rows[0], []byte("mine"))
		must(`UPDATE "Edit Me" SET t = 'theirs' WHERE id = 1`) // someone else, meanwhile
		if got := must(sql).Tag; got != "UPDATE 0" {
			t.Errorf("got %s, want UPDATE 0", got)
		}
		if v := must(`SELECT t FROM "Edit Me" WHERE id = 1`).Rows[0][0]; string(v) != "theirs" {
			t.Errorf("overwritten: %s", v)
		}
	})
	t.Run("NULL, and from NULL", func(t *testing.T) {
		res := read()
		target, _ := Check(res, tables, 7)
		sql, _ := Update(target, res.Rows[0], nil)
		if got := must(sql).Tag; got != "UPDATE 1" {
			t.Fatalf("%s → %s", sql, got)
		}
		res = read()
		sql, _ = Update(target, res.Rows[0], []byte("2"))
		if got := must(sql).Tag; got != "UPDATE 1" {
			t.Errorf("%s → %s", sql, got)
		}
	})
}
