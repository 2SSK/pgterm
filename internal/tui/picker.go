package tui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// picker is pgterm's floating list, the same for connections, databases,
// keys, and later queries and history. It is deliberately quiet, like
// lazygit's: a frame with the title and the filter in its top border, the
// keys and a count in its bottom border, and nothing but rows inside. It
// takes a fixed share of the terminal and scrolls, so it never jumps while
// you type.
type picker struct {
	titles     []string // pages; the current one is bright, tab moves between them
	page       int
	filter     textinput.Model
	items      []pickItem
	sel        int    // index into matches()
	alignRight bool   // labels right-aligned in their column (keys)
	details    bool   // reserve two lines under the list for the selected item's detail
	empty      string // shown when there are no items at all; "" says nothing matches
	hint       string
}

type pickItem struct {
	id      string
	group   string // heading; items of one group must be adjacent
	label   string
	note    string // second column, dim
	detail  string // shown under the list when selected
	current bool   // marked ●
	dim     bool   // shown, but cannot be chosen
}

func newPicker(hint string, titles ...string) picker {
	ti := textinput.New()
	ti.Prompt = ""
	ti.SetVirtualCursor(false)
	return picker{titles: titles, filter: ti, hint: hint}
}

func (p *picker) open(items []pickItem) tea.Cmd {
	p.items, p.sel = items, 0
	p.filter.SetValue("")
	return p.filter.Focus()
}

func (p *picker) close() { p.filter.Blur() }

// matches are the items whose label, note or group contain the filter text.
func (p picker) matches() []pickItem {
	q := strings.ToLower(strings.TrimSpace(p.filter.Value()))
	if q == "" {
		return p.items
	}
	var out []pickItem
	for _, it := range p.items {
		if strings.Contains(strings.ToLower(it.label+" "+it.note+" "+it.group+" "+it.detail), q) {
			out = append(out, it)
		}
	}
	return out
}

func (p picker) selected() (pickItem, bool) {
	m := p.matches()
	if p.sel < 0 || p.sel >= len(m) {
		return pickItem{}, false
	}
	return m[p.sel], true
}

// key moves the selection or edits the filter. It reports whether it used
// the key, so callers can bind the rest (enter, tab, ctrl+n, …).
func (p *picker) key(k tea.KeyPressMsg) (tea.Cmd, bool) {
	n := len(p.matches())
	switch k.String() {
	case "up", "ctrl+k":
		p.sel = max(p.sel-1, 0)
	case "down", "ctrl+j":
		p.sel = min(p.sel+1, max(n-1, 0))
	case "pgup":
		p.sel = max(p.sel-10, 0)
	case "pgdown":
		p.sel = min(p.sel+10, max(n-1, 0))
	case "enter", "esc", "tab", "shift+tab", "ctrl+c", "ctrl+n", "ctrl+e", "ctrl+x", "ctrl+r", "ctrl+d", "ctrl+s":
		return nil, false
	default:
		var cmd tea.Cmd
		before := p.filter.Value()
		p.filter, cmd = p.filter.Update(k)
		if p.filter.Value() != before {
			p.sel = p.bestMatch()
		}
		return cmd, true
	}
	return nil, true
}

// paste types pasted text into the filter.
func (p *picker) paste(msg tea.PasteMsg) tea.Cmd {
	var cmd tea.Cmd
	p.filter, cmd = p.filter.Update(msg)
	p.sel = p.bestMatch()
	return cmd
}

// bestMatch selects the first row whose label holds the filter, so typing a
// key's name finds that key, not a row that only mentions it in its
// description. Rows keep their order; without a label match it is the first.
func (p picker) bestMatch() int {
	q := strings.ToLower(strings.TrimSpace(p.filter.Value()))
	for i, it := range p.matches() {
		if q != "" && strings.Contains(strings.ToLower(it.label), q) {
			return i
		}
	}
	return 0
}

// pickerSize is the window for a terminal: 80% of it, within bounds, big
// enough for queries, history and live processes. It depends on the
// terminal only, never on the rows.
func pickerSize(width, height int) (w, h int) {
	w = min(max(width*80/100, 56), 180, width)
	h = min(max(height*80/100, 12), 50, height)
	return w, h
}

