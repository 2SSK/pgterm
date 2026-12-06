package db

import (
	"context"
	"strings"
	"testing"
)

func TestTables(t *testing.T) {
	conn := connect(t)
	ctx := context.Background()
	if err := conn.SetWrite(ctx, true); err != nil { // temporary tables only
		t.Fatal(err)
	}
	for _, sql := range []string{
		`CREATE TEMP TABLE "Order Items" (order_id int, line int, "select" text, total int GENERATED ALWAYS AS (line * 2) STORED, PRIMARY KEY (order_id, line))`,
		`CREATE TEMP TABLE no_key (a int)`,
		`CREATE TEMP VIEW items_view AS SELECT * FROM "Order Items"`,
	} {
		if _, err := conn.Query(ctx, sql, 0); err != nil {
			t.Fatal(err)
		}
	}
	res, err := conn.Query(ctx, `SELECT i.line, i."select", i.total, n.a, v.order_id FROM "Order Items" i, no_key n, items_view v`, 0)
	if err != nil {
		t.Fatal(err)
	}
	var oids []uint32
	for _, s := range res.Sources {
		oids = append(oids, s.Table)
	}
	tables, err := conn.Tables(ctx, oids)
	if err != nil {
		t.Fatal(err)
	}
	items := tables[res.Sources[0].Table]
	if items.Kind != 'r' || len(items.Key) != 2 || items.Key[0] != 1 || items.Key[1] != 2 {
		t.Errorf("composite key: %+v", items)
	}
	if !strings.HasSuffix(items.Name, `."Order Items"`) {
		t.Errorf("quoted name: %q", items.Name)
	}
	if c := items.Columns[res.Sources[1].Column]; c.Name != `"select"` || c.Generated {
		t.Errorf("a keyword column is quoted: %+v", c)
	}
	if c := items.Columns[res.Sources[2].Column]; !c.Generated {
		t.Errorf("generated column: %+v", c)
	}
	if nk := tables[res.Sources[3].Table]; len(nk.Key) != 0 || nk.Kind != 'r' {
		t.Errorf("no key: %+v", nk)
	}
	if v := tables[res.Sources[4].Table]; v.Kind != 'v' {
		t.Errorf("a view's columns come from the view: %+v", v)
	}
}
