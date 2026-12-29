package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// TestNewScript: :script name picks a template, writes name.sh (and its
// .sql for every-database) and opens the script in a tab linked to it.
func TestNewScript(t *testing.T) {
	m, _ := scriptModel(t)
	m, _ = ex(t, m, "script fix hub")
	if !m.tplwin.open {
		t.Fatalf("the template picker opens: %q", m.message)
	}
	box := ansi.Strip(m.listBox(m.tplwin, ""))
	for _, want := range []string{"every-database", "dump", "empty"} {
		if !strings.Contains(box, want) {
			t.Errorf("picker lacks %s:\n%s", want, box)
		}
	}
	m, _ = update(t, m, enter) // every-database is first
	sh := filepath.Join(m.scripts, "fix-hub.sh")
	if m.tab().script != sh || m.tab().name != "fix-hub.sh" {
		t.Fatalf("tab linked to %q named %q", m.tab().script, m.tab().name)
	}
	if !strings.Contains(m.tab().ed.Value(), `sql="${BASH_SOURCE[0]%.sh}.sql"`) {
		t.Error("the tab holds the template")
	}
	if _, err := os.Stat(filepath.Join(m.scripts, "fix-hub.sql")); err != nil {
		t.Errorf("its SQL file: %v", err)
	}
	if info, err := os.Stat(sh); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("script file: %v %v", info, err)
	}
	m, _ = ex(t, m, "script fix hub")
	m, _ = update(t, m, enter)
	if !strings.Contains(m.message, "exists") {
		t.Errorf("a script is never replaced: %q", m.message)
	}
}

// TestScriptTab: saving checks the script with bash -n; ⏎ saves and runs
// it; in WRITE it asks first.
func TestScriptTab(t *testing.T) {
	m, _ := scriptModel(t)
	path := filepath.Join(m.scripts, "hello.sh")
	if err := os.WriteFile(path, []byte("echo old\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	m.editScript(path)
	m.tab().ed.SetValue("if true; then\necho broken\n")
	m, cmd := update(t, m, char(' '), char('w'))
	m = apply(t, m, cmd)
	if !strings.Contains(m.message, "line") || !strings.Contains(m.message, "Saved") {
		t.Errorf("a broken script saves, and says where: %q", m.message)
	}
	m.tab().ed.SetValue("echo \"hi from $PGTERM_MODE\"\n")
	m, cmd = update(t, m, char(' '), char('w'))
	m = apply(t, m, cmd)
	if !strings.Contains(m.message, "syntax ok") {
		t.Errorf("message = %q", m.message)
	}

	m, cmd = update(t, m, enter)
	m = pump(t, m, cmd, scriptDone)
	if out := ansi.Strip(m.output(80, 20)); !strings.Contains(out, "hi from READ") || !strings.Contains(out, "hello.sh") {
		t.Errorf("output:\n%s", out)
	}

	m.write = true
	m.script = nil
	m, cmd = update(t, m, enter)
	if cmd != nil || !strings.Contains(m.message, "y/n") {
		t.Fatalf("WRITE asks first: %q", m.message)
	}
	m, cmd = update(t, m, char('n'))
	if cmd != nil || m.script != nil {
		t.Fatal("n runs nothing")
	}
	m, _ = update(t, m, enter)
	m, cmd = update(t, m, char('y'))
	m = pump(t, m, cmd, scriptDone)
	if out := ansi.Strip(m.output(80, 20)); !strings.Contains(out, "hi from WRITE") {
		t.Errorf("output:\n%s", out)
	}
	if ws := m.Workspace(); ws.Tabs[m.cur].Script != path {
		t.Errorf("the link is kept with the tabs: %+v", ws.Tabs[m.cur])
	}
}

// TestScriptsWindow: space s lists the scripts and their SQL; ⏎ runs a
// script and opens a .sql; ctrl+x deletes after y.
func TestScriptsWindow(t *testing.T) {
	m, _ := scriptModel(t)
	for name, body := range map[string]string{"a.sh": "echo ran-a\n", "a.sql": "select 1;\n"} {
		if err := os.WriteFile(filepath.Join(m.scripts, name), []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	m, _ = update(t, m, char(' '), char('s'))
	if !m.swin.open {
		t.Fatal("space s opens the scripts window")
	}
	m = typeKeys(t, m, "a.sql")
	m, _ = update(t, m, enter)
	if m.swin.open || m.tab().script != filepath.Join(m.scripts, "a.sql") || m.tab().ed.Value() != "select 1;\n" {
		t.Fatalf("⏎ on a .sql opens it: %q", m.tab().script)
	}

	m, _ = update(t, m, char(' '), char('s'))
	m = typeKeys(t, m, "a.sh")
	m, cmd := update(t, m, enter)
	m = pump(t, m, cmd, scriptDone)
	if out := ansi.Strip(m.output(80, 20)); !strings.Contains(out, "ran-a") {
		t.Errorf("⏎ on a .sh runs it:\n%s", out)
	}

	m, _ = update(t, m, char(' '), char('s'))
	m = typeKeys(t, m, "a.sh")
	m, _ = update(t, m, tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl}, char('y'))
	if _, err := os.Stat(filepath.Join(m.scripts, "a.sh")); !os.IsNotExist(err) {
		t.Errorf("ctrl+x then y deletes: %v", err)
	}
}

// TestScriptTabLooksLikeBash: a .sh tab is coloured as bash, has no
// statement highlight or SQL completion, and gc comments with #; also once
// the tabs are restored.
func TestScriptTabLooksLikeBash(t *testing.T) {
	m, _ := scriptModel(t)
	path := filepath.Join(m.scripts, "x.sh")
	if err := os.WriteFile(path, []byte("# note\necho select\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	check := func(t *testing.T, m Model) {
		t.Helper()
		m.layout()
		if h := m.highlight(); h.On || h.DimOthers {
			t.Errorf("statement highlight in a script: %+v", h)
		}
		if tk := m.tab().tokens; len(tk) == 0 || tk[0].Start != 0 || tk[0].End != len("# note") {
			t.Errorf("tokens = %+v", tk)
		}
		m.tab().ed.SetValue("# note\necho select\n") // tabs share their backing array between copies
		m, _ = update(t, m, char('g'), char('g'), char('j'), char('g'), char('c'), char('c'))
		if v := m.tab().ed.Value(); !strings.Contains(v, "# echo select") {
			t.Errorf("gcc: %q", v)
		}
	}
	m.editScript(path)
	check(t, m)

	r := New(&fakeDB{}, Options{Workspace: m.Workspace(), Scripts: m.scripts, Switch: &fakeSwitcher{}})
	r, _ = updateNoT(r, tea.WindowSizeMsg{Width: 80, Height: 30})
	check(t, r)

	m.tab().ed.SetValue("")
	m = typeKeys(t, m, "isel")
	if m.comp != nil {
		t.Error("SQL completion in a script")
	}
}
