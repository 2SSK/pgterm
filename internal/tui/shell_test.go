package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestShellCommand: :sh asks the switcher for the session's environment,
// read-only in READ, then hands the terminal to the shell in the scripts
// folder, which it makes with a template the first time; the shell's end
// closes what it was given.
func TestShellCommand(t *testing.T) {
	sw := &fakeSwitcher{}
	m, _ := switchModel(t, sw)
	m.scripts = filepath.Join(t.TempDir(), "scripts")

	m, cmd := ex(t, m, "sh")
	if cmd == nil {
		t.Fatalf(":sh prepares the shell: %q", m.message)
	}
	ready, ok := cmd().(shellReadyMsg)
	if !ok || !sw.shellReadOnly {
		t.Fatalf("a READ session gets a read-only shell: %#v", ready)
	}
	m, cmd = update(t, m, ready)
	if cmd == nil || m.shell == nil {
		t.Fatal("the terminal goes to the shell")
	}
	if _, err := os.Stat(filepath.Join(m.scripts, "every-database.sh")); err != nil {
		t.Errorf("the scripts folder gets its template: %v", err)
	}
	m, _ = update(t, m, shellDoneMsg{})
	if m.shell != nil || !sw.shellClosed || !strings.Contains(m.message, "Back from the shell") {
		t.Errorf("the end closes it: closed=%v %q", sw.shellClosed, m.message)
	}

	t.Run("WRITE gives a shell that writes", func(t *testing.T) {
		m, _ := switchModel(t, sw)
		m.scripts = t.TempDir()
		m.write = true
		_, cmd := ex(t, m, "sh")
		cmd()
		if sw.shellReadOnly {
			t.Error("read-only in WRITE")
		}
	})
}

// TestShellExec: the shell runs in the scripts folder with the session's
// environment, on a cleared screen under the banner.
func TestShellExec(t *testing.T) {
	c := shellExec([]string{"PGHOST=h", "PGDATABASE=app"}, "/scripts", "local · me@h/app · READ")
	env := strings.Join(c.Env, "\n")
	if c.Dir != "/scripts" || !strings.Contains(env, "PGDATABASE=app") || !strings.Contains(env, "PGTERM_SHELL=local · me@h/app · READ") {
		t.Errorf("interactive: %v %v", c.Dir, c.Env)
	}
	if !strings.Contains(strings.Join(c.Args, " "), `\033[2J`) {
		t.Errorf("the screen is not cleared: %v", c.Args)
	}
}
