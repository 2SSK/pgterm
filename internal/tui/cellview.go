package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/2SSK/pgterm/internal/db"
)

// cellValue is the selected cell of a result, or nil (SQL NULL) when there
// is none.
func cellValue(res db.Result, g gridCursor) (v []byte, ok bool) {
	if g.row >= len(res.Rows) || g.col >= len(res.Columns) {
		return nil, false
	}
	row := res.Rows[g.row]
	if g.col < len(row) {
		return row[g.col], true
	}
	return nil, true
}

// prettyValue is a value laid out for reading in full: JSON indented, other
// text as is. NULL is the word NULL, flagged so it can be drawn dim.
func (st styles) prettyValue(v []byte, typ string) (text string, null bool) {
	if v == nil {
		return st.nullText, true
	}
	trimmed := bytes.TrimSpace(v)
	looksJSON := len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[')
	if typ == "json" || typ == "jsonb" || looksJSON {
		var out bytes.Buffer
		if json.Indent(&out, trimmed, "", "  ") == nil {
			return out.String(), false
		}
	}
	return string(v), false
}

// cellBox draws the full value of the selected cell in a bordered box that
// fits inside width × height, scrolled to line top; keys is its footer.
func (st styles) cellBox(res db.Result, g gridCursor, keys string, width, height, top int) string {
	v, _ := cellValue(res, g)
	typ := ""
	if g.col < len(res.Types) {
		typ = res.Types[g.col]
	}
	text, null := st.prettyValue(v, typ)
	title := st.header.Render(res.Columns[g.col]) + st.dim.Render(fmt.Sprintf(" %s · row %d", typ, g.row+1))
	return st.textBox(title, text, null, keys, width, height, top)
}

// textBox draws text wrapped in a bordered box that fits inside
// width × height, scrolled to line top; j/k scroll, y copies.
func (st styles) textBox(title, text string, null bool, keys string, width, height, top int) string {
	inner := max(min(width-8, 100), 10)
	lines := strings.Split(ansi.Wrap(text, inner, ""), "\n")
	room := max(height-6, 1) // border, title, footer
	top = min(max(top, 0), max(len(lines)-room, 0))
	shown := lines[top:min(top+room, len(lines))]
	body := strings.Join(shown, "\n")
	if null {
		body = st.null.Render(body)
	}

	more := ""
	if len(lines) > room {
		more = fmt.Sprintf("lines %d–%d of %d · j/k scroll · ", top+1, top+len(shown), len(lines))
	}
	foot := st.dim.Render(more + keys)

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(st.theme.Normal).
		Padding(0, 1).
		Width(inner + 4)
	return box.Render(title + "\n\n" + body + "\n\n" + foot)
}

// recordView shows one row as one line per column: psql's \x.
func (st styles) recordView(res db.Result, g gridCursor, width, height int) string {
	if len(res.Rows) == 0 {
		return st.dim.Render("No rows.")
	}
	nameW := 0
	for _, c := range res.Columns {
		nameW = max(nameW, ansi.StringWidth(c))
	}
	nameW = min(nameW, maxColWidth)

	out := []string{st.dim.Render(fmt.Sprintf(" row %d of %d", g.row+1, len(res.Rows)))}
	row := res.Rows[g.row]
	for col := range res.Columns {
		if len(out) >= height-1 {
			// Never hide fields silently: the last line says what is left.
			out[len(out)-1] = st.dim.Render(fmt.Sprintf(" … %d more fields · f shows them all", len(res.Columns)-col+1))
			break
		}
		var v []byte
		if col < len(row) {
			v = row[col]
		}
		text, null := st.cellText(v)
		if !null {
			text = strings.NewReplacer("\r\n", "↵", "\n", "↵", "\r", "↵", "\t", " ").Replace(string(v))
		}
		name := fit(res.Columns[col], nameW, false)
		value := ansi.Truncate(text, max(width-nameW-4, 1), "…")
		if null {
			value = st.null.Render(value)
		}
		out = append(out, " "+st.header.Render(name)+"  "+value)
	}
	for len(out) < height-1 {
		out = append(out, "")
	}
	out = append(out, st.dim.Render(" ↑↓ previous/next row · c edit · ⏎ view · y copy · x back to the sheet"))
	return strings.Join(out, "\n")
}
