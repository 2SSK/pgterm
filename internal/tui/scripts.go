package tui

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/2SSK/pgterm/internal/library"
	"github.com/2SSK/pgterm/templates"
)

// Scripts are .sh files in the scripts folder, with the .sql files they
// run, edited in tabs linked to their file as runbooks are. ⏎ in a script
// tab saves and runs it in the output pane (runScript).

// scriptTemplates are the templates :script offers, first the default.
var scriptTemplates = []pickItem{
	{id: "every-database", label: "every-database", note: "one SQL file in many databases", detail: "A LIKE pattern or a list file; mode try (roll back) or apply (commit, after a typed yes); OK/SKIPPED/ERROR per database in the summary. Writes name.sh and name.sql."},
	{id: "dump", label: "dump", note: "pg_dump each database", detail: "pg_dump -Fc of each database into dumps/<time>/, before a risky change."},
	{id: "empty", label: "empty", note: "a blank script", detail: "The variables pgterm sets, and one psql line."},
}

func newScriptsWindow() listWindow {
	p := newPicker("⏎ run a script, open a .sql · ctrl+e edit · ctrl+n new · ctrl+x delete · esc close", "Scripts")
	p.details = true
	return listWindow{pick: p}
}

func newTemplatesWindow() listWindow {
	p := newPicker("⏎ create · esc cancel", "New script")
	p.details = true
	return listWindow{pick: p}
}

// scriptSavedMsg is a script tab written to its file, and checked.
type scriptSavedMsg struct {
	tab        int
	path, text string
	err        error  // not written
	check      string // bash -n's complaint; "" when the syntax is fine
	closeAfter bool
}

// openScripts lists the folder's .sh and .sql files.
func (m *Model) openScripts() tea.Cmd {
	if m.scripts == "" {
		m.message = m.st.err.Render("Scripts are not available.")
		return nil
	}
	if err := seedScripts(m.scripts); err != nil {
		m.message = m.st.err.Render(err.Error())
		return nil
	}
	entries, err := os.ReadDir(m.scripts)
	if err != nil {
		m.message = m.st.err.Render(err.Error())
		return nil
	}
	var items []pickItem
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if e.IsDir() || ext != ".sh" && ext != ".sql" {
			continue
		}
		path := filepath.Join(m.scripts, e.Name())
		note := "script: ⏎ runs it"
		if ext == ".sql" {
			note = "SQL: ⏎ opens it"
		}
		items = append(items, pickItem{id: path, label: e.Name(), note: note, detail: path})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].label < items[j].label })
	m.swin.open, m.swin.err, m.swin.deleting = true, "", ""
	return m.swin.pick.open(items)
}

func (m *Model) scriptsKey(k tea.KeyPressMsg) tea.Cmd {
	w := &m.swin
	if path := w.deleting; path != "" {
		w.deleting = ""
		if k.String() == "y" {
			m.deleteScript(path)
		}
		return nil
	}
	w.err = ""
	if cmd, used := w.pick.key(k); used {
		return cmd
	}
	it, ok := w.pick.selected()
	closeWin := func() { w.open = false; w.pick.close() }
	switch k.String() {
	case "esc", "ctrl+c":
		closeWin()
	case "enter":
		if !ok {
			return nil
		}
		closeWin()
		if strings.HasSuffix(it.id, ".sh") {
			return m.runScriptFile(it.id)
		}
		m.editScript(it.id)
	case "ctrl+e":
		if ok {
			closeWin()
			m.editScript(it.id)
		}
	case "ctrl+n":
		closeWin()
		m.cmdActive = true
		m.cmdline.SetValue("script ")
		m.cmdline.CursorEnd()
		return m.cmdline.Focus()
	case "ctrl+x":
		if ok {
			w.deleting = it.id
		}
	}
	return nil
}

// newScript is :script name: it asks which template, then writes the
// files and opens the script.
func (m *Model) newScript(name string) tea.Cmd {
	slug := library.Slug(name)
	switch {
	case m.scripts == "":
		m.message = m.st.err.Render("Scripts are not available.")
		return nil
	case slug == "":
		m.message = m.st.err.Render(":script needs a name with letters or digits")
		return nil
	}
	m.tplName = slug
	m.tplwin.open, m.tplwin.err = true, ""
	m.tplwin.pick.titles = []string{"New script " + slug + ".sh"}
	return m.tplwin.pick.open(scriptTemplates)
}

func (m *Model) templatesKey(k tea.KeyPressMsg) tea.Cmd {
	w := &m.tplwin
	if cmd, used := w.pick.key(k); used {
		return cmd
	}
	switch k.String() {
	case "esc", "ctrl+c":
		w.open = false
		w.pick.close()
	case "enter":
		it, ok := w.pick.selected()
		if !ok {
			return nil
		}
		w.open = false
		w.pick.close()
		if err := m.createScript(m.tplName, it.id); err != nil {
			m.message = m.st.err.Render("Not created: " + err.Error())
		}
	}
	return nil
}

