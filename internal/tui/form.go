package tui

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/2SSK/pgterm/internal/connect"
)

// The connection form's inputs, in order.
const (
	fName = iota
	fHost
	fPort
	fUser
	fPassword
	fDatabase
	fSSLMode // the SSL section
	fSSLRoot
	fSSLCert
	fSSLKey
	fSSHHost // the SSH tunnel section
	fSSHPort
	fSSHUser
	fSSHKey
	numFields
)

var fieldLabels = [numFields]string{
	"name", "host", "port", "user", "password", "database",
	"mode", "root cert", "client cert", "client key",
	"host", "port", "user", "key",
}

var fieldHints = [numFields]string{
	"letters, digits, - and _", "localhost, or paste a postgres:// URL", "5432", "", "saved to the system keyring", "same as user",
	"prefer · disable require verify-ca verify-full", "CA file, for verify-ca and verify-full", "file, when the server asks for one", "file",
	"bastion.example.com", "22", "", "~/.ssh/id_ed25519 · empty: the ssh-agent",
}

// sslParams are the URL parameters behind the SSL fields.
var sslParams = map[int]string{fSSLMode: "sslmode", fSSLRoot: "sslrootcert", fSSLCert: "sslcert", fSSLKey: "sslkey"}

var sslModes = []string{"disable", "allow", "prefer", "require", "verify-ca", "verify-full"}

// A form section folds its fields under one line, opened with ⏎.
type section struct {
	title  string
	fields []int
}

var sections = []section{
	{"SSL", []int{fSSLMode, fSSLRoot, fSSLCert, fSSLKey}},
	{"SSH tunnel", []int{fSSHHost, fSSHPort, fSSHUser, fSSHKey}},
}

// formRow is a line of the form: an input, a section's heading, or the
// read-only switch.
type formRow struct {
	field   int // an input, or rowHeading, rowReadOnly
	section int
}

const (
	rowHeading  = -1
	rowReadOnly = -2
)

// connForm adds or edits a named connection. Host, port, user, database and
// the SSL fields make the URL in config.toml; the SSH fields its ssh table;
// the password goes to the keyring. Pasting a postgres:// URL into host
// fills the fields.
type connForm struct {
	old      string     // "" when adding
	params   url.Values // the URL's other options, kept as they were
	fields   []textinput.Model
	open     []bool // per section
	focus    int    // index into rows()
	reveal   bool   // the password is shown (ctrl+r)
	readOnly bool   // :rw is refused for this connection
	saved    string // the password in the keyring when the form opened
	note     string
	err      string
}

func (m *Model) openForm(old string, c ConnectionInfo) tea.Cmd {
	if m.connStore == nil {
		m.win.err = "Editing connections is not available."
		return nil
	}
	f := &connForm{old: old, params: url.Values{}, open: make([]bool, len(sections)), readOnly: c.ReadOnly}
	var values [numFields]string
	values[fName] = c.Name
	if c.URL != "" {
		p, err := connect.SplitURL(c.URL)
		if err != nil {
			m.win.err = old + " is a key=value string: edit it in config.toml."
			return nil
		}
		values[fHost], values[fPort], values[fUser], values[fDatabase] = p.Host, p.Port, p.User, p.Database
		f.params = p.Params
	}
	for i, name := range sslParams {
		values[i] = f.params.Get(name)
		f.params.Del(name)
	}
	if s := c.SSH; s != nil {
		values[fSSHHost], values[fSSHUser], values[fSSHKey] = s.Host, s.User, s.Key
		if s.Port != 0 {
			values[fSSHPort] = strconv.Itoa(s.Port)
		}
	}
	for i := range numFields {
		ti := textinput.New()
		ti.Prompt = ""
		ti.Placeholder = fieldHints[i]
		ti.SetVirtualCursor(false)
		ti.SetValue(values[i])
		if i == fPassword {
			ti.EchoCharacter = '•'
			ti.EchoMode = textinput.EchoPassword
			if old != "" {
				ti.Placeholder = "reading the keyring…"
			}
		}
		f.fields = append(f.fields, ti)
	}
	for s, sec := range sections {
		for _, i := range sec.fields {
			f.open[s] = f.open[s] || values[i] != ""
		}
	}
	m.win.form = f
	focus := f.fields[fName].Focus()
	if old == "" {
		return focus
	}
	store := m.connStore
	return tea.Batch(focus, func() tea.Msg {
		p, err := store.Password(old)
		return passwordLoadedMsg{name: old, password: p, err: err}
	})
}

