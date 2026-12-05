package tui

import (
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// passwordPrompt asks for the password the server refused when switching
// to a database or connection, then tries again with it. A password for a
// named connection can be saved to the keyring.
type passwordPrompt struct {
	target string // the database or connection being opened
	conn   bool   // a named connection
	saveAs string // the connection the password belongs to; "" cannot save
	input  textinput.Model
	onSave bool // focus is on "save to the keyring"
	save   bool
	reveal bool
	retry  bool // shown again after a typed password was refused
}

// noteMsg replaces the message line.
type noteMsg struct{ text string }

func (m *Model) askPassword(target string, conn, retry bool) tea.Cmd {
	ti := textinput.New()
	ti.Prompt = ""
	ti.EchoMode = textinput.EchoPassword
	ti.EchoCharacter = '•'
	ti.SetVirtualCursor(false)
	saveAs := m.connName
	if conn {
		saveAs = target
	}
	m.ask = &passwordPrompt{target: target, conn: conn, saveAs: saveAs, input: ti, save: saveAs != "", retry: retry}
	return m.ask.input.Focus()
}

func (m *Model) askKey(k tea.KeyPressMsg) tea.Cmd {
	a := m.ask
	if m.running {
		return nil // connecting with the typed password
	}
	switch k.String() {
	case "esc", "ctrl+c":
		m.ask = nil
		m.message = "Not switched."
		return nil
	case "enter":
		if a.input.Value() == "" {
			return nil
		}
		if a.conn {
			return m.switchConnection(a.target, a.input.Value())
		}
		return m.switchDatabase(a.target, a.input.Value())
	case "ctrl+r":
		a.reveal = !a.reveal
		a.input.EchoMode = textinput.EchoPassword
		if a.reveal {
			a.input.EchoMode = textinput.EchoNormal
		}
		return nil
	case "tab", "shift+tab", "up", "down":
		if a.saveAs == "" {
			return nil
		}
		a.onSave = !a.onSave
		if a.onSave {
			a.input.Blur()
			return nil
		}
		return a.input.Focus()
	case "space":
		if a.onSave {
			a.save = !a.save
			return nil
		}
	}
	if a.onSave {
		return nil
	}
	// Hidden input deletes to the start on alt+backspace; a word goes here,
	// as in the connection form.
	if !a.reveal && (k.String() == "alt+backspace" || k.String() == "ctrl+w") {
		a.input.EchoMode = textinput.EchoNormal
		defer func() { a.input.EchoMode = textinput.EchoPassword }()
	}
	var cmd tea.Cmd
	a.input, cmd = a.input.Update(k)
	return cmd
}

func (m *Model) askPaste(msg tea.PasteMsg) tea.Cmd {
	if m.ask.onSave {
		return nil
	}
	var cmd tea.Cmd
	m.ask.input, cmd = m.ask.input.Update(msg)
	return cmd
}

// askBox draws the small password window and where its cursor goes.
func (m Model) askBox() (box string, cx, cy int) {
	a := m.ask
	w := min(64, m.width)
	const labelW = 10
	title := "Password for " + a.target
	lines := []string{""}
	if a.retry {
		lines = append(lines, m.st.err.Render("The server refused that password."), "")
	} else {
		lines = append(lines, m.st.dim.Render("The server wants a password for "+a.target+"."), "")
	}
	inputLine := len(lines)
	label := m.st.header.Render(fit("password", labelW, false))
	if a.onSave {
		label = m.st.dim.Render(fit("password", labelW, false))
	}
	in := a.input
	in.SetWidth(max(w-4-labelW-2, 10))
	lines = append(lines, label+" "+in.View())
	if a.saveAs != "" {
		box := "[ ]"
		if a.save {
			box = "[x]"
		}
		text := box + " save it to the keyring for " + a.saveAs
		if a.onSave {
			text = m.st.header.Render(text)
		} else {
			text = m.st.dim.Render(text)
		}
		lines = append(lines, "", fit("", labelW, false)+" "+text)
	}
	if m.running {
		lines = append(lines, "", m.st.dim.Render("Connecting…"))
	}
	hint := "⏎ connect · ctrl+r show · esc cancel"
	if a.saveAs != "" {
		hint = "⏎ connect · ctrl+r show · tab save option · esc cancel"
	}
	if a.onSave {
		hint = "space toggle · tab password · ⏎ connect · esc cancel"
	}
	h := len(lines) + 3
	box = m.st.frame(w, h, m.st.header.Render(title), "", m.st.dim.Render(hint), "", lines)
	if a.onSave {
		return box, -1, 0
	}
	cx, cy = 2+labelW+1, 1+inputLine
	if c := a.input.Cursor(); c != nil {
		cx += c.X
	}
	return box, cx, cy
}