// createScript writes slug.sh from a template (and slug.sql for
// every-database), never over a file, and opens it.
func (m *Model) createScript(slug, tpl string) error {
	if err := seedScripts(m.scripts); err != nil {
		return err
	}
	files := map[string]string{".sh": tpl + ".sh"}
	if tpl == "every-database" {
		files[".sql"] = tpl + ".sql"
	}
	for ext := range files {
		if p := filepath.Join(m.scripts, slug+ext); fileExists(p) {
			return fmt.Errorf("%s exists: space s, then ctrl+e edits it", p)
		}
	}
	for ext, src := range files {
		data, err := fs.ReadFile(templates.Scripts, "scripts/"+src)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(filepath.Join(m.scripts, slug+ext), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o700)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
	m.editScript(filepath.Join(m.scripts, slug+".sh"))
	m.message = "Created " + slug + ".sh · edit the settings at the top, space w saves, ⏎ runs it"
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// editScript shows a script or SQL file in a tab linked to it: the tab
// already linked, else a new one (or the current one, when empty).
func (m *Model) editScript(path string) {
	for i, t := range m.tabs {
		if t.script == path {
			m.cur, m.focus = i, paneEditor
			return
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		m.message = m.st.err.Render("Not opened: " + err.Error())
		return
	}
	name := filepath.Base(path)
	if t := m.tab(); strings.TrimSpace(t.ed.Value()) != "" || t.saved != "" || t.runbook != "" || t.script != "" {
		m.openTab(m.cur+1, name)
	}
	t := m.tab()
	t.name, t.script, t.savedSQL, t.saved, t.runbook = name, path, string(data), "", ""
	t.ed.SetValue(string(data))
	if t.bash() {
		t.ed.SetComment("#")
	}
	m.focus = paneEditor
	if strings.HasSuffix(path, ".sh") {
		m.message = "Editing " + name + " · space w saves, ⏎ runs it"
	} else {
		m.message = "Editing " + name + " · ⏎ runs the statement here; space w saves the file"
	}
}

// saveScript writes the tab to its file; a .sh is then checked with bash -n.
// A broken script still saves, as a runbook does.
func (m *Model) saveScript(closeAfter bool) tea.Cmd {
	t := m.tab()
	id, path, text := t.id, t.script, t.ed.Value()
	return func() tea.Msg {
		msg := scriptSavedMsg{tab: id, path: path, text: text, closeAfter: closeAfter}
		if msg.err = os.WriteFile(path, []byte(text), 0o700); msg.err != nil {
			return msg
		}
		if strings.HasSuffix(path, ".sh") {
			var stderr bytes.Buffer
			c := exec.Command("bash", "-n", path)
			c.Stderr = &stderr
			if err := c.Run(); err != nil {
				msg.check = strings.TrimSpace(strings.ReplaceAll(stderr.String(), path+": ", ""))
				if msg.check == "" {
					msg.check = err.Error()
				}
			}
		}
		return msg
	}
}

func (m *Model) scriptSaved(msg scriptSavedMsg) tea.Cmd {
	if msg.err != nil {
		m.message = m.st.err.Render("Not saved: " + msg.err.Error())
		return nil
	}
	if t := m.tabByID(msg.tab); t != nil {
		t.savedSQL = msg.text
	}
	name := filepath.Base(msg.path)
	switch {
	case msg.check != "":
		first, _, _ := strings.Cut(msg.check, "\n")
		m.message = m.st.warn.Render("Saved " + name + " · bash says: " + first)
	case strings.HasSuffix(msg.path, ".sh"):
		m.message = "Saved " + name + " · syntax ok · ⏎ runs it"
	default:
		m.message = "Saved " + name
	}
	if msg.closeAfter && m.tab().id == msg.tab {
		return m.closeOrQuit(false)
	}
	return nil
}

// runScriptTab is ⏎ in a script tab: save the file, then run it.
func (m *Model) runScriptTab() tea.Cmd {
	t := m.tab()
	if err := os.WriteFile(t.script, []byte(t.ed.Value()), 0o700); err != nil {
		m.message = m.st.err.Render("Not saved: " + err.Error())
		return nil
	}
	t.savedSQL = t.ed.Value()
	return m.runScriptFile(t.script)
}

// runScriptFile runs a script file; in WRITE it asks first, since pgterm
// cannot roll back what its psql commits.
func (m *Model) runScriptFile(path string) tea.Cmd {
	spec := scriptSpec{title: filepath.Base(path), name: "bash", args: []string{path}}
	if m.write {
		m.scriptAsk = &spec
		m.message = m.st.warn.Render("Run "+spec.title+" in WRITE? What its psql commits, pgterm cannot roll back, and it is not atomic across databases.") + " y/n"
		return nil
	}
	return m.runScript(spec)
}

// scriptAskKey answers the WRITE question: y runs, anything else does not.
func (m *Model) scriptAskKey(k tea.KeyPressMsg) tea.Cmd {
	spec := m.scriptAsk
	m.scriptAsk = nil
	if k.String() != "y" {
		m.message = "Not run."
		return nil
	}
	return m.runScript(*spec)
}

// deleteScript removes the file; tabs linked to it keep their text.
func (m *Model) deleteScript(path string) {
	if err := os.Remove(path); err != nil {
		m.swin.err = err.Error()
		return
	}
	for i := range m.tabs {
		if m.tabs[i].script == path {
			m.tabs[i].script, m.tabs[i].savedSQL = "", ""
		}
	}
	items := m.swin.pick.items[:0:0]
	for _, it := range m.swin.pick.items {
		if it.id != path {
			items = append(items, it)
		}
	}
	m.swin.pick.items = items
	m.swin.pick.sel = min(m.swin.pick.sel, max(len(m.swin.pick.matches())-1, 0))
	m.message = "Deleted " + filepath.Base(path) + "."
}
