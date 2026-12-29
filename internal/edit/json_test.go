package edit

import (
	"strings"
	"testing"

	"github.com/2SSK/pgterm/internal/db"
)

func TestNodes(t *testing.T) {
	nodes, err := Nodes([]byte(`{"gift": true, "coupon": null, "amount": 1.50, "tags": ["a", "b,c"], "ship": {"city": "Pune"}, "a.b": 1}`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, n := range nodes {
		got = append(got, n.Path.Show()+"="+n.Value)
	}
	want := []string{`gift=true`, `coupon=null`, `amount=1.50`, `tags=["a", "b,c"]`, `tags[0]="a"`, `tags[1]="b,c"`,
		`ship={"city": "Pune"}`, `ship.city="Pune"`, `a.b=1`}
	if strings.Join(got, " | ") != strings.Join(want, " | ") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, " | "), strings.Join(want, " | "))
	}
	if _, err := Nodes([]byte(`{"a":`)); err == nil {
		t.Error("broken JSON is an error")
	}
	if n, _ := Nodes([]byte(`7`)); len(n) != 0 {
		t.Error("a scalar has no places")
	}
}

func TestJSONValue(t *testing.T) {
	for typed, want := range map[string]string{
		`app`: `"app"`, `"app"`: `"app"`, `12`: `12`, `true`: `true`, `null`: `null`,
		`{"x": 1}`: `{"x": 1}`, `it's`: `"it's"`, ``: `""`, `[1, 2`: `"[1, 2"`,
	} {
		if got := JSONValue(typed); got != want {
			t.Errorf("JSONValue(%q) = %s, want %s", typed, got, want)
		}
	}
}

func TestJSONSet(t *testing.T) {
	tables := map[uint32]db.Table{1: {Name: "public.orders", Kind: 'r', Key: []int16{1},
		Columns: map[int16]db.Column{1: {Name: "id"}, 2: {Name: "meta"}}}}
	res := db.Result{Columns: []string{"id", "meta"}, Sources: []db.Source{{Table: 1, Column: 1}, {Table: 1, Column: 2}}}
	target, err := Check(res, tables, 1)
	if err != nil {
		t.Fatal(err)
	}
	row := [][]byte{[]byte("7"), []byte(`{"channel": "web", "tags": ["x"]}`)}
	sql, err := JSONSet(target, row, Path{"channel"}, `"web"`, `"it's app"`)
	if err != nil {
		t.Fatal(err)
	}
	want := ExpectOneRow + "\n" +
		"UPDATE ONLY public.orders\n" +
		"   SET meta = jsonb_set(meta, ARRAY['channel'], '\"it''s app\"'::jsonb)\n" +
		" WHERE id = '7'\n" +
		"   AND meta #> ARRAY['channel'] IS NOT DISTINCT FROM '\"web\"'::jsonb;"
	if sql != want {
		t.Errorf("got\n%s\nwant\n%s", sql, want)
	}
	sql, _ = JSONDelete(target, row, Path{"tags", "0"}, `"x"`)
	if !strings.Contains(sql, "SET meta = meta #- ARRAY['tags', '0']") || !strings.Contains(sql, `meta #> ARRAY['tags', '0'] IS NOT DISTINCT FROM '"x"'::jsonb`) {
		t.Errorf("delete:\n%s", sql)
	}
	if _, err := JSONSet(target, row, Path{"channel"}, `"web"`, `"web"`); err != ErrUnchanged {
		t.Errorf("unchanged: %v", err)
	}
	if _, err := JSONSet(target, [][]byte{[]byte("7"), nil}, Path{"a"}, `1`, `2`); err == nil {
		t.Error("a NULL document has no keys")
	}
}

// TestJSONAdd: a new key is created with jsonb_set, and only while it is
// still missing; the path is checked against the document first.
func TestJSONAdd(t *testing.T) {
	tables := map[uint32]db.Table{1: {Name: "public.orders", Kind: 'r', Key: []int16{1},
		Columns: map[int16]db.Column{1: {Name: "id"}, 2: {Name: "meta"}}}}
	res := db.Result{Columns: []string{"id", "meta"}, Sources: []db.Source{{Table: 1, Column: 1}, {Table: 1, Column: 2}}}
	target, err := Check(res, tables, 1)
	if err != nil {
		t.Fatal(err)
	}
	row := [][]byte{[]byte("7"), []byte(`{"channel": "web", "hub": {"appId": null}, "tags": ["x"]}`)}

	sql, err := JSONAdd(target, row, "hubUrl", `"https://crm.example"`)
	if err != nil {
		t.Fatal(err)
	}
	want := ExpectOneRow + "\n" +
		"UPDATE ONLY public.orders\n" +
		"   SET meta = jsonb_set(meta, ARRAY['hubUrl'], '\"https://crm.example\"'::jsonb, true)\n" +
		" WHERE id = '7'\n" +
		"   AND meta #> ARRAY['hubUrl'] IS NULL;"
	if sql != want {
		t.Errorf("got\n%s\nwant\n%s", sql, want)
	}
	if sql, err := JSONAdd(target, row, "hub.slug", `"x"`); err != nil || !strings.Contains(sql, "ARRAY['hub', 'slug']") {
		t.Errorf("nested: %v\n%s", err, sql)
	}

	for name, want := range map[string]string{
		"channel":      "channel exists: pick it in the list",
		"hub.appId":    "hub.appId exists: pick it in the list",
		"tags.x":       "tags is not an object",
		"nope.x":       "nope does not exist",
		"":             "name the key",
		"hub..x":       "name the key",
		"channel.deep": "channel is not an object",
	} {
		if _, err := JSONAdd(target, row, name, `1`); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", name, err, want)
		}
	}
}
