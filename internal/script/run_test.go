package script

import (
	"context"
	"strings"
	"testing"
	"time"
)

// collect reads events until the run ends, or fails after a timeout.
func collect(t *testing.T, r *Run) (lines []string, partial string, end Event) {
	t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case ev := <-r.Events():
			lines = append(lines, ev.Lines...)
			partial = ev.Partial
			if ev.Done {
				return lines, partial, ev
			}
		case <-timeout:
			t.Fatal("the run did not end")
		}
	}
}

func start(t *testing.T, script string, env ...string) *Run {
	t.Helper()
	r, err := Start("/bin/sh", []string{"-c", script}, env, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestRun: stdout and stderr arrive as lines, in order, with escape
// sequences removed; \r keeps only the line's last version; the exit
// status comes at the end.
func TestRun(t *testing.T) {
	r := start(t, `echo one; echo two >&2; printf '\033[31mred\033[0m\n'; printf '\033]52;c;aGk=\007x\n'; printf '10%%\r50%%\r100%%\n'; echo "$GREETING"; exit 3`, "GREETING=hello")
	lines, _, end := collect(t, r)
	want := []string{"one", "two", "red", "x", "100%", "hello"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("lines = %q, want %q", lines, want)
	}
	if end.Exit != 3 || end.Err != nil {
		t.Errorf("exit = %d %v, want 3", end.Exit, end.Err)
	}
}

// TestRunNoTerminal: a run has no stdin and no terminal, so nothing can
// wait for input or prompt over pgterm's screen (psql asking a password).
func TestRunNoTerminal(t *testing.T) {
	r := start(t, `read -r a || echo eof; (echo x > /dev/tty) 2>/dev/null || echo notty`)
	lines, _, end := collect(t, r)
	if strings.Join(lines, "|") != "eof|notty" || end.Exit != 0 {
		t.Errorf("lines = %q exit %d", lines, end.Exit)
	}
}

// TestCheck: a syntax error is found before anything runs, with its line.
func TestCheck(t *testing.T) {
	if err := Check(context.Background(), "for db in a b; do\n  echo $db\ndone\n"); err != nil {
		t.Errorf("valid: %v", err)
	}
	err := Check(context.Background(), "echo one\nfor db in a b; do\n  echo $db\n")
	if err == nil || !strings.Contains(err.Error(), "line") {
		t.Errorf("error = %v", err)
	}
}

// TestRunInterrupt: ctrl+c reaches the whole process group, so a child
// of the script stops too; Kill ends a script that ignores it.
func TestRunInterrupt(t *testing.T) {
	r := start(t, `trap 'echo stopped; exit 130' INT; echo ready; sleep 30 & wait`)
	for ev := range r.Events() {
		if len(ev.Lines) > 0 && ev.Lines[0] == "ready" {
			break
		}
	}
	if err := r.Interrupt(); err != nil {
		t.Fatal(err)
	}
	lines, _, end := collect(t, r)
	if strings.Join(lines, "|") != "stopped" || end.Exit != 130 {
		t.Errorf("lines = %q exit %d", lines, end.Exit)
	}

	r = start(t, `trap '' INT; echo ready; sleep 30`)
	for ev := range r.Events() {
		if len(ev.Lines) > 0 {
			break
		}
	}
	_ = r.Interrupt()
	if err := r.Kill(); err != nil {
		t.Fatal(err)
	}
	if _, _, end := collect(t, r); end.Exit != -1 {
		t.Errorf("killed: exit %d, want -1", end.Exit)
	}
}

// TestRunNotFound: a program that cannot start is an error from Start.
func TestRunNotFound(t *testing.T) {
	if _, err := Start("/no/such/program", nil, nil, t.TempDir()); err == nil {
		t.Error("started")
	}
}
