// Package editor is pgterm's SQL editor: a vim subset over a line buffer.
// It knows nothing about SQL or databases; the caller passes in the byte
// range to highlight and decides what an Action means.
//
// Files: buffer.go holds the text, motion.go the motions and text objects,
// vim.go the key grammar, view.go the drawing. Columns are counted in runes;
// screen positions use display width.
package editor

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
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
	None    Action = iota
	Run            // run the statement or selection
	Command        // ":" — open the command line
	TabNext        // gt
	TabPrev        // gT
	TabGoto        // {count}gt; Count() says which tab
	Yanked         // text was yanked; flash it, then call EndFlash
	Format         // "=": format the statement or selection
)

const undoLimit = 200

type snapshot struct {
	lines [][]rune
	cur   pos
}

// register is vim's unnamed register.
type register struct {
	text     string
	linewise bool
}

// Register is the text of the unnamed register, as the last yank, delete
// or change left it.
func (e *Editor) Register() string { return e.vim.reg.text }

type Editor struct {
	buf    buffer
	cur    pos
	sticky int // column j/k try to return to
	mode   Mode
	anchor pos // visual selection start

	commentMark string // gc's line comment; "" is SQL's --

	vim vimState

	undo    []snapshot
	changes int // bumped on every change; dot-repeat compares it

	flash    span
	flashOn  bool
	flashSeq int

	width, height int
	top, left     int // first visible row; first visible display column
	focused       bool
	styles        Styles
	boldSyntax    []lipgloss.Style // Styles.Syntax, bold: the statement that will run

	relative bool      // relative line numbers
	escape   []rune    // two insert-mode keys that act as Esc, e.g. "jk"
	pendEsc  time.Time // when the first escape key was typed; zero if not
	now      func() time.Time
}

// escapeWindow is how quickly the second escape key must follow the first,
// like vim's timeoutlen.
const escapeWindow = time.Second

// SetRelativeNumber turns relative line numbers on or off.
func (e *Editor) SetRelativeNumber(on bool) { e.relative = on }

// SetInsertEscape sets two keys that leave insert mode when typed within a
// second of each other, e.g. "jk". An empty string turns it off.
func (e *Editor) SetInsertEscape(keys string) {
	e.escape = nil
	if r := []rune(keys); len(r) == 2 {
		e.escape = r
	}
}

func New() Editor {
	// At least 1×1 from the start: Bubble Tea draws once before the first
	// window size arrives, and a zero height breaks the scroll arithmetic.
	e := Editor{buf: newBuffer(""), width: 1, height: 1, focused: true, now: time.Now}
	e.SetStyles(DefaultStyles())
	return e
}

// SetComment sets what gc puts before a line: "--" for SQL (the
// default), "#" for a shell script.
func (e *Editor) SetComment(prefix string) { e.commentMark = prefix }

func (e *Editor) commentPrefix() string {
	if e.commentMark == "" {
		return "--"
	}
	return e.commentMark
}

func (e *Editor) SetSize(width, height int) {
	e.width, e.height = max(width, 1), max(height, 1)
	e.scroll()
}

func (e *Editor) SetFocused(f bool) { e.focused = f }

// SetValue replaces the buffer and puts the cursor at the start.
func (e *Editor) SetValue(s string) {
	e.buf = newBuffer(s)
	e.cur, e.sticky, e.top, e.left = pos{}, 0, 0, 0
	e.mode = Normal
	e.undo = nil
	e.vim.reset()
	e.scroll()
}

func (e Editor) Value() string { return e.buf.String() }

func (e Editor) Mode() Mode { return e.mode }

// Cursor returns the cursor's row and rune column in the buffer.
func (e Editor) Cursor() (row, col int) { return e.cur.row, e.cur.col }

// Offset returns the cursor's byte offset in Value().
func (e Editor) Offset() int { return e.buf.offset(e.cur) }

// Count is the count typed before the last command, 0 if none.
func (e Editor) Count() int { return e.vim.lastCount }

