package export

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"

	"github.com/2SSK/pgterm/internal/db"
)

// sheet is the worksheet's name.
const sheet = "result"

// writeXLSX writes res as a workbook with one sheet, streamed so a large
// result is not built in memory. Values keep their meaning in Excel:
//
//   - numbers become numbers only while Excel can hold them exactly (15
//     significant digits); longer ones, like big ids, stay text;
//   - booleans are TRUE/FALSE; NULL is an empty cell;
//   - everything else, dates included, is the text the server printed, so
//     Excel never reinterprets a time zone or a date format;
//   - text is always text, never a formula, whatever it starts with;
//   - a value over Excel's 32,767 characters is cut; the count is returned.
func writeXLSX(w io.Writer, res db.Result) (cut int, err error) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return 0, err
	}
	sw, err := f.NewStreamWriter(sheet)
	if err != nil {
		return 0, err
	}
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return 0, err
	}
	// The header stays on screen while scrolling.
	if err := sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return 0, err
	}
	for i, width := range xlsxWidths(res) {
		if err := sw.SetColWidth(i+1, i+1, width); err != nil {
			return 0, err
		}
	}
	head := make([]any, len(res.Columns))
	for i, c := range res.Columns {
		head[i] = excelize.Cell{StyleID: bold, Value: c}
	}
	if err := sw.SetRow("A1", head); err != nil {
		return 0, err
	}
	for r, row := range res.Rows {
		cells := make([]any, len(row))
		for i, v := range row {
			var c bool
			cells[i], c = xlsxValue(v, typeOf(res, i))
			if c {
				cut++
			}
		}
		ref, err := excelize.CoordinatesToCellName(1, r+2)
		if err != nil {
			return cut, err
		}
		if err := sw.SetRow(ref, cells); err != nil {
			return cut, fmt.Errorf("row %d: %w", r+1, err)
		}
	}
	if err := sw.Flush(); err != nil {
		return cut, err
	}
	return cut, f.Write(w)
}

// xlsxValue is a cell for Excel, and whether its text had to be cut.
func xlsxValue(v []byte, typ string) (any, bool) {
	if v == nil {
		return nil, false
	}
	s := string(v)
	switch typ {
	case "bool":
		return s == "t", false
	case "int2", "int4":
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n, false
		}
	case "int8", "numeric", "float4", "float8", "oid":
		if exact(s) {
			if n, err := strconv.ParseFloat(s, 64); err == nil && !math.IsInf(n, 0) && !math.IsNaN(n) {
				return n, false
			}
		}
	}
	if utf8.RuneCountInString(s) > excelize.TotalCellChars {
		runes := []rune(s)
		return excelize.Cell{Value: string(runes[:excelize.TotalCellChars])}, true
	}
	return excelize.Cell{Value: s}, false // a Cell with a string Value is text, never a formula
}

// exact reports whether a decimal number has at most 15 significant
// digits, all Excel keeps: its digits without sign, point and exponent,
// with leading and trailing zeros dropped.
func exact(s string) bool {
	if e := strings.IndexAny(s, "eE"); e >= 0 {
		s = s[:e]
	}
	var digits strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	return len(strings.Trim(digits.String(), "0")) <= 15
}

// xlsxWidths sizes columns from the header and the first rows, in
// characters, within Excel's limits.
func xlsxWidths(res db.Result) []float64 {
	out := make([]float64, len(res.Columns))
	for i, c := range res.Columns {
		out[i] = float64(utf8.RuneCountInString(c)) + 2
	}
	for _, row := range res.Rows[:min(len(res.Rows), 1000)] {
		for i, v := range row {
			if i < len(out) {
				out[i] = max(out[i], float64(utf8.RuneCount(v))+2)
			}
		}
	}
	for i := range out {
		out[i] = min(max(out[i], 6), 60)
	}
	return out
}
