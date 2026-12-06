package edit

import (
	"errors"
	"strings"
	"testing"

	"github.com/2SSK/pgterm/internal/db"
)

const (
	orders    = 100
	customers = 200
	view      = 300
	noKey     = 400
	items     = 500
)

var tables = map[uint32]db.Table{
	orders: {Name: "public.orders", Kind: 'r', Key: []int16{1}, Columns: map[int16]db.Column{
		1: {Name: "id"}, 2: {Name: "customer_id"}, 3: {Name: "status"}, 4: {Name: "meta"}, 5: {Name: "total", Generated: true}}},
	customers: {Name: "public.customers", Kind: 'p', Key: []int16{1}, Columns: map[int16]db.Column{1: {Name: "id"}, 2: {Name: "name"}}},
	view:      {Name: "public.orders_view", Kind: 'v', Key: nil, Columns: map[int16]db.Column{1: {Name: "id"}, 2: {Name: "status"}}},
	noKey:     {Name: "public.log", Kind: 'r', Columns: map[int16]db.Column{1: {Name: "line"}}},
	items:     {Name: `public."Order Items"`, Kind: 'r', Key: []int16{1, 2}, Columns: map[int16]db.Column{1: {Name: "order_id"}, 2: {Name: "line"}, 3: {Name: `"select"`}}},
}

func result(sources ...db.Source) db.Result {
	res := db.Result{Sources: sources}
	for range sources {
		res.Columns = append(res.Columns, "c")
	}
	return res
}

func src(table uint32, col int16) db.Source { return db.Source{Table: table, Column: col} }

func TestCheck(t *testing.T) {
	tests := []struct {
		name string
		res  db.Result
		col  int
		want string // "" = editable; else part of the reason
	}{
		{"a plain column with the key", result(src(orders, 1), src(orders, 3)), 1, ""},
		{"renamed columns still count", result(src(orders, 3), src(orders, 1)), 0, ""},
		{"computed", result(src(orders, 1), src(0, 0)), 1, "computed"},
		{"a view", result(src(view, 1), src(view, 2)), 1, "view"},
		{"no primary key", result(src(noKey, 1)), 0, "no primary key"},
		{"the key is missing", result(src(orders, 3)), 0, "lacks"},
		{"a composite key needs every part", result(src(items, 1), src(items, 3)), 1, "lacks"},
		{"a composite key, whole", result(src(items, 1), src(items, 2), src(items, 3)), 2, ""},
		{"a self-join is ambiguous", result(src(orders, 1), src(orders, 1), src(orders, 3)), 2, "twice"},
		{"the same column twice", result(src(orders, 1), src(orders, 3), src(orders, 3)), 1, "twice"},
		{"the key itself", result(src(orders, 1), src(orders, 3)), 0, "primary key"},
		{"a generated column", result(src(orders, 1), src(orders, 5)), 1, "generated"},
		{"a join: the other table's key", result(src(orders, 1), src(customers, 2)), 1, "lacks"},
		{"a join: each table with its key", result(src(orders, 1), src(customers, 1), src(customers, 2)), 2, ""},
		{"unknown to the catalog", result(src(999, 1)), 0, "catalog"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Check(tt.res, tables, tt.col)
			switch {
			case tt.want == "" && err != nil:
				t.Errorf("want editable, got %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Errorf("want %q, got %v", tt.want, err)
			}
		})
	}
}

func TestUpdate(t *testing.T) {
	check := func(res db.Result, col int) Target {
		t.Helper()
		tg, err := Check(res, tables, col)
		if err != nil {
			t.Fatal(err)
		}
		return tg
	}
	tg := check(result(src(orders, 1), src(orders, 3)), 1)
	sql, err := Update(tg, [][]byte{[]byte("7"), []byte("paid")}, []byte("it's refunded"))
	if err != nil {
		t.Fatal(err)
	}
	want := ExpectOneRow + "\n" +
		"UPDATE ONLY public.orders\n" +
		"   SET status = 'it''s refunded'\n" +
		" WHERE id = '7'\n" +
		"   AND status::text IS NOT DISTINCT FROM 'paid';"
	if sql != want {
		t.Errorf("got\n%s\nwant\n%s", sql, want)
	}

	t.Run("NULL in, NULL out", func(t *testing.T) {
		sql, _ := Update(tg, [][]byte{[]byte("7"), nil}, nil)
		if sql != "" {
			t.Errorf("unchanged NULL writes nothing: %q", sql)
		}
		sql, err := Update(tg, [][]byte{[]byte("7"), []byte("paid")}, nil)
		if err != nil || !strings.Contains(sql, "SET status = NULL") {
			t.Errorf("%s %v", sql, err)
		}
		sql, _ = Update(tg, [][]byte{[]byte("7"), nil}, []byte("new"))
		if !strings.Contains(sql, "IS NOT DISTINCT FROM NULL") {
			t.Errorf("the old NULL is guarded too:\n%s", sql)
		}
	})
	t.Run("an unchanged value writes nothing", func(t *testing.T) {
		if _, err := Update(tg, [][]byte{[]byte("7"), []byte("paid")}, []byte("paid")); !errors.Is(err, ErrUnchanged) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a backslash uses an E'' literal, like quote_literal", func(t *testing.T) {
		sql, _ := Update(tg, [][]byte{[]byte("7"), []byte("paid")}, []byte(`C:\dir`))
		if !strings.Contains(sql, `SET status = E'C:\\dir'`) {
			t.Errorf("%s", sql)
		}
	})
	t.Run("a composite key and quoted names", func(t *testing.T) {
		tg := check(result(src(items, 1), src(items, 2), src(items, 3)), 2)
		sql, _ := Update(tg, [][]byte{[]byte("7"), []byte("2"), []byte("x")}, []byte("y"))
		if !strings.Contains(sql, `UPDATE ONLY public."Order Items"`) || !strings.Contains(sql, ` WHERE order_id = '7'`) ||
			!strings.Contains(sql, `   AND line = '2'`) || !strings.Contains(sql, `SET "select" = 'y'`) {
			t.Errorf("%s", sql)
		}
	})
	t.Run("a partitioned table is not ONLY", func(t *testing.T) {
		tg := check(result(src(customers, 1), src(customers, 2)), 1)
		sql, _ := Update(tg, [][]byte{[]byte("3"), []byte("a")}, []byte("b"))
		if !strings.Contains(sql, "UPDATE public.customers\n") {
			t.Errorf("%s", sql)
		}
	})
	t.Run("an outer join's missing row", func(t *testing.T) {
		tg := check(result(src(orders, 1), src(customers, 1), src(customers, 2)), 2)
		if _, err := Update(tg, [][]byte{[]byte("7"), nil, nil}, []byte("x")); err == nil || !strings.Contains(err.Error(), "no public.customers row") {
			t.Errorf("err = %v", err)
		}
	})
}
