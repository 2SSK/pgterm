// Package editor is pgterm's SQL editor: a small vim subset over a line
// buffer. It knows nothing about SQL or databases; the caller passes in the
// byte range to highlight and decides what a Run action means.
//
// Columns are counted in runes; screen positions use display width, so wide
// characters scroll and place the cursor correctly.
package editor

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

type Mode int

const (
	Normal Mode = iota
	Insert
	Visual
	VisualLine
)

func (m Mode) String() string {
	return [...]string{"NORMAL", "INSERT", "VISUAL", "V-LINE"}[m]
}

// Action tells the caller what a key asked for beyond editing.
type Action int

const (
	None Action = iota
	Run
)

const undoLimit = 200

type snapshot struct {
	lines    [][]rune
	row, col int
}

type Editor struct {
	lines     [][]rune
	row, col  int
	stickyCol int // column j/k try to return to
	mode      Mode
	anchorRow int // visual selection start
	anchorCol int
	pending   string // first key of a two-key command: "g" or "d"
	undo      []snapshot

	width, height int
	top, left     int // first visible row; first visible display column
	focused       bool
}

func New() Editor {
	return Editor{lines: [][]rune{{}}, focused: true}
}

func (e *Editor) SetSize(width, height int) {
	e.width, e.height = max(width, 1), max(height, 1)
	e.scroll()
}

func (e *Editor) SetFocused(f bool) { e.focused = f }

// SetValue replaces the buffer and puts the cursor at the start.
func (e *Editor) SetValue(s string) {
	e.lines = nil
	for _, l := range strings.Split(s, "\n") {
		e.lines = append(e.lines, []rune(l))
	}
	e.row, e.col, e.stickyCol, e.top, e.left = 0, 0, 0, 0, 0
	e.mode = Normal
	e.undo = nil
	e.scroll()
}

func (e Editor) Value() string {
	parts := make([]string, len(e.lines))
	for i, l := range e.lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}

func (e Editor) Mode() Mode { return e.mode }

// Cursor returns the cursor's row and rune column in the buffer.
func (e Editor) Cursor() (row, col int) { return e.row, e.col }

// Offset returns the cursor's byte offset in Value().
func (e Editor) Offset() int { return e.byteOffset(e.row, e.col) }

// Selection returns the byte range [start, end) of the visual selection.
func (e Editor) Selection() (start, end int, ok bool) {
	if e.mode != Visual && e.mode != VisualLine {
		return 0, 0, false
	}
	r1, c1, r2, c2 := e.selBounds()
	return e.byteOffset(r1, c1), e.byteOffset(r2, c2), true
}

// selBounds returns the selection as rune positions, end exclusive.
func (e Editor) selBounds() (r1, c1, r2, c2 int) {
	r1, c1, r2, c2 = e.anchorRow, e.anchorCol, e.row, e.col
	if r2 < r1 || (r2 == r1 && c2 < c1) {
		r1, c1, r2, c2 = r2, c2, r1, c1
	}
	if e.mode == VisualLine {
		return r1, 0, r2, len(e.lines[r2])
	}
	return r1, c1, r2, min(c2+1, len(e.lines[r2]))
}

func (e Editor) byteOffset(row, col int) int {
	n := 0
	for i := 0; i < row; i++ {
		n += len(string(e.lines[i])) + 1
	}
	return n + len(string(e.lines[row][:min(col, len(e.lines[row]))]))
}

// Key applies one key press.
func (e *Editor) Key(k tea.KeyPressMsg) Action {
	var a Action
	switch e.mode {
	case Insert:
		e.insertKey(k)
	default:
		a = e.normalKey(k)
	}
	e.clampCol()
	e.scroll()
	return a
}

// Paste inserts text at the cursor as one undoable change.
func (e *Editor) Paste(s string) {
	if e.mode != Insert {
		e.save()
	}
	e.insertText(strings.ReplaceAll(s, "\r\n", "\n"))
	e.clampCol()
	e.scroll()
}

func (e *Editor) insertKey(k tea.KeyPressMsg) {
	switch k.String() {
	case "esc":
		e.mode = Normal
		e.col = max(e.col-1, 0)
	case "enter":
		e.insertText("\n")
	case "backspace":
		e.backspace()
	case "delete":
		e.deleteForward()
	case "left":
		e.col = max(e.col-1, 0)
	case "right":
		e.col++
	case "up":
		e.vertical(-1)
		return
	case "down":
		e.vertical(1)
		return
	case "home":
		e.col = 0
	case "end":
		e.col = len(e.lines[e.row])
	case "tab":
		e.insertText("  ")
	default:
		if k.Text != "" {
			e.insertText(k.Text)
		}
	}
	e.stickyCol = e.col
}

