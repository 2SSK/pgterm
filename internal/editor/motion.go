package editor

import (
	"strings"
	"unicode"
)

// motionKind decides how an operator treats the range a motion covers
// (vim :help exclusive, :help linewise).
type motionKind int

const (
	exclusive motionKind = iota // the target character is not included
	inclusive                   // the target character is included
	linewise                    // whole lines
)

type class int

const (
	blank class = iota
	word
	punct
)

func classOf(r rune, big bool) class {
	switch {
	case unicode.IsSpace(r):
		return blank
	case big:
		return word // WORD: any run of non-blanks
	case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
		return word
	default:
		return punct
	}
}

func firstNonBlank(l []rune) int {
	for i, r := range l {
		if !unicode.IsSpace(r) {
			return i
		}
	}
	return 0
}

// motion resolves a motion key from p. raw is the typed count, 0 when none
// was typed; sticky is the column j/k aim for; arg is the character for f, t,
// F and T.
func (b *buffer) motion(key string, p pos, raw int, sticky int, arg rune) (pos, motionKind, bool) {
	count := max(raw, 1)
	switch key {
	case "h", "left":
		return pos{p.row, max(p.col-count, 0)}, exclusive, p.col > 0
	case "l", "right":
		return pos{p.row, min(p.col+count, b.lineLen(p.row))}, exclusive, p.col < b.lineLen(p.row)
	case "j", "down":
		r := min(p.row+count, b.lastRow())
		return pos{r, sticky}, linewise, r != p.row
	case "k", "up":
		r := max(p.row-count, 0)
		return pos{r, sticky}, linewise, r != p.row
	case "0", "home":
		return pos{p.row, 0}, exclusive, true
	case "^":
		return pos{p.row, firstNonBlank(b.lines[p.row])}, exclusive, true
	case "$", "end":
		r := min(p.row+count-1, b.lastRow())
		return pos{r, max(b.lineLen(r)-1, 0)}, inclusive, true
	case "G":
		r := b.lastRow()
		if raw > 0 {
			r = min(raw-1, b.lastRow())
		}
		return pos{r, firstNonBlank(b.lines[r])}, linewise, true
	case "gg":
		r := min(count-1, b.lastRow())
		return pos{r, firstNonBlank(b.lines[r])}, linewise, true
	case "w", "W":
		return b.repeatFlat(p, count, func(i int) int { return b.wordForward(i, key == "W") }), exclusive, true
	case "b", "B":
		return b.repeatFlat(p, count, func(i int) int { return b.wordBack(i, key == "B") }), exclusive, true
	case "e", "E":
		return b.repeatFlat(p, count, func(i int) int { return b.wordEnd(i, key == "E") }), inclusive, true
	case "f", "t", "F", "T":
		return b.find(key, p, count, arg)
	}
	return p, exclusive, false
}

func (b *buffer) repeatFlat(p pos, count int, step func(int) int) pos {
	i := b.toFlat(p)
	for range count {
		i = step(i)
	}
	return b.fromFlat(i)
}

// wordForward returns the start of the next word. It may return len(buf):
// "dw" on the last word must reach the end.
func (b *buffer) wordForward(i int, big bool) int {
	buf := b.flat()
	if i >= len(buf) {
		return len(buf)
	}
	if c := classOf(buf[i], big); c != blank {
		for i < len(buf) && classOf(buf[i], big) == c {
			i++
		}
	}
	for i < len(buf) && classOf(buf[i], big) == blank {
		i++
	}
	return i
}

func (b *buffer) wordEnd(i int, big bool) int {
	buf := b.flat()
	i++
	for i < len(buf) && classOf(buf[i], big) == blank {
		i++
	}
	if i >= len(buf) {
		return max(len(buf)-1, 0)
	}
	c := classOf(buf[i], big)
	for i+1 < len(buf) && classOf(buf[i+1], big) == c {
		i++
	}
	return i
}

func (b *buffer) wordBack(i int, big bool) int {
	buf := b.flat()
	i--
	for i > 0 && classOf(buf[i], big) == blank {
		i--
	}
	if i <= 0 {
		return 0
	}
	c := classOf(buf[i], big)
	for i > 0 && classOf(buf[i-1], big) == c {
		i--
	}
	return i
}

