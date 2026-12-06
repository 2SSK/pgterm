package tui

import (
	"unicode"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// updateInput is textinput's Update with shell-style word deletion. The
// library breaks words only at spaces, so alt+backspace in a URL or a path
// (no spaces) took the whole line. Here, as in readline, a word is letters,
// digits and _: alt+backspace (ctrl+w) skips the separators before the
// cursor and deletes the word before them; alt+d does the same forwards.
// It works on hidden passwords too: the user typed them.
func updateInput(ti *textinput.Model, msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch {
		case key.Matches(k, ti.KeyMap.DeleteWordBackward):
			deleteWord(ti, -1)
			return nil
		case key.Matches(k, ti.KeyMap.DeleteWordForward):
			deleteWord(ti, 1)
			return nil
		}
	}
	var cmd tea.Cmd
	*ti, cmd = ti.Update(msg)
	return cmd
}

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// deleteWord deletes from the cursor to the word boundary in direction d.
func deleteWord(ti *textinput.Model, d int) {
	v := []rune(ti.Value())
	pos := ti.Position()
	if d < 0 {
		end := pos
		for pos > 0 && !isWord(v[pos-1]) {
			pos--
		}
		for pos > 0 && isWord(v[pos-1]) {
			pos--
		}
		ti.SetValue(string(v[:pos]) + string(v[end:]))
		ti.SetCursor(pos)
		return
	}
	end := pos
	for end < len(v) && !isWord(v[end]) {
		end++
	}
	for end < len(v) && isWord(v[end]) {
		end++
	}
	ti.SetValue(string(v[:pos]) + string(v[end:]))
	ti.SetCursor(pos)
}
