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
	cmd   string
	err   error
}

// shellDoneMsg ends :sh: the shell exited and pgterm has the terminal back.
type shellDoneMsg struct{ err error }

// openShell is :sh [command]: your shell, or one command, with the
// session's connection already set: read-only while the session is READ.
func (m *Model) openShell(command string) tea.Cmd {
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
		return shellReadyMsg{shell: sh, cmd: command, err: err}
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
	return tea.ExecProcess(shellExec(msg.cmd, msg.shell.Env, m.scripts, banner), func(err error) tea.Msg {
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

// shellExec is the process :sh runs: your $SHELL, or one command in sh that
// waits for ⏎ so its output can be read before pgterm takes the screen back.
func shellExec(command string, env []string, dir, banner string) *exec.Cmd {
	env = append(append(os.Environ(), env...), "PGTERM_SHELL="+banner)
	var c *exec.Cmd
	if command == "" {
		user := os.Getenv("SHELL")
		if user == "" {
			user = "/bin/sh"
		}
		c = exec.Command("/bin/sh", "-c", `printf '%s\n' "$PGTERM_SHELL"; exec "$0"`, user)
	} else {
		c = exec.Command("/bin/sh", "-c", command+"\n"+`s=$?; printf '\n[exit %s] ⏎ returns to pgterm ' "$s"; read -r _`)
	}
	c.Env, c.Dir = env, dir
	return c
}

// seedScripts makes the scripts folder, private, with the every-database
// template, the first time.
func seedScripts(dir string) error {
	if _, err := os.Stat(dir); err == nil {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("scripts folder: %w", err)
	}
	return os.WriteFile(filepath.Join(dir, "every-database.sh"), templates.EveryDatabase, 0o700)
}
