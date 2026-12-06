package meta

import (
	"strings"
	"testing"
)

func TestCopy(t *testing.T) {
	tests := []struct {
		line, sql, path string
	}{
		{`\copy orders to 'orders.csv' csv header`, `COPY orders TO STDOUT csv header`, "orders.csv"},
		{`\copy (select id, 'a to b' from t where x = 'from') to '/tmp/it''s.csv' with (format csv, header);`,
			`COPY (select id, 'a to b' from t where x = 'from') TO STDOUT (format csv, header)`, "/tmp/it's.csv"},
		{`\copy public.orders (id, amount) TO out.tsv`, `COPY public.orders (id, amount) TO STDOUT`, "out.tsv"},
		{"\\copy (select 1)\n  to 'one.csv' csv", `COPY (select 1) TO STDOUT csv`, "one.csv"},
		{`\copy toys to 'toys.csv' csv`, `COPY toys TO STDOUT csv`, "toys.csv"},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			cmd, err := Parse(tt.line)
			if err != nil {
				t.Fatal(err)
			}
			if cmd.Copy == nil || cmd.Copy.SQL != tt.sql || cmd.Copy.Path != tt.path {
				t.Errorf("got %+v", cmd.Copy)
			}
		})
	}
	refused := map[string]string{
		`\copy`:                          "needs a table",
		`\copy orders`:                   "needs a table",
		`\copy (select 1) from 'in.csv'`: "not a (query)",
		`\copy orders from stdin`:        "name a file",
		`\copy orders to stdout`:         "run the query",
		`\copy orders to`:                "needs a file",
		`\copy orders to 'unclosed.csv`:  "not closed",
		`\copy (select 1 to 'x.csv'`:     "needs a table",
		`\copy orders to program 'gzip'`: "files only",
	}
	for line, want := range refused {
		if _, err := Parse(line); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", line, err, want)
		}
	}
}

func TestCopyFrom(t *testing.T) {
	for line, want := range map[string]Copy{
		`\copy orders from 'orders.csv' csv header`:               {SQL: "COPY orders FROM STDIN csv header", Path: "orders.csv", From: true},
		`\copy public.orders (id, amount) FROM in.tsv`:            {SQL: "COPY public.orders (id, amount) FROM STDIN", Path: "in.tsv", From: true},
		`\copy "Order Items" from '/tmp/i.csv' with (format csv)`: {SQL: `COPY "Order Items" FROM STDIN (format csv)`, Path: "/tmp/i.csv", From: true},
	} {
		cmd, err := Parse(line)
		if err != nil {
			t.Errorf("%s: %v", line, err)
			continue
		}
		if cmd.Copy == nil || *cmd.Copy != want {
			t.Errorf("%s: got %+v", line, cmd.Copy)
		}
	}
}
