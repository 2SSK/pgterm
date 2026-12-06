package complete

import (
	"strings"
	"testing"

	"github.com/2SSK/pgterm/internal/db"
)

func catalog() *Index {
	col := func(names ...string) []db.CatalogColumn {
		var out []db.CatalogColumn
		for _, n := range names {
			q := n
			if strings.ToLower(n) != n || strings.Contains(n, " ") {
				q = `"` + n + `"`
			}
			out = append(out, db.CatalogColumn{Name: n, Quoted: q, Type: "text"})
		}
		return out
	}
	return New(db.Catalog{
		Relations: []db.Relation{
			{Schema: "public", Name: "orders", Quoted: "orders", Kind: 'r', Columns: col("id", "customer_id", "status", "amount")},
			{Schema: "public", Name: "customers", Quoted: "customers", Kind: 'r', Columns: col("id", "name", "country")},
			{Schema: "public", Name: "order_totals", Quoted: "order_totals", Kind: 'v', Columns: col("month", "total")},
			{Schema: "billing", Name: "invoices", Quoted: "invoices", Kind: 'r', Columns: col("id", "Due Date")},
			{Schema: "pg_catalog", Name: "pg_stat_activity", Quoted: "pg_stat_activity", Kind: 'v', Columns: col("pid", "query")},
		},
		Functions:  []db.Function{{Schema: "pg_catalog", Name: "coalesce", Quoted: "coalesce"}, {Schema: "pg_catalog", Name: "count", Quoted: "count"}, {Schema: "billing", Name: "overdue", Quoted: "overdue"}},
		SearchPath: []string{"pg_catalog", "public"},
	})
}

// complete runs a completion where | marks the cursor.
func complete(t *testing.T, sql string) Result {
	t.Helper()
	at := strings.Index(sql, "|")
	return catalog().Complete(strings.Replace(sql, "|", "", 1), at)
}

func labels(r Result) []string {
	var out []string
	for _, it := range r.Items {
		out = append(out, it.Insert)
	}
	return out
}

func TestComplete(t *testing.T) {
	for _, tc := range []struct {
		name, sql string
		first     []string // the leading items, in order
		has, not  []string
		start     int // where the replaced word starts; -1 is not checked
	}{
		{name: "tables after from", sql: "select * from or|", first: []string{"orders", "order_totals"}, not: []string{"customers", "or"}, start: 14},
		{name: "schemas after from too", sql: "select * from bi|", first: []string{"billing"}, start: 14},
		{name: "everything visible after from, nothing typed", sql: "select * from |", has: []string{"orders", "customers", "pg_stat_activity", "billing"}, not: []string{"invoices"}, start: 14},
		{name: "a schema's relations after schema.", sql: "select * from billing.|", first: []string{"invoices"}, has: []string{"overdue"}, not: []string{"orders"}, start: 22},
		{name: "join", sql: "select * from orders o join cu|", first: []string{"customers"}},
		{name: "columns of the tables in scope", sql: "select | from orders", has: []string{"id", "customer_id", "status", "count"}, not: []string{"country"}},
		{name: "scope includes tables after the cursor", sql: "select st| from orders o join customers c on c.id = o.customer_id", first: []string{"status"}},
		{name: "alias dot lists that table's columns", sql: "select o.| from orders o join customers c on true", first: []string{"id", "customer_id", "status", "amount"}, not: []string{"country", "count"}},
		{name: "alias dot with a prefix", sql: "select c.na| from orders o join customers c on true", first: []string{"name"}},
		{name: "table name dot without alias", sql: "select customers.co| from customers", first: []string{"country"}},
		{name: "as alias", sql: "select x.| from orders as x", first: []string{"id"}},
		{name: "where", sql: "select * from customers where co|", first: []string{"country", "coalesce"}},
		{name: "after an operator", sql: "select * from orders where status = |", has: []string{"status"}},
		{name: "comma in the from list", sql: "select * from orders, cu|", first: []string{"customers"}},
		{name: "comma in the select list", sql: "select id, st| from orders", first: []string{"status"}},
		{name: "update set", sql: "update orders set st|", first: []string{"status"}},
		{name: "insert column list", sql: "insert into orders (cu|", first: []string{"customer_id"}},
		{name: "quoted names are inserted quoted", sql: `select i.| from billing.invoices i`, has: []string{`"Due Date"`}},
		{name: "keywords at the start", sql: "sel|", first: []string{"select"}},
		{name: "keyword case follows the typing", sql: "SEL|", first: []string{"SELECT"}},
		{name: "keywords after a name", sql: "select * from orders o |", has: []string{"where", "join"}, not: []string{"orders"}},
		{name: "second statement has its own scope", sql: "select * from customers; select | from orders", has: []string{"status"}, not: []string{"country"}},
		{name: "nothing inside a string", sql: "select 'or|' from orders", first: nil},
		{name: "nothing inside a comment", sql: "select 1 -- fr|", first: nil},
		{name: "contains matches after prefix ones", sql: "select * from orders where |tom", start: -1},
		{name: "substring match", sql: "select * from tot|", first: []string{"order_totals"}},
		{name: "the server's objects only by prefix", sql: "select * from stat|", not: []string{"pg_stat_activity"}},
		{name: "but by prefix they are there", sql: "select * from pg_st|", first: []string{"pg_stat_activity"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := complete(t, tc.sql)
			got := labels(r)
			if tc.first == nil && tc.has == nil && tc.not == nil && strings.Contains(tc.name, "nothing") && len(got) != 0 {
				t.Fatalf("want no items, got %v", got)
			}
			if len(got) < len(tc.first) {
				t.Fatalf("got %v, want it to start %v", got, tc.first)
			}
			for i, w := range tc.first {
				if got[i] != w {
					t.Fatalf("got %v, want it to start %v", got, tc.first)
				}
			}
			for _, w := range tc.has {
				if !contains(got, w) {
					t.Errorf("got %v, want %q in it", got, w)
				}
			}
			for _, w := range tc.not {
				if contains(got, w) {
					t.Errorf("got %v, want no %q", got, w)
				}
			}
			if tc.start > 0 && r.Start != tc.start {
				t.Errorf("start = %d, want %d", r.Start, tc.start)
			}
		})
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func FuzzComplete(f *testing.F) {
	for _, s := range []string{"select * from orders o where o.", `select "a""b".`, "$$ x $", "/* x", "'", "select ée.", "select $1, $tag$ x"} {
		f.Add(s, len(s))
	}
	ix := catalog()
	f.Fuzz(func(t *testing.T, src string, cursor int) {
		r := ix.Complete(src, cursor)
		if r.Start < 0 || r.Start > len(src) {
			t.Fatalf("start %d out of range", r.Start)
		}
	})
}
