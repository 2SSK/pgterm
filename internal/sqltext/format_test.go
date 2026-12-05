package sqltext

import (
	"strings"
	"testing"
)

func TestFormat(t *testing.T) {
	got, err := Format("select o.id,c.name from orders o join customers c on c.id=o.customer_id where o.status='paid';")
	if err != nil {
		t.Fatal(err)
	}
	want := "select o.id, c.name\n  from orders o\n  join customers c on c.id = o.customer_id\n where o.status = 'paid';"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	t.Run("comments and literals survive", func(t *testing.T) {
		in := "-- note\nselect 'A  b' as x, payload->>'k' from t where a = $1;"
		got, err := Format(in)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"-- note", "'A  b'", "->>", "$1"} {
			if !strings.Contains(got, want) {
				t.Errorf("%q lost from\n%s", want, got)
			}
		}
	})

	t.Run("the guard catches a changed query", func(t *testing.T) {
		if sameQuery("select 'a b'", "select 'a  b'") {
			t.Error("a changed literal must be caught")
		}
		if sameQuery("select a from t", "select b from t") {
			t.Error("a changed name must be caught")
		}
		if !sameQuery("select a\nfrom t", "SELECT a FROM t") {
			t.Error("layout and keyword case are not changes")
		}
	})
}
