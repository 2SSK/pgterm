package editor

import "strings"

// pos is a place in the buffer: a row and a rune column.
type pos struct{ row, col int }

func (p pos) before(q pos) bool {
	return p.row < q.row || (p.row == q.row && p.col < q.col)
}

// span is a range of text. A charwise span runs from `from` up to, but not
// including, `to`. A linewise span covers rows from.row through to.row whole.
type span struct {
	from, to pos
	linewise bool
}

// buffer is the text: never empty, always at least one (possibly empty) line.
// It knows nothing about vim.
type buffer struct {
	lines [][]rune
}

func newBuffer(s string) buffer {
	var b buffer
	for _, l := range strings.Split(s, "\n") {
		b.lines = append(b.lines, []rune(l))
	}
	return b
}

func (b *buffer) String() string {
	parts := make([]string, len(b.lines))
	for i, l := range b.lines {
		parts[i] = string(l)
	}
	return strings.Join(parts, "\n")
}

func (b *buffer) lineLen(row int) int { return len(b.lines[row]) }

func (b *buffer) lastRow() int { return len(b.lines) - 1 }

func (b *buffer) clone() [][]rune {
	cp := make([][]rune, len(b.lines))
	for i, l := range b.lines {
		cp[i] = append([]rune(nil), l...)
	}
	return cp
}

// offset is p's byte offset in String().
func (b *buffer) offset(p pos) int {
	n := 0
	for i := 0; i < p.row; i++ {
		n += len(string(b.lines[i])) + 1
	}
	l := b.lines[p.row]
	return n + len(string(l[:min(p.col, len(l))]))
}

// text returns what a span covers. Linewise text ends with a newline, as in
// a vim register.
func (b *buffer) text(s span) string {
	if s.linewise {
		var sb strings.Builder
		for r := s.from.row; r <= s.to.row; r++ {
			sb.WriteString(string(b.lines[r]))
			sb.WriteByte('\n')
		}
		return sb.String()
	}
	if s.from.row == s.to.row {
		return string(b.lines[s.from.row][s.from.col:s.to.col])
	}
	var sb strings.Builder
	sb.WriteString(string(b.lines[s.from.row][s.from.col:]))
	for r := s.from.row + 1; r < s.to.row; r++ {
		sb.WriteByte('\n')
		sb.WriteString(string(b.lines[r]))
	}
	sb.WriteByte('\n')
	sb.WriteString(string(b.lines[s.to.row][:s.to.col]))
	return sb.String()
}

// remove deletes a span. Removing every line leaves one empty line.
func (b *buffer) remove(s span) {
	if s.linewise {
		b.lines = append(b.lines[:s.from.row], b.lines[s.to.row+1:]...)
		if len(b.lines) == 0 {
			b.lines = [][]rune{{}}
		}
		return
	}
	head := b.lines[s.from.row][:s.from.col:s.from.col]
	merged := append(head, b.lines[s.to.row][s.to.col:]...)
	b.lines = append(append(b.lines[:s.from.row], merged), b.lines[s.to.row+1:]...)
}

// insert puts text at p and returns the position just after it.
func (b *buffer) insert(p pos, text string) pos {
	parts := strings.Split(text, "\n")
	line := b.lines[p.row]
	col := min(p.col, len(line))
	head, tail := string(line[:col]), string(line[col:])

	if len(parts) == 1 {
		b.lines[p.row] = []rune(head + text + tail)
		return pos{p.row, col + len([]rune(text))}
	}
	added := make([][]rune, len(parts))
	added[0] = []rune(head + parts[0])
	for i := 1; i < len(parts)-1; i++ {
		added[i] = []rune(parts[i])
	}
	last := parts[len(parts)-1]
	added[len(parts)-1] = []rune(last + tail)

	rest := append([][]rune{}, b.lines[p.row+1:]...)
	b.lines = append(append(b.lines[:p.row], added...), rest...)
	return pos{p.row + len(parts) - 1, len([]rune(last))}
}

// insertLines puts whole lines before row (row may be len(lines) to append).
func (b *buffer) insertLines(row int, lines []string) {
	added := make([][]rune, len(lines))
	for i, l := range lines {
		added[i] = []rune(l)
	}
	rest := append([][]rune{}, b.lines[row:]...)
	b.lines = append(append(b.lines[:row], added...), rest...)
}

// flat views the buffer as one rune slice with '\n' between lines, so word
// motions and text objects can cross lines.
func (b *buffer) flat() []rune {
	var out []rune
	for i, l := range b.lines {
		if i > 0 {
			out = append(out, '\n')
		}
		out = append(out, l...)
	}
	return out
}

// posAt is the position of byte offset off in String(), clamped to the end.
func (b *buffer) posAt(off int) pos {
	for r, l := range b.lines {
		n := len(string(l))
		if off <= n {
			col := len([]rune(string(l)[:max(off, 0)]))
			return pos{r, col}
		}
		off -= n + 1
	}
	last := b.lastRow()
	return pos{last, b.lineLen(last)}
}

func (b *buffer) toFlat(p pos) int {
	n := 0
	for i := 0; i < p.row; i++ {
		n += len(b.lines[i]) + 1
	}
	return n + p.col
}

func (b *buffer) fromFlat(i int) pos {
	for r, l := range b.lines {
		if i <= len(l) {
			return pos{r, i}
		}
		i -= len(l) + 1
	}
	last := b.lastRow()
	return pos{last, b.lineLen(last)}
}
