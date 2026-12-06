package export

import (
	"bytes"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/2SSK/pgterm/internal/db"
)

func TestExact(t *testing.T) {
	for s, want := range map[string]bool{
		"7": true, "-42": true, "123456789012345": true, "1234567890123456": false,
		"9223372036854775807": false, "10.50": true, "0.000123": true, "100000000000000000000": true,
		"12345678901234.5": true, "12345678901234.56": false, "1.5e10": true,
	} {
		if got := exact(s); got != want {
			t.Errorf("exact(%s) = %v, want %v", s, got, want)
		}
	}
}

func TestXLSX(t *testing.T) {
	long := strings.Repeat("x", excelize.TotalCellChars+5)
	res := db.Result{
		Columns: []string{"id", "big", "amount", "ok", "name", "formula", "at", "note", "long"},
		Types:   []string{"int4", "int8", "numeric", "bool", "text", "text", "timestamptz", "text", "text"},
		Rows: [][][]byte{
			{[]byte("7"), []byte("9223372036854775807"), []byte("10.50"), []byte("t"), []byte("Ana"), []byte("=1+1"),
				[]byte("2026-12-06 11:42:38+05:30"), nil, []byte(long)},
			{[]byte("8"), []byte("12"), []byte("NaN"), []byte("f"), []byte(""), []byte("plain"), nil, []byte(""), []byte("short")},
		},
	}
	var b bytes.Buffer
	cut, err := Write(&b, XLSX, res)
	if err != nil {
		t.Fatal(err)
	}
	if cut != 1 {
		t.Errorf("one value over Excel's limit is counted: %d", cut)
	}
	f, err := excelize.OpenReader(&b)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if f.GetSheetName(0) != "result" {
		t.Errorf("sheet %q", f.GetSheetName(0))
	}
	value := func(cell string) string {
		t.Helper()
		v, err := f.GetCellValue("result", cell)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	kind := func(cell string) excelize.CellType {
		t.Helper()
		k, err := f.GetCellType("result", cell)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	for cell, want := range map[string]string{
		"A1": "id", "I1": "long",
		"A2": "7", "B2": "9223372036854775807", "C2": "10.5", "D2": "TRUE", "E2": "Ana", "F2": "=1+1",
		"G2": "2026-12-06 11:42:38+05:30", "H2": "", "C3": "NaN", "D3": "FALSE", "E3": "", "H3": "",
	} {
		if got := value(cell); got != want {
			t.Errorf("%s = %q, want %q", cell, got, want)
		}
	}
	if k := kind("A2"); k != excelize.CellTypeNumber && k != excelize.CellTypeUnset {
		t.Errorf("an int is a number: %v", k)
	}
	if k := kind("B2"); k != excelize.CellTypeInlineString && k != excelize.CellTypeSharedString {
		t.Errorf("a 19-digit id stays text so it is not rounded: %v", k)
	}
	if f, _ := f.GetCellFormula("result", "F2"); f != "" {
		t.Errorf("text starting with = is not a formula: %q", f)
	}
	if got := len(value("I2")); got != excelize.TotalCellChars {
		t.Errorf("a long value is cut at Excel's limit: %d", got)
	}
	panes, err := f.GetPanes("result")
	if err != nil || !panes.Freeze || panes.YSplit != 1 {
		t.Errorf("the header row is frozen: %+v %v", panes, err)
	}
}
