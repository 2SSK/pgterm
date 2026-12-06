package runbook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const backfill = `-- runbook: Backfill product codes
-- database: app
-- group: production
-- Codes from the supplier's sheet.

-- step: create stage table
create temp table stage (sku text primary key, code text) on commit drop;

-- step: load codes.csv
-- load: codes.csv -> stage (csv, header)

-- step: apply update
update products p set code = s.code
  from stage s
 where p.sku = s.sku and p.code is distinct from s.code;
select count(*) from products where code is null;
`

func write(t *testing.T, dir, name, text string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParse(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "codes.csv", "sku,code\n")
	rb, err := Parse(write(t, dir, "backfill.sql", backfill))
	if err != nil {
		t.Fatal(err)
	}
	if rb.Name != "Backfill product codes" || rb.Database != "app" || rb.Group != "production" || len(rb.SHA256) != 64 {
		t.Errorf("header: %+v", rb)
	}
	if len(rb.Steps) != 3 {
		t.Fatalf("steps: %+v", rb.Steps)
	}
	s := rb.Steps
	if s[0].Name != "create stage table" || s[0].Line != 6 || !strings.HasPrefix(s[0].SQL, "create temp table stage") || s[0].Load != nil {
		t.Errorf("step 1: %+v", s[0])
	}
	if l := s[1].Load; l == nil || l.File != filepath.Join(dir, "codes.csv") || l.SQL != "COPY stage FROM STDIN csv header" || s[1].SQL != "" {
		t.Errorf("step 2 loads, relative to the runbook: %+v %+v", s[1], l)
	}
	if !strings.Contains(s[2].SQL, "update products") || !strings.HasSuffix(s[2].SQL, "where code is null;") {
		t.Errorf("step 3 holds both statements: %q", s[2].SQL)
	}
}

func TestParseRefuses(t *testing.T) {
	head := "-- runbook: r\n-- database: app\n"
	for name, tc := range map[string]struct{ text, want string }{
		"no name":             {"-- database: app\n-- step: a\nselect 1;\n", "-- runbook:"},
		"no database":         {"-- runbook: r\n-- step: a\nselect 1;\n", "-- database:"},
		"no steps":            {head, "no steps"},
		"sql before a step":   {head + "select 1;\n-- step: a\nselect 1;\n", "line 3: SQL before the first step"},
		"repeated name":       {head + "-- step: a\nselect 1;\n-- step: a\nselect 2;\n", "line 5: a second step named a"},
		"empty step":          {head + "-- step: a\n-- just a comment\n-- step: b\nselect 1;\n", "line 3: step a has no SQL"},
		"begin":               {head + "-- step: a\nbegin;\nselect 1;\n", "line 4: step a: BEGIN"},
		"savepoint":           {head + "-- step: a\nselect 1;\nsavepoint x;\n", "line 5: step a: BEGIN"},
		"vacuum":              {head + "-- step: a\nvacuum products;\n", "cannot run inside a transaction"},
		"meta-command":        {head + "-- step: a\n\\copy t from 'x.csv'\n", "-- load:"},
		"header after a step": {head + "-- step: a\nselect 1;\n-- database: other\n", "line 5: -- database: belongs before the first step"},
		"missing csv":         {head + "-- step: a\n-- load: nope.csv -> t (csv)\n", "nope.csv"},
		"load and sql":        {head + "-- step: a\n-- load: in.csv -> t (csv)\nselect 1;\n", "either SQL or one -- load: line"},
		"bad load":            {head + "-- step: a\n-- load: in.csv into t\n", "-- load: file.csv -> table (csv, header)"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "in.csv", "a\n")
			_, err := Parse(write(t, dir, "r.sql", tc.text))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}

func TestList(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "b.sql", "-- runbook: Second\n")
	write(t, dir, "a.sql", "select 1;\n")
	write(t, dir, "notes.txt", "x")
	list, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "a" || list[1].Name != "Second" || list[1].Path != filepath.Join(dir, "b.sql") {
		t.Errorf("list: %+v", list)
	}
	if list, err := List(filepath.Join(dir, "none")); err != nil || len(list) != 0 {
		t.Errorf("a missing folder is an empty list: %v %v", list, err)
	}
}