// passwordLoadedMsg brings the saved password into the edit form, hidden,
// so ctrl+r can show it.
type passwordLoadedMsg struct {
	name, password string
	err            error
}

func (m *Model) passwordLoaded(msg passwordLoadedMsg) {
	f := m.win.form
	if f == nil || f.old != msg.name {
		return // the form was closed meanwhile
	}
	pw := &f.fields[fPassword]
	switch {
	case msg.err != nil:
		pw.Placeholder = "the keyring could not be read; type to replace"
		f.note = msg.err.Error()
	case msg.password == "":
		pw.Placeholder = "none saved · type one to save it to the keyring"
	case pw.Value() == "": // not typed over while loading
		f.saved = msg.password
		pw.SetValue(msg.password)
		pw.CursorEnd()
	}
}

// rows are the visible lines: the main fields, each section's heading and,
// when open, its fields.
func (f *connForm) rows() []formRow {
	var out []formRow
	for i := range fSSLMode {
		out = append(out, formRow{field: i})
	}
	out = append(out, formRow{field: rowReadOnly})
	for s, sec := range sections {
		out = append(out, formRow{field: rowHeading, section: s})
		if f.open[s] {
			for _, i := range sec.fields {
				out = append(out, formRow{field: i, section: s})
			}
		}
	}
	return out
}

func (f *connForm) current() formRow { return f.rows()[f.focus] }

func (m *Model) formKey(k tea.KeyPressMsg) tea.Cmd {
	f := m.win.form
	switch k.String() {
	case "esc":
		m.win.form = nil
		return nil
	case "tab", "down":
		return f.move(1)
	case "shift+tab", "up":
		return f.move(-1)
	case "ctrl+s":
		return m.saveConnection()
	case "ctrl+r":
		f.reveal = !f.reveal
		f.fields[fPassword].EchoMode = textinput.EchoPassword
		if f.reveal {
			f.fields[fPassword].EchoMode = textinput.EchoNormal
		}
		return nil
	case "enter", "space":
		switch r := f.current(); {
		case r.field == rowReadOnly:
			f.readOnly = !f.readOnly
			return nil
		case r.field == rowHeading:
			f.open[r.section] = !f.open[r.section]
			return nil
		case k.String() == "enter":
			return m.saveConnection()
		}
	}
	if f.current().field < 0 {
		return nil // a heading or the switch takes no text
	}
	return f.edit(k)
}

// formPaste puts pasted text in the focused field.
func (m *Model) formPaste(msg tea.PasteMsg) tea.Cmd {
	if m.win.form.current().field < 0 {
		return nil
	}
	return m.win.form.edit(msg)
}

// move focuses the next or previous row.
func (f *connForm) move(d int) tea.Cmd {
	f.expandURL()
	if i := f.current().field; i >= 0 {
		f.fields[i].Blur()
	}
	n := len(f.rows())
	f.focus = (f.focus + d + n) % n
	if i := f.current().field; i >= 0 {
		return f.fields[i].Focus()
	}
	return nil
}