// find implements f, t, F and T: the count-th arg on the current line.
func (b *buffer) find(key string, p pos, count int, arg rune) (pos, motionKind, bool) {
	l := b.lines[p.row]
	forward := key == "f" || key == "t"
	c := p.col
	for n := 0; n < count; {
		if forward {
			c++
		} else {
			c--
		}
		if c < 0 || c >= len(l) {
			return p, exclusive, false
		}
		if l[c] == arg {
			n++
		}
	}
	switch key {
	case "f":
		return pos{p.row, c}, inclusive, true
	case "t":
		return pos{p.row, c - 1}, inclusive, true
	case "F":
		return pos{p.row, c}, exclusive, true
	default: // T
		return pos{p.row, c + 1}, exclusive, true
	}
}

// textObject resolves iw, aw, iW, aW, i" a" i' a' i` a`, and the bracket
// objects i( a( ib ab i[ a[ i{ a{ iB aB i< a<.
func (b *buffer) textObject(around bool, obj rune, p pos) (span, bool) {
	switch obj {
	case 'w', 'W':
		return b.wordObject(around, obj == 'W', p)
	case '"', '\'', '`':
		return b.quoteObject(around, obj, p)
	case '(', ')', 'b':
		return b.bracketObject(around, '(', ')', p)
	case '[', ']':
		return b.bracketObject(around, '[', ']', p)
	case '{', '}', 'B':
		return b.bracketObject(around, '{', '}', p)
	case '<', '>':
		return b.bracketObject(around, '<', '>', p)
	case 'p':
		return b.paragraphObject(around, p), true
	}
	return span{}, false
}

// paragraphObject is ip or ap, linewise: the run of non-blank lines around
// p (or of blank lines, when p is on one); ap adds the blank lines after it,
// or before it at the end of the text.
func (b *buffer) paragraphObject(around bool, p pos) span {
	blank := func(r int) bool { return strings.TrimSpace(string(b.lines[r])) == "" }
	kind := blank(p.row)
	from, to := p.row, p.row
	for from > 0 && blank(from-1) == kind {
		from--
	}
	for to < b.lastRow() && blank(to+1) == kind {
		to++
	}
	if around && !kind {
		switch {
		case to < b.lastRow():
			for to < b.lastRow() && blank(to+1) {
				to++
			}
		default:
			for from > 0 && blank(from-1) {
				from--
			}
		}
	}
	return span{from: pos{from, 0}, to: pos{to, 0}, linewise: true}
}

func (b *buffer) wordObject(around, big bool, p pos) (span, bool) {
	l := b.lines[p.row]
	if len(l) == 0 {
		return span{}, false
	}
	at := min(p.col, len(l)-1)
	c := classOf(l[at], big)
	s, e := at, at+1
	for s > 0 && classOf(l[s-1], big) == c {
		s--
	}
	for e < len(l) && classOf(l[e], big) == c {
		e++
	}
	if around && c != blank {
		trail := e
		for trail < len(l) && classOf(l[trail], big) == blank {
			trail++
		}
		if trail > e {
			e = trail
		} else {
			for s > 0 && classOf(l[s-1], big) == blank {
				s--
			}
		}
	}
	return span{from: pos{p.row, s}, to: pos{p.row, e}}, true
}

func (b *buffer) quoteObject(around bool, q rune, p pos) (span, bool) {
	l := b.lines[p.row]
	var quotes []int
	for i, r := range l {
		if r == q && (i == 0 || l[i-1] != '\\') {
			quotes = append(quotes, i)
		}
	}
	for k := 0; k+1 < len(quotes); k += 2 {
		open, close := quotes[k], quotes[k+1]
		if p.col <= close {
			if around {
				return span{from: pos{p.row, open}, to: pos{p.row, close + 1}}, true
			}
			return span{from: pos{p.row, open + 1}, to: pos{p.row, close}}, true
		}
	}
	return span{}, false
}

func (b *buffer) bracketObject(around bool, open, close rune, p pos) (span, bool) {
	buf := b.flat()
	i := b.toFlat(p)
	if i >= len(buf) {
		i = len(buf) - 1
	}
	if i < 0 {
		return span{}, false
	}

	start := -1
	if buf[i] == open {
		start = i
	} else {
		depth := 0
		for j := i; j >= 0; j-- {
			switch {
			case buf[j] == close && j != i:
				depth++
			case buf[j] == open && depth == 0:
				start = j
			case buf[j] == open:
				depth--
			}
			if start >= 0 {
				break
			}
		}
	}
	if start < 0 {
		return span{}, false
	}
	depth := 0
	for j := start + 1; j < len(buf); j++ {
		switch buf[j] {
		case open:
			depth++
		case close:
			if depth == 0 {
				if around {
					return span{from: b.fromFlat(start), to: b.fromFlat(j + 1)}, true
				}
				return span{from: b.fromFlat(start + 1), to: b.fromFlat(j)}, true
			}
			depth--
		}
	}
	return span{}, false
}
