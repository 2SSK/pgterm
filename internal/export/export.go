// Package export writes a result as CSV, JSON, Markdown or Excel: what the grid
// shows, so a cut result is exported as cut. Every row of a query is
// streamed by the server with \copy instead.
package export

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/2SSK/pgterm/internal/db"
)

type Format int

const (
	CSV Format = iota
	JSON
	Markdown
	XLSX
)

// FormatFor picks the format from a file's extension.
func FormatFor(path string) (Format, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".csv":
		return CSV, nil
	case ".json":
		return JSON, nil
	case ".md", ".markdown":
		return Markdown, nil
	case ".xlsx":
		return XLSX, nil
	}
	return 0, fmt.Errorf("%s: name the file .csv, .json, .md or .xlsx", filepath.Base(path))
}

// Write writes res to w in format f. cut counts values Excel could not
// hold whole (always 0 for the other formats).
func Write(w io.Writer, f Format, res db.Result) (cut int, err error) {
	if f == XLSX {
		return writeXLSX(w, res)
	}
	bw := bufio.NewWriter(w)
	switch f {
	case CSV:
		writeCSV(bw, res)
	case JSON:
		writeJSON(bw, res)
	case Markdown:
		writeMarkdown(bw, res)
	}
	return 0, bw.Flush()
}

// writeCSV follows RFC 4180, as COPY … CSV does: a NULL is an empty field
// and an empty string is "", so the two stay apart.
func writeCSV(w *bufio.Writer, res db.Result) {
	line := func(fields []string, null []bool) {
		for i, f := range fields {
			if i > 0 {
				_ = w.WriteByte(',')
			}
			switch {
			case null != nil && null[i]:
			case f == "" || strings.ContainsAny(f, ",\"\r\n") || f != strings.TrimSpace(f):
				_, _ = w.WriteString(`"` + strings.ReplaceAll(f, `"`, `""`) + `"`)
			default:
				_, _ = w.WriteString(f)
			}
		}
		_ = w.WriteByte('\n')
	}
	line(res.Columns, nil)
	for _, row := range res.Rows {
		fields := make([]string, len(row))
		null := make([]bool, len(row))
		for i, v := range row {
			fields[i], null[i] = string(v), v == nil
		}
		line(fields, null)
	}
}

// writeJSON writes an array of objects. Numbers and booleans stay JSON
// numbers and booleans, json and jsonb stay JSON, NULL is null. A repeated
// column name (two tables' id) becomes id_2, so no value is lost.
func writeJSON(w *bufio.Writer, res db.Result) {
	if len(res.Rows) == 0 {
		_, _ = w.WriteString("[]\n")
		return
	}
	keys := uniqueKeys(res.Columns)
	_, _ = w.WriteString("[\n")
	for r, row := range res.Rows {
		_, _ = w.WriteString("  ")
		writeObject(w, res, keys, row, "  ")
		if r < len(res.Rows)-1 {
			_ = w.WriteByte(',')
		}
		_ = w.WriteByte('\n')
	}
	_, _ = w.WriteString("]\n")
}

// writeObject writes one row as a JSON object, its lines indented by indent.
func writeObject(w *bufio.Writer, res db.Result, keys []string, row [][]byte, indent string) {
	_ = w.WriteByte('{')
	for i, key := range keys {
		if i > 0 {
			_ = w.WriteByte(',')
		}
		k, _ := json.Marshal(key)
		_, _ = w.WriteString("\n" + indent + "  " + string(k) + ": ")
		var v []byte
		if i < len(row) {
			v = row[i]
		}
		_, _ = w.WriteString(jsonValue(v, typeOf(res, i)))
	}
	_, _ = w.WriteString("\n" + indent + "}")
}

// Row is row i of res as text to paste: CSV with its header line, or one
// JSON object. It is encoded as a file is, so a copied row and an exported
// one agree.
func Row(f Format, res db.Result, i int) (string, error) {
	if i < 0 || i >= len(res.Rows) {
		return "", fmt.Errorf("no row %d", i+1)
	}
	var b strings.Builder
	w := bufio.NewWriter(&b)
	switch f {
	case CSV:
		writeCSV(w, db.Result{Columns: res.Columns, Types: res.Types, Rows: res.Rows[i : i+1]})
	case JSON:
		writeObject(w, res, uniqueKeys(res.Columns), res.Rows[i], "")
		_ = w.WriteByte('\n')
	default:
		return "", errors.New("a row copies as CSV or JSON")
	}
	err := w.Flush()
	return b.String(), err
}

func typeOf(res db.Result, i int) string {
	if i < len(res.Types) {
		return res.Types[i]
	}
	return ""
}

func uniqueKeys(cols []string) []string {
	seen := map[string]int{}
	out := make([]string, len(cols))
	for i, c := range cols {
		seen[c]++
		out[i] = c
		if n := seen[c]; n > 1 {
			out[i] = c + "_" + strconv.Itoa(n)
		}
	}
	return out
}

func jsonValue(v []byte, typ string) string {
	if v == nil {
		return "null"
	}
	s := string(v)
	switch typ {
	case "int2", "int4", "int8", "numeric", "float4", "float8", "oid":
		if json.Valid(v) { // NaN and Infinity are not JSON numbers
			return s
		}
	case "bool":
		if s == "t" {
			return "true"
		}
		return "false"
	case "json", "jsonb":
		if json.Valid(v) {
			return s
		}
	}
	b, _ := json.Marshal(s)
	return string(b)
}

// writeMarkdown writes a GitHub table: numbers right-aligned, NULL as NULL,
// a | escaped and a line break as <br>, so each row stays one line.
func writeMarkdown(w *bufio.Writer, res db.Result) {
	cell := func(s string) string {
		s = strings.ReplaceAll(s, "|", `\|`)
		s = strings.NewReplacer("\r\n", "<br>", "\n", "<br>", "\r", "<br>").Replace(s)
		return s
	}
	row := func(cells []string) {
		_, _ = w.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}
	head := make([]string, len(res.Columns))
	rule := make([]string, len(res.Columns))
	for i, c := range res.Columns {
		head[i] = cell(c)
		rule[i] = "---"
		switch typeOf(res, i) {
		case "int2", "int4", "int8", "numeric", "float4", "float8", "oid":
			rule[i] = "---:"
		}
	}
	row(head)
	row(rule)
	for _, r := range res.Rows {
		cells := make([]string, len(res.Columns))
		for i := range cells {
			switch {
			case i >= len(r) || r[i] == nil:
				cells[i] = "NULL"
			default:
				cells[i] = cell(string(r[i]))
			}
		}
		row(cells)
	}
}