func (f *connForm) edit(msg tea.Msg) tea.Cmd {
	i := f.current().field
	// A hidden input deletes to the line's start on alt+backspace, so as
	// not to reveal where words break; here the user typed it, so a word
	// goes, as in every other field.
	if k, ok := msg.(tea.KeyPressMsg); ok && i == fPassword && !f.reveal && (k.String() == "alt+backspace" || k.String() == "ctrl+w") {
		f.fields[i].EchoMode = textinput.EchoNormal
		defer func() { f.fields[i].EchoMode = textinput.EchoPassword }()
	}
	var cmd tea.Cmd
	f.fields[i], cmd = f.fields[i].Update(msg)
	f.err, f.note = "", ""
	if _, pasted := msg.(tea.PasteMsg); pasted {
		f.expandURL()
	}
	return cmd
}

// expandURL fills the fields when host holds a URL: on paste, when leaving
// the field, and on save, so a URL typed by hand is not split halfway.
func (f *connForm) expandURL() {
	u := f.value(fHost)
	if !connect.IsURL(u) {
		return
	}
	p, err := connect.SplitURL(u)
	if err != nil {
		f.err = err.Error()
		return
	}
	set := func(i int, v string) {
		f.fields[i].SetValue(v)
		f.fields[i].CursorEnd()
	}
	set(fHost, p.Host)
	set(fPort, p.Port)
	set(fUser, p.User)
	set(fDatabase, p.Database)
	if p.Password != "" {
		set(fPassword, p.Password)
	}
	for i, name := range sslParams {
		set(i, p.Params.Get(name))
		p.Params.Del(name)
		f.open[0] = f.open[0] || f.value(i) != ""
	}
	f.params = p.Params
	f.note = "Filled from the URL."
	if p.Password != "" {
		f.note += " Its password will go to the keyring."
	}
}

func (f *connForm) value(i int) string { return strings.TrimSpace(f.fields[i].Value()) }

// connection reads the form into a connection, or says what is missing.
func (f *connForm) connection() (ConnectionInfo, error) {
	params := url.Values{}
	for k, v := range f.params {
		params[k] = v
	}
	for i, name := range sslParams {
		if v := f.value(i); v != "" {
			params.Set(name, v)
		}
	}
	parts := connect.Parts{Host: f.value(fHost), Port: f.value(fPort), User: f.value(fUser), Database: f.value(fDatabase), Params: params}
	c := ConnectionInfo{Name: f.value(fName), URL: parts.URL(), ReadOnly: f.readOnly}
	switch mode := f.value(fSSLMode); {
	case c.Name == "":
		return c, fmt.Errorf("a name is needed")
	case parts.Host == "":
		return c, fmt.Errorf("a host is needed")
	case parts.Port != "" && !isPort(parts.Port):
		return c, fmt.Errorf("port %q is not a port", parts.Port)
	case mode != "" && !slices.Contains(sslModes, mode):
		return c, fmt.Errorf("SSL mode %q: use one of %s", mode, strings.Join(sslModes, ", "))
	}
	if f.value(fSSHHost) == "" {
		return c, nil
	}
	s := &SSHInfo{Host: f.value(fSSHHost), User: f.value(fSSHUser), Key: f.value(fSSHKey)}
	if p := f.value(fSSHPort); p != "" {
		if !isPort(p) {
			return c, fmt.Errorf("SSH port %q is not a port", p)
		}
		s.Port, _ = strconv.Atoi(p)
	}
	if s.User == "" {
		return c, fmt.Errorf("the SSH tunnel needs a user")
	}
	c.SSH = s
	return c, nil
}

func isPort(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n > 0 && n < 65536
}

func (m *Model) saveConnection() tea.Cmd {
	f := m.win.form
	f.expandURL()
	if f.err != "" {
		return nil
	}
	c, err := f.connection()
	if err != nil {
		f.err = strings.ToUpper(err.Error()[:1]) + err.Error()[1:] + "."
		return nil
	}
	if f.old != "" && f.old == m.connName && c.Name != f.old {
		f.err = "You are connected to " + f.old + ": rename it while connected to another."
		return nil
	}
	var password *string // nil: as it was
	note := "Saved " + c.Name + " to config.toml"
	if v := f.fields[fPassword].Value(); v != f.saved {
		password = &v
		if v == "" {
			note += ", its password removed from the keyring"
		} else {
			note += ", its password to the keyring"
		}
	}
	note += "."
	store, old, current := m.connStore, f.old, m.connName
	return func() tea.Msg {
		conns, err := store.Save(old, c, password)
		if old != "" && old == current {
			note += " Changes apply the next time you connect."
		}
		return connsChangedMsg{conns: conns, selectName: c.Name, note: note, err: err}
	}
}