// Pending is the part of a command typed so far, like "2d" or "ci", for the
// status bar.
func (e Editor) Pending() string { return e.vim.pendingText() }

// Selection returns the byte range [start, end) of the visual selection.
func (e Editor) Selection() (start, end int, ok bool) {
	if e.mode != Visual && e.mode != VisualLine {
		return 0, 0, false
	}
	s := e.selection()
	if s.linewise {
		s = span{from: pos{s.from.row, 0}, to: pos{s.to.row, e.buf.lineLen(s.to.row)}}
	}
	return e.buf.offset(s.from), e.buf.offset(s.to), true
}

// selection is the visual selection as a span: inclusive of the cursor
// character in charwise mode.
func (e Editor) selection() span {
	a, b := e.anchor, e.cur
	if b.before(a) {
		a, b = b, a
	}
	if e.mode == VisualLine {
		return span{from: a, to: b, linewise: true}
	}
	return span{from: a, to: pos{b.row, min(b.col+1, e.buf.lineLen(b.row))}}
}

// FlashSeq identifies the current yank flash; EndFlash clears it unless a
// newer flash has started.
func (e Editor) FlashSeq() int { return e.flashSeq }

func (e *Editor) EndFlash(seq int) {
	if seq == e.flashSeq {
		e.flashOn = false
	}
}

func (e *Editor) startFlash(s span) {
	e.flash, e.flashOn = s, true
	e.flashSeq++
}

// Key applies one key press.
func (e *Editor) Key(k tea.KeyPressMsg) Action {
	a := e.key(k)
	e.clampCol()
	e.scroll()
	return a
}

// Paste inserts text at the cursor as one undoable change.
func (e *Editor) Paste(s string) {
	// Through the key path, so dot-repeat of an insert replays the paste.
	if e.mode != Insert {
		e.save()
		e.cur = e.buf.insert(e.cur, normalizeNewlines(s))
	} else {
		e.key(tea.KeyPressMsg{Code: tea.KeyExtended, Text: s})
	}
	e.clampCol()
	e.scroll()
}

// ReplaceRange replaces the bytes [start, end) of Value() with text as one
// undoable change, leaving the cursor at the start of the new text.
func (e *Editor) ReplaceRange(start, end int, text string) {
	from, to := e.buf.posAt(start), e.buf.posAt(end)
	e.save()
	e.buf.remove(span{from: from, to: to})
	e.buf.insert(from, text)
	e.cur = from
	e.mode = Normal
	e.clampCol()
	e.scroll()
}

// CompleteWord replaces the bytes from start to the cursor with text, in
// insert mode, as accepting a completion does: it is part of the insert, so
// one undo takes it back with the rest of what was typed.
func (e *Editor) CompleteWord(start int, text string) {
	if e.mode != Insert {
		return
	}
	from := e.buf.posAt(min(start, e.Offset()))
	e.buf.remove(span{from: from, to: e.cur})
	e.cur = e.buf.insert(from, text)
	e.sticky = e.cur.col
	e.scroll()
}

// clampCol keeps the cursor on a character in normal and visual mode, and
// allows the position after the last character in insert mode.
func (e *Editor) clampCol() {
	e.cur.row = min(max(e.cur.row, 0), e.buf.lastRow())
	limit := e.buf.lineLen(e.cur.row)
	if e.mode != Insert && limit > 0 {
		limit--
	}
	e.cur.col = min(max(e.cur.col, 0), limit)
}

// save records an undo point before a change.
func (e *Editor) save() {
	e.undo = append(e.undo, snapshot{lines: e.buf.clone(), cur: e.cur})
	if len(e.undo) > undoLimit {
		e.undo = e.undo[1:]
	}
	e.changes++
}

func (e *Editor) undoLast() {
	if len(e.undo) == 0 {
		return
	}
	s := e.undo[len(e.undo)-1]
	e.undo = e.undo[:len(e.undo)-1]
	e.buf.lines, e.cur = s.lines, s.cur
}