func (e *Editor) normalKey(k tea.KeyPressMsg) Action {
	key := k.String()

	if p := e.pending; p != "" {
		e.pending = ""
		switch p + key {
		case "gg":
			e.row, e.col = 0, 0
		case "dd":
			e.deleteLines(e.row, e.row)
		}
		e.stickyCol = e.col
		return None
	}

	visual := e.mode == Visual || e.mode == VisualLine
	switch key {
	case "h", "left":
		e.col = max(e.col-1, 0)
	case "l", "right":
		e.col++
	case "j", "down":
		e.vertical(1)
		return None
	case "k", "up":
		e.vertical(-1)
		return None
	case "0", "home":
		e.col = 0
	case "^":
		e.col = firstNonBlank(e.lines[e.row])
	case "$", "end":
		e.col = len(e.lines[e.row])
	case "w":
		e.wordForward()
	case "b":
		e.wordBack()
	case "e":
		e.wordEnd()
	case "G":
		e.row, e.col = len(e.lines)-1, 0
	case "g":
		e.pending = "g"
	case "enter":
		return Run
	case "esc":
		e.mode = Normal
	case "v":
		e.toggleVisual(Visual)
	case "V":
		e.toggleVisual(VisualLine)
	case "x", "d":
		switch {
		case visual:
			e.deleteSelection()
		case key == "x":
			e.save()
			l := e.lines[e.row]
			if e.col < len(l) {
				e.lines[e.row] = append(l[:e.col:e.col], l[e.col+1:]...)
			}
		default:
			e.pending = "d"
		}
	case "D":
		if !visual {
			e.save()
			e.lines[e.row] = e.lines[e.row][:e.col:e.col]
		}
	case "u":
		if !visual {
			e.undoLast()
		}
	case "i", "a", "I", "A", "o", "O":
		if !visual {
			e.startInsert(key)
		}
	}
	e.stickyCol = e.col
	return None
}

func (e *Editor) toggleVisual(m Mode) {
	switch e.mode {
	case m:
		e.mode = Normal
	case Normal:
		e.anchorRow, e.anchorCol = e.row, e.col
		e.mode = m
	default:
		e.mode = m
	}
}

func (e *Editor) startInsert(key string) {
	e.save()
	switch key {
	case "a":
		e.col = min(e.col+1, len(e.lines[e.row]))
	case "I":
		e.col = firstNonBlank(e.lines[e.row])
	case "A":
		e.col = len(e.lines[e.row])
	case "o", "O":
		at := e.row
		if key == "o" {
			at++
		}
		e.lines = append(e.lines[:at], append([][]rune{{}}, e.lines[at:]...)...)
		e.row, e.col = at, 0
	}
	e.mode = Insert
}

func (e *Editor) insertText(s string) {
	parts := strings.Split(s, "\n")
	line := e.lines[e.row]
	col := min(e.col, len(line))
	head, tail := string(line[:col]), string(line[col:])

	if len(parts) == 1 {
		e.lines[e.row] = []rune(head + s + tail)
		e.col = col + len([]rune(s))
		return
	}
	added := make([][]rune, len(parts))
	added[0] = []rune(head + parts[0])
	for i := 1; i < len(parts)-1; i++ {
		added[i] = []rune(parts[i])
	}
	last := parts[len(parts)-1]
	added[len(parts)-1] = []rune(last + tail)

	rest := append([][]rune{}, e.lines[e.row+1:]...)
	e.lines = append(append(e.lines[:e.row], added...), rest...)
	e.row += len(parts) - 1
	e.col = len([]rune(last))
}

func (e *Editor) backspace() {
	switch {
	case e.col > 0:
		l := e.lines[e.row]
		e.lines[e.row] = append(l[:e.col-1:e.col-1], l[e.col:]...)
		e.col--
	case e.row > 0:
		prev := e.lines[e.row-1]
		e.col = len(prev)
		e.lines[e.row-1] = append(prev[:len(prev):len(prev)], e.lines[e.row]...)
		e.lines = append(e.lines[:e.row], e.lines[e.row+1:]...)
		e.row--
	}
}