// frame draws a rounded box of exactly w × h with text set into its top and
// bottom borders, lazygit-style. body is the inside, one string per line.
func (st styles) frame(w, h int, title, topRight, bottomLeft, bottomRight string, body []string) string {
	b := st.frameLine
	inner := w - 4
	edge := func(left, l, r, right string) string {
		lw, rw := ansi.StringWidth(l), ansi.StringWidth(r)
		if lw+rw > w-6 {
			l = ansi.Truncate(l, max(w-6-rw, 0), "…")
			lw = ansi.StringWidth(l)
		}
		fill := strings.Repeat("─", max(w-4-lw-rw, 0))
		return b.Render(left+"─") + l + b.Render(fill) + r + b.Render("─"+right)
	}
	top := edge("╭", title, topRight, "╮")
	bottom := edge("╰", bottomLeft, bottomRight, "╯")
	out := []string{top}
	for i := range h - 2 {
		line := ""
		if i < len(body) {
			line = ansi.Truncate(body[i], inner, "…")
		}
		pad := strings.Repeat(" ", max(inner-ansi.StringWidth(line), 0))
		out = append(out, b.Render("│")+" "+line+pad+" "+b.Render("│"))
	}
	return strings.Join(append(out, bottom), "\n")
}

// pickerView draws the window. The filter shows in the top border as you
// type; there is no cursor to look for.
func (st styles) pickerView(p picker, width, height int) string {
	w, h := pickerSize(width, height)
	inner := w - 4
	listH := h - 2
	if p.details {
		listH -= 3
	}
	matches := p.matches()

	marks := false
	labelW := 0
	for _, it := range p.items {
		marks = marks || it.current
		labelW = max(labelW, ansi.StringWidth(it.label))
	}
	labelW = min(labelW, inner*45/100)

	type row struct {
		text string
		item int // -1 for a heading
	}
	var rows []row
	group := "\x00"
	for i, it := range matches {
		if it.group != group {
			group = it.group
			if group != "" {
				if len(rows) > 0 {
					rows = append(rows, row{item: -1})
				}
				head := "── " + group
				if p.alignRight {
					head = fit("──", labelW, true) + "  " + group
				}
				rows = append(rows, row{text: st.groupHead.Render(head), item: -1})
			}
		}
		rows = append(rows, row{item: i})
	}
	selRow := 0
	for i, r := range rows {
		if r.item == p.sel {
			selRow = i
		}
	}
	top := max(min(selRow-listH/2, len(rows)-listH), 0)

	body := make([]string, 0, h-2)
	for _, r := range rows[top:min(top+listH, len(rows))] {
		if r.item < 0 {
			body = append(body, r.text)
			continue
		}
		it := matches[r.item]
		lead := ""
		if marks {
			lead = "  "
			if it.current {
				lead = "● "
			}
		}
		label := ansi.Truncate(it.label, labelW, "…")
		label = fit(label, labelW, p.alignRight)
		line := lead + label + "  " + it.note
		if !p.alignRight {
			line = lead + label + "  " + st.dim.Render(it.note)
		}
		switch {
		case r.item == p.sel:
			plain := ansi.Truncate(ansi.Strip(line), inner, "…")
			line = st.selectedRow.Render(plain + strings.Repeat(" ", max(inner-ansi.StringWidth(plain), 0)))
		case it.dim:
			line = st.dim.Render(ansi.Strip(line))
		case p.alignRight:
			line = lead + st.keyCol.Render(label) + "  " + it.note
		}
		body = append(body, line)
	}
	switch {
	case len(p.items) == 0 && p.empty != "":
		body = append(body, st.dim.Render(p.empty))
	case len(matches) == 0:
		body = append(body, st.dim.Render("nothing matches"))
	}
	if p.details {
		for len(body) < listH {
			body = append(body, "")
		}
		detail := ""
		if it, ok := p.selected(); ok {
			detail = it.detail
		}
		var lines []string
		for _, part := range strings.Split(detail, "\n") {
			lines = append(lines, strings.Split(ansi.Wordwrap(part, inner, ""), "\n")...)
		}
		for len(lines) < 2 {
			lines = append(lines, "")
		}
		if len(lines) > 2 {
			lines[1] = ansi.Truncate(lines[1], inner-1, "") + "…"
		}
		body = append(body, st.border.Render(strings.Repeat("─", inner)), st.dim.Render(lines[0]), st.dim.Render(lines[1]))
	}

	filter := st.dim.Render("(type to filter)")
	if v := p.filter.Value(); v != "" {
		filter = st.header.Render("/ " + v)
	}
	count := st.dim.Render(fmt.Sprintf("%d of %d", min(p.sel+1, len(matches)), len(matches)))
	titles := make([]string, len(p.titles))
	for i, t := range p.titles {
		if i == p.page {
			titles[i] = st.header.Render(t)
		} else {
			titles[i] = st.dim.Render(t)
		}
	}
	title := strings.Join(titles, st.frameLine.Render(" ─ "))
	return st.frame(w, h, title, filter, p.hint, count, body)
}