// sectionSummary is shown beside a section's heading.
func (f *connForm) sectionSummary(s int) string {
	if s == 0 {
		if m := f.value(fSSLMode); m != "" {
			return m
		}
		return "prefer (default)"
	}
	if h := f.value(fSSHHost); h != "" {
		return f.value(fSSHUser) + "@" + h
	}
	return "off"
}

func (m Model) formBox(f *connForm) (box string, cx, cy int) {
	w, h := pickerSize(m.width, m.height)
	iw := w - 4
	title := "New connection"
	if f.old != "" {
		title = "Edit " + f.old
	}
	const labelW = 14
	lines := []string{""}
	cursorLine := -1
	for n, r := range f.rows() {
		focused := n == f.focus
		if r.field == rowReadOnly {
			label := fit("read-only", labelW, false)
			box := "[ ] :rw and space w allowed"
			if f.readOnly {
				box = "[x] :rw and space w refused, for production"
			}
			if focused {
				label, box = m.st.header.Render(label), m.st.header.Render(box)
			} else {
				label, box = m.st.dim.Render(label), m.st.dim.Render(box)
			}
			lines = append(lines, "", label+" "+box)
			continue
		}
		if r.field == rowHeading {
			lines = append(lines, "")
			arrow := "▸ "
			if f.open[r.section] {
				arrow = "▾ "
			}
			head := fit(arrow+sections[r.section].title, labelW, false)
			if focused {
				head = m.st.header.Render(head)
			} else {
				head = m.st.groupHead.Render(head)
			}
			lines = append(lines, head+" "+m.st.dim.Render(f.sectionSummary(r.section)))
			continue
		}
		indent := ""
		if r.field >= fSSLMode {
			indent = "  "
		}
		label := fit(indent+fieldLabels[r.field], labelW, false)
		if focused {
			label = m.st.header.Render(label)
			cursorLine = len(lines)
		} else {
			label = m.st.dim.Render(label)
		}
		ti := f.fields[r.field]
		ti.SetWidth(max(iw-labelW-2, 10)) // one column for the cursor at the end
		lines = append(lines, label+" "+ti.View())
	}
	lines = append(lines, "",
		m.st.dim.Render("Paste a postgres:// URL into host to fill everything."),
		m.st.dim.Render("The password goes to the system keyring, never to config.toml."))
	if len(f.params) > 0 {
		lines = append(lines, m.st.dim.Render("Kept from the URL: "+f.params.Encode()))
	}
	switch {
	case f.err != "":
		lines = append(lines, "", m.st.err.Render(f.err))
	case f.note != "":
		lines = append(lines, "", f.note)
	}
	hint := "tab next · ⏎ save · esc back"
	switch {
	case f.current().field == fPassword && f.reveal:
		hint = "ctrl+r hide password · tab next · ⏎ save · esc back"
	case f.current().field == fPassword:
		hint = "ctrl+r show password · tab next · ⏎ save · esc back"
	case f.current().field == rowReadOnly:
		hint = "space toggle · tab next · ctrl+s save · esc back"
	case f.current().field == rowHeading:
		hint = "⏎ open/close · tab next · ctrl+s save · esc back"
	}
	box = m.st.frame(w, h, m.st.header.Render(title), "", m.st.dim.Render(hint), "", lines)
	if cursorLine < 0 {
		return box, -1, 0
	}
	cx, cy = 2+labelW+1, 1+cursorLine
	if c := f.fields[f.current().field].Cursor(); c != nil {
		cx += c.X
	}
	return box, cx, cy
}