func (e *Editor) deleteForward() {
	l := e.lines[e.row]
	switch {
	case e.col < len(l):
		e.lines[e.row] = append(l[:e.col:e.col], l[e.col+1:]...)
	case e.row < len(e.lines)-1:
		e.lines[e.row] = append(l[:len(l):len(l)], e.lines[e.row+1]...)
		e.lines = append(e.lines[:e.row+1], e.lines[e.row+2:]...)
	}
}

// deleteLines removes rows r1..r2 inclusive, leaving at least one line.
func (e *Editor) deleteLines(r1, r2 int) {
	e.save()
	e.lines = append(e.lines[:r1], e.lines[r2+1:]...)
	if len(e.lines) == 0 {
		e.lines = [][]rune{{}}
	}
	e.row = min(r1, len(e.lines)-1)
	e.col = firstNonBlank(e.lines[e.row])
}

func (e *Editor) deleteSelection() {
	r1, c1, r2, c2 := e.selBounds()
	mode := e.mode
	e.mode = Normal
	if mode == VisualLine {
		e.deleteLines(r1, r2)
		return
	}
	e.save()
	head := e.lines[r1][:c1:c1]
	merged := append(head, e.lines[r2][c2:]...)
	e.lines = append(append(e.lines[:r1], merged), e.lines[r2+1:]...)
	e.row, e.col = r1, c1
}

func (e *Editor) vertical(d int) {
	e.row = min(max(e.row+d, 0), len(e.lines)-1)
	e.col = e.stickyCol
	e.clampCol()
	e.scroll()
}

// clampCol keeps the cursor on a character in normal and visual mode, and
// allows the position after the last character in insert mode.
func (e *Editor) clampCol() {
	limit := len(e.lines[e.row])
	if e.mode != Insert && limit > 0 {
		limit--
	}
	e.col = min(max(e.col, 0), limit)
}

func (e *Editor) save() {
	cp := make([][]rune, len(e.lines))
	for i, l := range e.lines {
		cp[i] = append([]rune(nil), l...)
	}
	e.undo = append(e.undo, snapshot{lines: cp, row: e.row, col: e.col})
	if len(e.undo) > undoLimit {
		e.undo = e.undo[1:]
	}
}

func (e *Editor) undoLast() {
	if len(e.undo) == 0 {
		return
	}
	s := e.undo[len(e.undo)-1]
	e.undo = e.undo[:len(e.undo)-1]
	e.lines, e.row, e.col = s.lines, s.row, s.col
}

func firstNonBlank(l []rune) int {
	for i, r := range l {
		if !unicode.IsSpace(r) {
			return i
		}
	}
	return 0
}

// Word motions work on a flat view of the buffer where line breaks are
// blanks, so they cross lines the way vim's do.

type class int

const (
	blank class = iota
	word
	punct
)

func classOf(r rune) class {
	switch {
	case unicode.IsSpace(r):
		return blank
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
		return word
	default:
		return punct
	}
}

func (e Editor) flat() ([]rune, int) {
	var buf []rune
	pos := 0
	for i, l := range e.lines {
		if i == e.row {
			pos = len(buf) + e.col
		}
		buf = append(buf, l...)
		buf = append(buf, '\n')
	}
	return buf[:len(buf)-1], pos
}

func (e *Editor) setFlat(pos int) {
	for i, l := range e.lines {
		if pos <= len(l) {
			e.row, e.col = i, pos
			return
		}
		pos -= len(l) + 1
	}
}

func (e *Editor) wordForward() {
	buf, i := e.flat()
	if i >= len(buf) {
		return
	}
	if c := classOf(buf[i]); c != blank {
		for i < len(buf) && classOf(buf[i]) == c {
			i++
		}
	}
	for i < len(buf) && classOf(buf[i]) == blank {
		i++
	}
	e.setFlat(min(i, max(len(buf)-1, 0)))
}

func (e *Editor) wordEnd() {
	buf, i := e.flat()
	i++
	for i < len(buf) && classOf(buf[i]) == blank {
		i++
	}
	if i >= len(buf) {
		return
	}
	c := classOf(buf[i])
	for i+1 < len(buf) && classOf(buf[i+1]) == c {
		i++
	}
	e.setFlat(i)
}

func (e *Editor) wordBack() {
	buf, i := e.flat()
	i--
	for i > 0 && classOf(buf[i]) == blank {
		i--
	}
	if i < 0 {
		return
	}
	c := classOf(buf[i])
	for i > 0 && classOf(buf[i-1]) == c {
		i--
	}
	e.setFlat(i)
}
