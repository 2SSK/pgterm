package editor

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Highlight marks the byte range [Start, End) of Value() as the statement
// that will run. With DimOthers, text outside it is drawn faint.
type Highlight struct {
	Start, End int
	On         bool
	DimOthers  bool
	Tokens     []Token // syntax colouring, ordered, non-overlapping
}

// Token colours the byte range [Start, End) of Value() with Styles.Syntax[Kind].
type Token struct {
	Start, End int
	Kind       int
}

// Styles colours the editor.
type Styles struct {
	LineNr       lipgloss.Style
	CursorLineNr lipgloss.Style
	Current      lipgloss.Style // the statement that will run
	Other        lipgloss.Style // statements that will not, and a blurred editor
	Selection    lipgloss.Style
	Flash        lipgloss.Style   // just-yanked text
	Syntax       []lipgloss.Style // indexed by Token.Kind; 0 is plain text
}

// DefaultStyles needs no colour support.
func DefaultStyles() Styles {
	return Styles{
		LineNr:       lipgloss.NewStyle().Faint(true),
		CursorLineNr: lipgloss.NewStyle().Bold(true),
		Current:      lipgloss.NewStyle().Bold(true),
		Other:        lipgloss.NewStyle().Faint(true),
		Selection:    lipgloss.NewStyle().Reverse(true),
		Flash:        lipgloss.NewStyle().Reverse(true),
	}
}

func (e *Editor) SetStyles(s Styles) {
	e.styles = s
	e.boldSyntax = make([]lipgloss.Style, len(s.Syntax))
	for i, st := range s.Syntax {
		e.boldSyntax[i] = st.Bold(true)
	}
}

func (e Editor) gutter() int {
	return max(3, len(fmt.Sprint(len(e.buf.lines)))) + 1
}

func (e Editor) textWidth() int {
	return max(e.width-e.gutter(), 1)
}

// scroll moves the viewport so the cursor stays visible.
func (e *Editor) scroll() {
	if e.cur.row < e.top {
		e.top = e.cur.row
	}
	if e.cur.row >= e.top+e.height {
		e.top = e.cur.row - e.height + 1
	}
	// Never leave blank rows below the text while lines above are hidden.
	e.top = max(min(e.top, len(e.buf.lines)-e.height), 0)

	x := e.cursorX()
	w := e.textWidth()
	if x < e.left {
		e.left = x
	}
	if x >= e.left+w {
		e.left = x - w + 1
	}
}

func (e Editor) cursorX() int {
	l := e.buf.lines[e.cur.row]
	return ansi.StringWidth(string(l[:min(e.cur.col, len(l))]))
}

// ScreenCursor returns the cursor's position inside the editor's area.
func (e Editor) ScreenCursor() (x, y int) {
	return e.gutter() + e.cursorX() - e.left, e.cur.row - e.top
}

// View draws exactly height lines of at most width cells.
func (e Editor) View(h Highlight) string {
	var (
		out    = make([]string, 0, e.height)
		g      = e.gutter()
		w      = e.textWidth()
		offset = e.buf.offset(pos{e.top, 0})
		sel    span
		hasSel = e.mode == Visual || e.mode == VisualLine
		flash  = e.flashSpan()
		ti     int // first token that may cover offset
	)
	if hasSel {
		sel = e.selection()
		if sel.linewise {
			sel = span{from: pos{sel.from.row, 0}, to: pos{sel.to.row, e.buf.lineLen(sel.to.row)}}
		}
	}

	for row := e.top; row < e.top+e.height; row++ {
		if row >= len(e.buf.lines) {
			out = append(out, "")
			continue
		}
		n := row + 1
		if e.relative && row != e.cur.row {
			n = max(row-e.cur.row, e.cur.row-row)
		}
		num := fmt.Sprintf("%*d ", g-1, n)
		if row == e.cur.row && e.focused {
			num = e.styles.CursorLineNr.Render(num)
		} else {
			num = e.styles.LineNr.Render(num)
		}

		var b strings.Builder
		var run []rune
		var runStyle *lipgloss.Style
		flush := func() {
			if len(run) == 0 {
				return
			}
			if runStyle == nil {
				b.WriteString(string(run))
			} else {
				b.WriteString(runStyle.Render(string(run)))
			}
			run = run[:0]
		}

		for col, r := range e.buf.lines[row] {
			p := pos{row, col}
			for ti < len(h.Tokens) && h.Tokens[ti].End <= offset {
				ti++
			}
			kind := 0
			if ti < len(h.Tokens) && h.Tokens[ti].Start <= offset {
				kind = h.Tokens[ti].Kind
			}
			st := e.styleAt(h, offset, kind, hasSel && inSpan(p, sel), e.flashOn && inSpan(p, flash))
			if st != runStyle {
				flush()
				runStyle = st
			}
			run = append(run, r)
			offset += len(string(r))
		}
		flush()
		offset++ // the newline

		out = append(out, num+ansi.Cut(b.String(), e.left, e.left+w))
	}
	return strings.Join(out, "\n")
}

// flashSpan is the yank flash as a charwise range.
func (e Editor) flashSpan() span {
	if !e.flash.linewise {
		return e.flash
	}
	last := min(e.flash.to.row, e.buf.lastRow())
	return span{from: pos{e.flash.from.row, 0}, to: pos{last, e.buf.lineLen(last)}}
}

// styleAt picks one style per character. Order matters: a yank flash, then
// the selection, then a blurred editor, then the statement that will run
// (its syntax colours, bold), then dimmed other statements, then plain
// syntax colours.
func (e *Editor) styleAt(h Highlight, offset, kind int, selected, flashed bool) *lipgloss.Style {
	colour := kind > 0 && kind < len(e.styles.Syntax)
	current := h.On && offset >= h.Start && offset < h.End
	switch {
	case flashed:
		return &e.styles.Flash
	case selected:
		return &e.styles.Selection
	case !e.focused:
		return &e.styles.Other
	case current && colour:
		return &e.boldSyntax[kind]
	case current:
		return &e.styles.Current
	case h.On && h.DimOthers:
		return &e.styles.Other
	case colour:
		return &e.styles.Syntax[kind]
	default:
		return nil
	}
}

func inSpan(p pos, s span) bool {
	return !p.before(s.from) && p.before(s.to)
}
