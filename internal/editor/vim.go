package editor

import (
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// vimState is a command being typed, plus what outlives a command: the
// register, the last f/t search and the last change for dot-repeat.
type vimState struct {
	count   string // digits typed so far
	opCount int    // count typed before the operator: the 2 in 2d3w
	op      string // pending operator: "d", "c", "y", "gc" or ""
	prefix  string // waits for one more key: "g", "f" "t" "F" "T", "r", or "i"/"a" for a text object

	reg       register
	lastFind  findState
	lastCount int

	rec        []tea.KeyPressMsg // keys of the command in progress
	recording  bool
	recStart   int // Editor.changes when the command began
	lastChange []tea.KeyPressMsg
	replaying  bool
}

type findState struct {
	key string
	ch  rune
}

func (v *vimState) resetCmd() {
	v.count, v.opCount, v.op, v.prefix = "", 0, "", ""
}

func (v *vimState) reset() {
	v.resetCmd()
	v.recording = false
}

func (v vimState) idle() bool {
	return v.count == "" && v.op == "" && v.prefix == ""
}

func (v vimState) pendingText() string {
	s := ""
	if v.opCount > 0 {
		s = strconv.Itoa(v.opCount)
	}
	return s + v.op + v.count + v.prefix
}

// takeCount returns the effective count, 0 when none was typed: counts
// before and after an operator multiply (2d3w deletes six words).
func (v *vimState) takeCount() int {
	c, _ := strconv.Atoi(v.count)
	v.count = ""
	if v.opCount > 0 {
		if c == 0 {
			c = v.opCount
		} else {
			c *= v.opCount
		}
	}
	return c
}

func keyRune(k tea.KeyPressMsg) (rune, bool) {
	if k.Text == "" {
		return 0, false
	}
	return []rune(k.Text)[0], true
}

func normalizeNewlines(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// key dispatches by mode and records changes for dot-repeat: a change is
// every key from an idle normal-mode state until the editor is back there.
func (e *Editor) key(k tea.KeyPressMsg) Action {
	v := &e.vim
	if !v.replaying {
		if e.mode == Normal && v.idle() {
			v.rec, v.recStart, v.recording = nil, e.changes, true
		}
		if v.recording {
			v.rec = append(v.rec, k)
		}
	}

	var a Action
	switch e.mode {
	case Insert:
		e.insertKey(k)
	case Visual, VisualLine:
		a = e.visualKey(k)
	default:
		a = e.normalKey(k)
	}

	if !v.replaying && v.recording && e.mode == Normal && v.idle() {
		if e.changes != v.recStart && k.String() != "." {
			v.lastChange = v.rec
		}
		v.recording = false
	}
	return a
}

func (e *Editor) insertKey(k tea.KeyPressMsg) {
	if k.Code == tea.KeyExtended { // pasted text: never a key name like "enter"
		e.cur = e.buf.insert(e.cur, normalizeNewlines(k.Text))
		e.sticky = e.cur.col
		return
	}
	if e.escapeKey(k) {
		return
	}
	switch k.String() {
	case "esc":
		e.mode = Normal
		e.cur.col--
		e.vim.resetCmd()
	case "enter":
		e.cur = e.buf.insert(e.cur, "\n")
	case "backspace":
		e.backspace()
	case "ctrl+w":
		e.deleteWordBefore()
	case "ctrl+u":
		e.buf.remove(span{from: pos{e.cur.row, 0}, to: e.cur})
		e.cur.col = 0
	case "delete":
		e.deleteForward()
	case "left":
		e.cur.col = max(e.cur.col-1, 0)
	case "right":
		e.cur.col++
	case "up", "down":
		to, _, _ := e.buf.motion(k.String(), e.cur, 1, e.sticky, 0)
		e.cur = to
		return
	case "home":
		e.cur.col = 0
	case "end":
		e.cur.col = e.buf.lineLen(e.cur.row)
	case "tab":
		e.cur = e.buf.insert(e.cur, "  ")
	default:
		if k.Text != "" {
			e.cur = e.buf.insert(e.cur, normalizeNewlines(k.Text))
		}
	}
	e.sticky = e.cur.col
}

// escapeKey handles insert_escape: the first key is typed as usual and
// remembered; the second, within escapeWindow, removes it and leaves insert
// mode. Any other key, or a slow second key, is plain typing.
func (e *Editor) escapeKey(k tea.KeyPressMsg) bool {
	if len(e.escape) != 2 {
		return false
	}
	r, ok := keyRune(k)
	pending := !e.pendEsc.IsZero() && e.now().Sub(e.pendEsc) <= escapeWindow
	e.pendEsc = time.Time{}
	switch {
	case !ok || len(k.Text) != len(string(r)):
		return false
	case pending && r == e.escape[1] && e.cur.col > 0 && e.buf.lines[e.cur.row][e.cur.col-1] == e.escape[0]:
		e.backspace()
		e.mode = Normal
		e.cur.col--
		e.vim.resetCmd()
		return true
	case r == e.escape[0]:
		e.pendEsc = e.now()
	}
	return false
}

func (e *Editor) backspace() {
	switch {
	case e.cur.col > 0:
		e.buf.remove(span{from: pos{e.cur.row, e.cur.col - 1}, to: e.cur})
		e.cur.col--
	case e.cur.row > 0:
		prev := pos{e.cur.row - 1, e.buf.lineLen(e.cur.row - 1)}
		e.buf.remove(span{from: prev, to: e.cur})
		e.cur = prev
	}
}

// deleteWordBefore is insert mode's ctrl+w, as in vim: the blanks before
// the cursor, then the word (letters, digits, _) or the run of punctuation
// before them. At the start of a line it joins the line to the one above.
func (e *Editor) deleteWordBefore() {
	if e.cur.col == 0 {
		e.backspace()
		return
	}
	line, c := e.buf.lines[e.cur.row], e.cur.col
	for c > 0 && unicode.IsSpace(line[c-1]) {
		c--
	}
	if c > 0 {
		word := isWordRune(line[c-1])
		for c > 0 && !unicode.IsSpace(line[c-1]) && isWordRune(line[c-1]) == word {
			c--
		}
	}
	e.buf.remove(span{from: pos{e.cur.row, c}, to: e.cur})
	e.cur.col = c
}

func isWordRune(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func (e *Editor) deleteForward() {
	switch {
	case e.cur.col < e.buf.lineLen(e.cur.row):
		e.buf.remove(span{from: e.cur, to: pos{e.cur.row, e.cur.col + 1}})
	case e.cur.row < e.buf.lastRow():
		e.buf.remove(span{from: e.cur, to: pos{e.cur.row + 1, 0}})
	}
}

// argument consumes the key after f, t, F, T or r. ok is false when the key
// was not an argument.
func (e *Editor) argument(k tea.KeyPressMsg) (Action, bool) {
	v := &e.vim
	p := v.prefix
	if p != "f" && p != "t" && p != "F" && p != "T" && p != "r" {
		return None, false
	}
	v.prefix = ""
	ch, ok := keyRune(k)
	if !ok {
		v.resetCmd()
		return None, true
	}
	if p == "r" {
		e.replaceChars(ch, max(v.takeCount(), 1))
		v.resetCmd()
		return None, true
	}
	v.lastFind = findState{key: p, ch: ch}
	return e.motionKey(p, ch), true
}

func (e *Editor) normalKey(k tea.KeyPressMsg) Action {
	v := &e.vim
	if a, ok := e.argument(k); ok {
		return a
	}
	key := k.String()

	if p := v.prefix; p == "i" || p == "a" {
		v.prefix = ""
		ch, ok := keyRune(k)
		sp, found := e.buf.textObject(p == "a", ch, e.cur)
		if !ok || !found || v.op == "" {
			v.resetCmd()
			return None
		}
		op := v.op
		v.resetCmd()
		return e.apply(op, sp)
	}
	if v.prefix == "g" {
		v.prefix = ""
		key = "g" + key
	}

	if len(key) == 1 && key[0] >= '0' && key[0] <= '9' && (key != "0" || v.count != "") {
		v.count += key
		return None
	}

	switch key {
	case "esc":
		v.resetCmd()
		return None
	case "d", "c", "y", "gc":
		if v.op == key || (v.op == "gc" && key == "c") { // dd, cc, yy, gcc
			n := max(v.takeCount(), 1)
			op := v.op
			v.resetCmd()
			return e.apply(op, e.lines(n))
		}
		if v.op != "" {
			v.resetCmd()
			return None
		}
		v.opCount, _ = strconv.Atoi(v.count)
		v.count, v.op = "", key
		return None
	case "i", "a":
		if v.op != "" {
			v.prefix = key
			return None
		}
	case "g", "f", "t", "F", "T", "r":
		if key != "r" || v.op == "" {
			v.prefix = key
			return None
		}
	case ";", ",":
		f := v.lastFind
		if f.key == "" {
			v.resetCmd()
			return None
		}
		mk := f.key
		if key == "," {
			mk = map[string]string{"f": "F", "F": "f", "t": "T", "T": "t"}[mk]
		}
		return e.motionKey(mk, f.ch)
	}

	// An operator waits for a motion; anything else cancels it.
	if v.op != "" {
		return e.motionKey(key, 0)
	}
	return e.command(key)
}

// command runs a normal-mode command that is not an operator or a motion.
func (e *Editor) command(key string) Action {
	v := &e.vim
	raw := v.takeCount()
	n := max(raw, 1)
	v.lastCount = raw
	v.resetCmd()

	switch key {
	case "enter":
		return Run
	case ":":
		return Command
	case "=":
		return Format
	case "gt":
		if raw > 0 {
			return TabGoto
		}
		return TabNext
	case "gT":
		return TabPrev
	case "ctrl+e": // scroll the view down; the cursor stays unless it would leave it
		e.top = min(e.top+n, max(len(e.buf.lines)-e.height, 0))
		if e.cur.row < e.top {
			e.toRow(e.top)
		}
	case "ctrl+y": // scroll the view up
		e.top = max(e.top-n, 0)
		if e.cur.row >= e.top+e.height {
			e.toRow(e.top + e.height - 1)
		}
	case "x":
		return e.operate("d", "l", n)
	case "X":
		return e.operate("d", "h", n)
	case "D":
		return e.operate("d", "$", n)
	case "C":
		return e.operate("c", "$", n)
	case "s":
		return e.operate("c", "l", n)
	case "S":
		return e.apply("c", e.lines(n))
	case "Y":
		return e.apply("y", e.lines(n))
	case "p", "P":
		e.put(key == "P", n)
	case "J":
		e.join(max(n, 2))
	case "~":
		e.toggleCase(n)
	case "u":
		e.undoLast()
	case ".":
		e.repeat()
	case "i", "a", "I", "A", "o", "O":
		e.startInsert(key)
	case "v":
		e.anchor, e.mode = e.cur, Visual
	case "V":
		e.anchor, e.mode = e.cur, VisualLine
	default:
		e.move(key, raw, 0)
	}
	return None
}

// motionKey resolves a motion with the pending count, then moves the cursor
// or, with an operator pending, applies it.
func (e *Editor) motionKey(key string, arg rune) Action {
	v := &e.vim
	raw := v.takeCount()
	op := v.op
	v.resetCmd()
	if op == "" {
		e.move(key, raw, arg)
		return None
	}
	// cw on a word acts like ce (:help cw).
	if op == "c" && (key == "w" || key == "W") {
		if l := e.buf.lines[e.cur.row]; e.cur.col < len(l) && !unicode.IsSpace(l[e.cur.col]) {
			key = strings.Replace(key, "w", "e", 1)
			key = strings.Replace(key, "W", "E", 1)
		}
	}
	to, kind, ok := e.buf.motion(key, e.cur, raw, e.sticky, arg)
	if !ok {
		return None
	}
	return e.apply(op, e.motionSpan(e.cur, to, kind))
}

func (e *Editor) move(key string, raw int, arg rune) {
	to, kind, ok := e.buf.motion(key, e.cur, raw, e.sticky, arg)
	if !ok {
		return
	}
	e.cur = to
	switch {
	case key == "$" || key == "end":
		e.sticky = 1 << 30 // stay at line ends on j/k
	case kind != linewise || key == "G" || key == "gg":
		e.sticky = to.col
	}
}

// operate applies op over a motion from the cursor, as if typed op+motion.
func (e *Editor) operate(op, key string, raw int) Action {
	to, kind, ok := e.buf.motion(key, e.cur, raw, e.sticky, 0)
	if !ok {
		return None
	}
	return e.apply(op, e.motionSpan(e.cur, to, kind))
}

// motionSpan turns a motion into the range an operator acts on.
func (e *Editor) motionSpan(from, to pos, kind motionKind) span {
	a, b := from, to
	if b.before(a) {
		a, b = b, a
	}
	switch kind {
	case linewise:
		return span{from: a, to: b, linewise: true}
	case inclusive:
		b.col = min(b.col+1, e.buf.lineLen(b.row))
	default:
		// An exclusive motion that ends at the start of a later line stops at
		// the end of the line before it (:help exclusive).
		if b.row > a.row && b.col == 0 {
			b = pos{b.row - 1, e.buf.lineLen(b.row - 1)}
		}
	}
	return span{from: a, to: b}
}

// lines is n whole lines from the cursor down.
func (e *Editor) lines(n int) span {
	end := min(e.cur.row+n-1, e.buf.lastRow())
	return span{from: pos{e.cur.row, 0}, to: pos{end, 0}, linewise: true}
}

// apply runs operator op over sp. Deleted, changed and yanked text all go to
// the register; gc comments lines and leaves the register alone.
func (e *Editor) apply(op string, sp span) Action {
	if op == "gc" {
		e.comment(sp.from.row, sp.to.row)
		return None
	}
	e.vim.reg = register{text: e.buf.text(sp), linewise: sp.linewise}
	switch op {
	case "y":
		if sp.linewise {
			e.cur.row = sp.from.row
		} else {
			e.cur = sp.from
		}
		e.startFlash(sp)
		return Yanked
	case "d":
		e.save()
		e.buf.remove(sp)
		if sp.linewise {
			r := min(sp.from.row, e.buf.lastRow())
			e.cur = pos{r, firstNonBlank(e.buf.lines[r])}
		} else {
			e.cur = sp.from
		}
	case "c":
		e.save()
		if sp.linewise {
			first := e.buf.lines[sp.from.row]
			indent := append([]rune(nil), first[:firstNonBlank(first)]...)
			if strings.TrimSpace(string(first)) == "" {
				indent = nil
			}
			rest := append([][]rune{}, e.buf.lines[sp.to.row+1:]...)
			e.buf.lines = append(append(e.buf.lines[:sp.from.row], indent), rest...)
			e.cur = pos{sp.from.row, len(indent)}
		} else {
			e.buf.remove(sp)
			e.cur = sp.from
		}
		e.mode = Insert
	}
	e.sticky = e.cur.col
	return None
}

// comment toggles line comments (SetComment's prefix, "--" for SQL) on rows
// from..to, as Neovim's gc does: when every non-blank line is already commented it uncomments them,
// otherwise it comments each non-blank line at the range's shallowest
// indent. Blank lines are left as they are.
func (e *Editor) comment(from, to int) {
	blank := func(l []rune) bool { return strings.TrimSpace(string(l)) == "" }
	indent, all, any := len(e.buf.lines[from]), true, false
	for _, l := range e.buf.lines[from : to+1] {
		if blank(l) {
			continue
		}
		n := firstNonBlank(l)
		indent, any = min(indent, n), true
		all = all && strings.HasPrefix(string(l[n:]), e.commentPrefix())
	}
	if !any {
		return
	}
	e.save()
	for i := from; i <= to; i++ {
		l := e.buf.lines[i]
		if blank(l) {
			continue
		}
		if all {
			n := firstNonBlank(l)
			rest := l[n+len([]rune(e.commentPrefix())):]
			if len(rest) > 0 && rest[0] == ' ' {
				rest = rest[1:]
			}
			e.buf.lines[i] = append(append([]rune{}, l[:n]...), rest...)
		} else {
			e.buf.lines[i] = append(append(append([]rune{}, l[:indent]...), []rune(e.commentPrefix()+" ")...), l[indent:]...)
		}
	}
	e.cur = pos{from, firstNonBlank(e.buf.lines[from])}
	e.sticky = e.cur.col
}

// toRow moves the cursor to row, at the column j and k would keep.
func (e *Editor) toRow(row int) {
	e.cur = pos{row, min(e.sticky, max(len(e.buf.lines[row])-1, 0))}
}

// put pastes the register n times: after the cursor (p) or before it (P).
// Linewise text goes below or above the current line.
func (e *Editor) put(before bool, n int) {
	r := e.vim.reg
	if r.text == "" {
		return
	}
	e.save()
	text := strings.Repeat(r.text, n)
	if r.linewise {
		row := e.cur.row
		if !before {
			row++
		}
		e.buf.insertLines(row, strings.Split(strings.TrimSuffix(text, "\n"), "\n"))
		e.cur = pos{row, firstNonBlank(e.buf.lines[row])}
		return
	}
	at := e.cur
	if !before && e.buf.lineLen(at.row) > 0 {
		at.col++
	}
	end := e.buf.insert(at, text)
	e.cur = pos{end.row, max(end.col-1, 0)}
}

// join joins n lines into one, separated by single spaces (:help J).
func (e *Editor) join(n int) {
	if e.cur.row >= e.buf.lastRow() {
		return
	}
	e.save()
	for range n - 1 {
		r := e.cur.row
		if r >= e.buf.lastRow() {
			break
		}
		left := strings.TrimRight(string(e.buf.lines[r]), " \t")
		right := strings.TrimLeft(string(e.buf.lines[r+1]), " \t")
		sep := " "
		if left == "" || right == "" || strings.HasPrefix(right, ")") {
			sep = ""
		}
		e.buf.lines[r] = []rune(left + sep + right)
		e.buf.lines = append(e.buf.lines[:r+1], e.buf.lines[r+2:]...)
		e.cur.col = len([]rune(left))
	}
}

func (e *Editor) replaceChars(ch rune, n int) {
	l := e.buf.lines[e.cur.row]
	if e.cur.col+n > len(l) {
		return
	}
	e.save()
	for i := range n {
		l[e.cur.col+i] = ch
	}
	e.cur.col += n - 1
}

func (e *Editor) toggleCase(n int) {
	l := e.buf.lines[e.cur.row]
	if len(l) == 0 {
		return
	}
	e.save()
	end := min(e.cur.col+n, len(l))
	for i := e.cur.col; i < end; i++ {
		if unicode.IsUpper(l[i]) {
			l[i] = unicode.ToLower(l[i])
		} else {
			l[i] = unicode.ToUpper(l[i])
		}
	}
	e.cur.col = end
}

func (e *Editor) startInsert(key string) {
	e.save()
	switch key {
	case "a":
		e.cur.col = min(e.cur.col+1, e.buf.lineLen(e.cur.row))
	case "I":
		e.cur.col = firstNonBlank(e.buf.lines[e.cur.row])
	case "A":
		e.cur.col = e.buf.lineLen(e.cur.row)
	case "o", "O":
		row := e.cur.row
		if key == "o" {
			row++
		}
		e.buf.insertLines(row, []string{""})
		e.cur = pos{row, 0}
	}
	e.mode = Insert
}

// repeat replays the last change (:help .).
func (e *Editor) repeat() {
	v := &e.vim
	if len(v.lastChange) == 0 || v.replaying {
		return
	}
	v.replaying = true
	for _, k := range v.lastChange {
		e.key(k)
	}
	v.replaying = false
	if e.mode == Insert { // a replayed insert ended without Esc
		e.mode = Normal
	}
}

func (e *Editor) visualKey(k tea.KeyPressMsg) Action {
	v := &e.vim
	if a, ok := e.argument(k); ok {
		return a
	}
	key := k.String()

	if p := v.prefix; p == "i" || p == "a" {
		v.resetCmd()
		ch, _ := keyRune(k)
		switch sp, ok := e.buf.textObject(p == "a", ch, e.cur); {
		case ok && sp.linewise: // ip, ap: select the lines
			e.mode = VisualLine
			e.anchor, e.cur = pos{sp.from.row, 0}, pos{sp.to.row, 0}
		case ok && sp.to.col > 0:
			e.mode = Visual
			e.anchor, e.cur = sp.from, pos{sp.to.row, sp.to.col - 1}
		}
		return None
	}
	if v.prefix == "g" {
		v.prefix = ""
		key = "g" + key
	}
	if len(key) == 1 && key[0] >= '0' && key[0] <= '9' && (key != "0" || v.count != "") {
		v.count += key
		return None
	}

	switch key {
	case "esc":
		v.resetCmd()
		e.mode = Normal
	case "v", "V":
		m := map[string]Mode{"v": Visual, "V": VisualLine}[key]
		if e.mode == m {
			e.mode = Normal
		} else {
			e.mode = m
		}
	case "o":
		e.anchor, e.cur = e.cur, e.anchor
	case "d", "x", "c", "s", "y", "gc":
		sp := e.selection()
		e.mode = Normal
		op := map[string]string{"d": "d", "x": "d", "c": "c", "s": "c", "y": "y", "gc": "gc"}[key]
		return e.apply(op, sp)
	case "enter":
		return Run
	case ":":
		return Command
	case "=":
		return Format
	case "i", "a", "g", "f", "t", "F", "T":
		v.prefix = key
	default:
		raw := v.takeCount()
		v.resetCmd()
		e.move(key, raw, 0)
	}
	return None
}
