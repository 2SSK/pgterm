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
}

var (
	numberStyle  = lipgloss.NewStyle().Faint(true)
	currentStyle = lipgloss.NewStyle().Bold(true)
	otherStyle   = lipgloss.NewStyle().Faint(true)
	selStyle     = lipgloss.NewStyle().Reverse(true)
)

func (e Editor) gutter() int {
	return max(3, len(fmt.Sprint(len(e.lines)))) + 1
}

func (e Editor) textWidth() int {
	return max(e.width-e.gutter(), 1)
}

// scroll moves the viewport so the cursor stays visible.
func (e *Editor) scroll() {
	if e.row < e.top {
		e.top = e.row
	}
	if e.row >= e.top+e.height {
		e.top = e.row - e.height + 1
	}
	// Never leave blank rows below the text while lines above are hidden.
	e.top = max(min(e.top, len(e.lines)-e.height), 0)
	x := ansi.StringWidth(string(e.lines[e.row][:min(e.col, len(e.lines[e.row]))]))
	w := e.textWidth()
	if x < e.left {
		e.left = x
	}
	if x >= e.left+w {
		e.left = x - w + 1
	}
}

// ScreenCursor returns the cursor's position inside the editor's area.
func (e Editor) ScreenCursor() (x, y int) {
	l := e.lines[e.row]
	cx := ansi.StringWidth(string(l[:min(e.col, len(l))]))
	return e.gutter() + cx - e.left, e.row - e.top
}

// View draws exactly height lines of at most width cells.
func (e Editor) View(h Highlight) string {
	var (
		out     = make([]string, 0, e.height)
		g       = e.gutter()
		w       = e.textWidth()
		offset  = e.byteOffset(e.top, 0)
		r1, c1  int
		r2, c2  int
		_, _, s = e.Selection()
	)
	if s {
		r1, c1, r2, c2 = e.selBounds()
	}

	for row := e.top; row < e.top+e.height; row++ {
		if row >= len(e.lines) {
			out = append(out, "")
			continue
		}
		num := fmt.Sprintf("%*d ", g-1, row+1)
		if row == e.row && e.focused {
			num = currentStyle.Render(num)
		} else {
			num = numberStyle.Render(num)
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

		for col, r := range e.lines[row] {
			st := e.styleAt(h, offset, s && inSel(row, col, r1, c1, r2, c2))
			if st != runStyle {
				flush()
				runStyle = st
			}
			run = append(run, r)
			offset += len(string(r))
		}
		flush()
		offset++ // the newline

		line := ansi.Cut(b.String(), e.left, e.left+w)
		out = append(out, num+line)
	}
	return strings.Join(out, "\n")
}

func (e Editor) styleAt(h Highlight, offset int, selected bool) *lipgloss.Style {
	switch {
	case selected:
		return &selStyle
	case !e.focused:
		return &otherStyle
	case !h.On:
		return nil
	case offset >= h.Start && offset < h.End:
		return &currentStyle
	case h.DimOthers:
		return &otherStyle
	default:
		return nil
	}
}

func inSel(row, col, r1, c1, r2, c2 int) bool {
	if row < r1 || row > r2 {
		return false
	}
	if row == r1 && col < c1 {
		return false
	}
	return row != r2 || col < c2
}
