package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"

	tea "charm.land/bubbletea/v2"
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

// openShell is :sh: your shell, full screen, where pgterm was started, with
// the session's connection already set: read-only while the session is
// READ. (To run commands into the output pane, use a bash tab.)
func (m *Model) openShell() tea.Cmd {
	switch {
	case m.sw == nil:
		m.message = m.st.err.Render(":sh is not available here.")
		return nil
	case m.running || m.shell != nil || m.bashRunning():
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

// shellReady hands the terminal to the shell.
func (m *Model) shellReady(msg shellReadyMsg) tea.Cmd {
	if msg.err != nil {
		m.message = m.st.err.Render("No shell: " + msg.err.Error())
		return nil
	}
	mode := "READ: every session is read-only"
	if m.write {
		mode = "WRITE: psql commits each statement unless you BEGIN"
	}
	banner := fmt.Sprintf("pgterm shell · %s · %s · exit returns to pgterm", m.label, mode)
	m.shell = &msg.shell
	m.message = ""
	return tea.ExecProcess(shellExec(msg.shell.Env, "", banner), func(err error) tea.Msg {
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

// shellExec is the process :sh runs: your $SHELL in dir ("" is pgterm's
// own), on a cleared screen under a banner, so it never looks like the
// shell before it.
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
