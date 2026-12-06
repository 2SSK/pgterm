package db

import (
	"context"
	"slices"
	"testing"
)

func TestCatalog(t *testing.T) {
	conn := connect(t)
	ctx := context.Background()
	if err := conn.SetWrite(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := conn.Begin(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Rollback(ctx) }()
	if _, err := conn.Batch(ctx, `CREATE SCHEMA cat_test;
CREATE TABLE cat_test."Mixed Case" (id int, "Order" text, gone int);
ALTER TABLE cat_test."Mixed Case" DROP COLUMN gone;
CREATE FUNCTION cat_test.f(int) RETURNS int LANGUAGE sql AS 'select 1';
CREATE FUNCTION cat_test.f(text) RETURNS int LANGUAGE sql AS 'select 1';`, 0); err != nil {
		t.Fatal(err)
	}
	c, err := conn.Catalog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(c.Relations, func(r Relation) bool { return r.Schema == "cat_test" })
	if i < 0 {
		t.Fatal("the new table is listed")
	}
	r := c.Relations[i]
	if r.Name != "Mixed Case" || r.Quoted != `"Mixed Case"` || r.Kind != 'r' || len(r.Columns) != 2 {
		t.Fatalf("relation: %+v", r)
	}
	if r.Columns[1] != (CatalogColumn{Name: "Order", Quoted: `"Order"`, Type: "text"}) || r.Columns[0].Type != "integer" {
		t.Errorf("columns in order, quoted by the server, dropped ones left out: %+v", r.Columns)
	}
	n := 0
	for _, f := range c.Functions {
		if f.Schema == "cat_test" && f.Name == "f" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("overloads are one entry: %d", n)
	}
	if !slices.Contains(c.SearchPath, "pg_catalog") || !slices.ContainsFunc(c.Relations, func(r Relation) bool { return r.Schema == "pg_catalog" && r.Name == "pg_stat_activity" }) {
		t.Errorf("pg_catalog is searched and its views are listed: %v", c.SearchPath)
	}
	if slices.ContainsFunc(c.Relations, func(r Relation) bool { return r.Schema == "pg_toast" }) {
		t.Error("pg_toast is left out")
	}
}
