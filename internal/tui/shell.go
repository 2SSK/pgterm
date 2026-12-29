package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/2SSK/pgterm/templates"
)

// Shell is a shell's environment for the session: libpq's variables, so
// psql reaches the same database as pgterm. Close ends it (the tunnel's
// local port, the password file) once the shell exits.
type Shell struct {
	Env   []string
	Close func() error
}

// shellReadyMsg brings the environment, prepared off the update loop (a
// tunnel may have to be dialled).
type shellReadyMsg struct {
	shell Shell
	err   error
}

// shellDoneMsg ends :sh: the shell exited and pgterm has the terminal back.
type shellDoneMsg struct{ err error }

// openShell is :sh: your shell, full screen, with the session's
// connection already set: read-only while the session is READ. (:sh
// command runs in the output pane instead: runScript.)
func (m *Model) openShell() tea.Cmd {
	switch {
	case m.sw == nil:
		m.message = m.st.err.Render(":sh is not available here.")
		return nil
	case m.scripts == "":
		m.message = m.st.err.Render(":sh needs a scripts folder.")
		return nil
	case m.running || m.shell != nil:
		m.message = "A query is still running."
		return nil
	}
	sw, readOnly := m.sw, !m.write
	m.message = "Opening a shell…"
	return func() tea.Msg {
		sh, err := sw.Shell(context.Background(), readOnly)
		return shellReadyMsg{shell: sh, err: err}
	}
}

// shellReady hands the terminal to the shell, in the scripts folder, which
// gets its template the first time.
func (m *Model) shellReady(msg shellReadyMsg) tea.Cmd {
	if msg.err != nil {
		m.message = m.st.err.Render("No shell: " + msg.err.Error())
		return nil
	}
	if err := seedScripts(m.scripts); err != nil {
		_ = msg.shell.Close()
		m.message = m.st.err.Render("No shell: " + err.Error())
		return nil
	}
	mode := "READ: every session is read-only"
	if m.write {
		mode = "WRITE: psql commits each statement unless you BEGIN"
	}
	banner := fmt.Sprintf("pgterm shell · %s · %s · exit returns to pgterm", m.label, mode)
	m.shell = &msg.shell
	m.message = ""
	return tea.ExecProcess(shellExec(msg.shell.Env, m.scripts, banner), func(err error) tea.Msg {
		return shellDoneMsg{err: err}
	})
}

// shellDone closes what the shell was given.
func (m *Model) shellDone(msg shellDoneMsg) {
	if m.shell != nil {
		_ = m.shell.Close()
		m.shell = nil
	}
	var exit *exec.ExitError
	switch {
	case msg.err != nil && !errors.As(msg.err, &exit): // a shell's last exit status is not pgterm's business
		m.message = m.st.err.Render("The shell failed: " + msg.err.Error())
	default:
		m.message = "Back from the shell."
	}
}

// shellExec is the process :sh runs: your $SHELL, on a cleared screen
// under a banner, so it never looks like the shell before it.
func shellExec(env []string, dir, banner string) *exec.Cmd {
	user := os.Getenv("SHELL")
	if user == "" {
		user = "/bin/sh"
	}
	c := exec.Command("/bin/sh", "-c", `printf '\033[H\033[2J%s\n' "$PGTERM_SHELL"; exec "$0"`, user)
	c.Env = append(append(os.Environ(), env...), "PGTERM_SHELL="+banner)
	c.Dir = dir
	return c
}

// seedScripts makes the scripts folder, private, with the every-database
// template and its SQL, the first time.
func seedScripts(dir string) error {
	if _, err := os.Stat(dir); err == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("scripts folder: %w", err)
	}
	for _, name := range []string{"every-database.sh", "every-database.sql"} {
		data, err := templates.Scripts.ReadFile("scripts/" + name)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o700); err != nil {
			return fmt.Errorf("scripts folder: %w", err)
		}
	}
	return nil
}
