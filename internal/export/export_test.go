package export

import (
	"bytes"
	"strings"
	"testing"

	"github.com/2SSK/pgterm/internal/db"
)

var res = db.Result{
	Columns: []string{"id", "name", "note", "amount", "ok", "meta", "id"},
	Types:   []string{"int8", "text", "text", "numeric", "bool", "jsonb", "int4"},
	Rows: [][][]byte{
		{[]byte("1"), []byte("Ana, \"A\""), nil, []byte("10.50"), []byte("t"), []byte(`{"a": 1}`), []byte("7")},
		{[]byte("2"), []byte("line\nbreak | pipe"), []byte(""), nil, []byte("f"), nil, []byte("8")},
	},
}

func write(t *testing.T, f Format) string {
	t.Helper()
	var b bytes.Buffer
	if _, err := Write(&b, f, res); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestCSV(t *testing.T) {
	want := "id,name,note,amount,ok,meta,id\n" +
		"1,\"Ana, \"\"A\"\"\",,10.50,t,\"{\"\"a\"\": 1}\",7\n" +
		"2,\"line\nbreak | pipe\",\"\",,f,,8\n"
	if got := write(t, CSV); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestJSON(t *testing.T) {
	got := write(t, JSON)
	for _, want := range []string{
		`"id": 1,`, `"name": "Ana, \"A\"",`, `"note": null,`, `"amount": 10.50,`, `"ok": true,`, `"meta": {"a": 1},`, `"id_2": 7`,
		`"note": "",`, `"amount": null,`, `"ok": false,`, `"meta": null,`, `"name": "line\nbreak | pipe",`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("JSON lacks %s:\n%s", want, got)
		}
	}
	if !strings.HasPrefix(got, "[\n  {") || !strings.HasSuffix(got, "}\n]\n") {
		t.Errorf("an array of objects:\n%s", got)
	}
	var empty bytes.Buffer
	_, _ = Write(&empty, JSON, db.Result{Columns: []string{"a"}})
	if empty.String() != "[]\n" {
		t.Errorf("no rows: %q", empty.String())
	}
}

func TestMarkdown(t *testing.T) {
	want := "| id | name | note | amount | ok | meta | id |\n" +
		"| ---: | --- | --- | ---: | --- | --- | ---: |\n" +
		"| 1 | Ana, \"A\" | NULL | 10.50 | t | {\"a\": 1} | 7 |\n" +
		"| 2 | line<br>break \\| pipe |  | NULL | f | NULL | 8 |\n"
	if got := write(t, Markdown); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestFormatFor(t *testing.T) {
	for path, want := range map[string]Format{"a.csv": CSV, "out/b.JSON": JSON, "c.md": Markdown, "d.markdown": Markdown, "e.XLSX": XLSX} {
		if f, err := FormatFor(path); err != nil || f != want {
			t.Errorf("%s: %v %v", path, f, err)
		}
	}
	if _, err := FormatFor("report.ods"); err == nil || !strings.Contains(err.Error(), ".xlsx") {
		t.Errorf("an unknown extension names the known ones: %v", err)
	}
}

// TestRow: one row to paste, encoded exactly as a file would be: CSV with its
// header line, JSON as one object.
func TestRow(t *testing.T) {
	t.Run("csv", func(t *testing.T) {
		want := "id,name,note,amount,ok,meta,id\n" +
			"2,\"line\nbreak | pipe\",\"\",,f,,8\n"
		got, err := Row(CSV, res, 1)
		if err != nil || got != want {
			t.Errorf("got %q, %v\nwant %q", got, err, want)
		}
	})
	t.Run("json", func(t *testing.T) {
		want := "{\n" +
			"  \"id\": 1,\n" +
			"  \"name\": \"Ana, \\\"A\\\"\",\n" +
			"  \"note\": null,\n" +
			"  \"amount\": 10.50,\n" +
			"  \"ok\": true,\n" +
			"  \"meta\": {\"a\": 1},\n" +
			"  \"id_2\": 7\n" +
			"}\n"
		got, err := Row(JSON, res, 0)
		if err != nil || got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	})
	t.Run("no such row", func(t *testing.T) {
		if _, err := Row(CSV, res, 5); err == nil {
			t.Error("a row out of range must be refused")
		}
	})
}
