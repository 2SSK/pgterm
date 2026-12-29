// Package script runs a bash tab for pgterm's output pane: through pipes,
// without a terminal or stdin, so its output can be read line by line, its
// end and exit status are known, nothing it prints can drive the screen,
// and nothing can wait for input: psql never pages, colours or prompts.
package script

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// Event is what a run printed since the last one, or its end.
type Event struct {
	Lines   []string // finished lines, escape sequences removed
	Partial string   // the unfinished last line so far: a prompt, often
	Done    bool
	Exit    int   // with Done: the exit status; -1 when a signal ended it
	Err     error // with Done: the run failed other than by its exit status
}

// Run is one script running.
type Run struct {
	cmd    *exec.Cmd
	events chan Event
}

// Start runs name with args in dir ("" is pgterm's own), with env added to
// pgterm's. Its stdout and stderr share one pipe, in the order written;
// stdin is /dev/null. It runs in a session of its own, with no terminal,
// so Interrupt and Kill reach every process it starts (psql inside a loop)
// and none of them can open /dev/tty to prompt.
func Start(name string, args, env []string, dir string) (*Run, error) {
	out, w, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("pipe: %w", err)
	}
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = w, w // stdin stays nil: /dev/null
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		_ = out.Close()
		_ = w.Close()
		return nil, err
	}
	_ = w.Close() // the children hold it; EOF comes when the last one exits
	r := &Run{cmd: cmd, events: make(chan Event, 64)}
	go r.read(out)
	return r, nil
}

// Events delivers the output as it comes, then one Event with Done.
func (r *Run) Events() <-chan Event { return r.events }

// Interrupt sends SIGINT to the run's process group, as ctrl+c in a
// terminal would.
func (r *Run) Interrupt() error { return r.signal(syscall.SIGINT) }

// Kill ends the run's process group at once.
func (r *Run) Kill() error { return r.signal(syscall.SIGKILL) }

func (r *Run) signal(sig syscall.Signal) error {
	err := syscall.Kill(-r.cmd.Process.Pid, sig)
	if errors.Is(err, syscall.ESRCH) {
		return nil // already gone
	}
	return err
}

// drain is how long output may still arrive once the script has exited:
// a background child it left can keep the pipe open for ever.
const drain = 200 * time.Millisecond

// read splits the output into lines until the script exits and its output
// is drained, then reports the exit.
func (r *Run) read(out *os.File) {
	defer close(r.events)
	waited := make(chan error, 1)
	go func() {
		err := r.cmd.Wait()
		waited <- err
		_ = out.SetReadDeadline(time.Now().Add(drain))
	}()
	var pending strings.Builder // the unfinished line, raw
	buf := make([]byte, 32*1024)
	for {
		n, err := out.Read(buf)
		if n > 0 {
			var ev Event
			text := pending.String() + string(buf[:n])
			pending.Reset()
			for {
				i := strings.IndexByte(text, '\n')
				if i < 0 {
					break
				}
				ev.Lines = append(ev.Lines, clean(text[:i]))
				text = text[i+1:]
			}
			pending.WriteString(text)
			ev.Partial = clean(text)
			r.events <- ev
		}
		if err != nil {
			break
		}
	}
	_ = out.Close()
	end := Event{Done: true}
	if last := clean(pending.String()); last != "" {
		end.Lines = []string{last}
	}
	err := <-waited
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		end.Exit = exit.ExitCode() // -1 when a signal ended it
	default:
		end.Exit, end.Err = -1, err
	}
	r.events <- end
}

// clean is a line as it would look on a terminal, without colours: what a
// \r rewrote is gone, and no escape sequence survives to reach pgterm's
// screen (a value can hold a clipboard write).
func clean(line string) string {
	line = strings.TrimSuffix(line, "\r")
	if i := strings.LastIndexByte(line, '\r'); i >= 0 {
		line = line[i+1:]
	}
	return ansi.Strip(line)
}

// Check runs bash -n on text: a syntax error is found before anything runs
// (bash runs -c text one command at a time, so a mistake on line 40 would
// come after lines 1 to 39 had run). The error names the line.
func Check(ctx context.Context, text string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "bash", "-n", "-c", text, "bash-tab").CombinedOutput()
	if err == nil {
		return nil
	}
	msg := strings.TrimSpace(string(out))
	if msg == "" {
		return fmt.Errorf("bash -n: %w", err)
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(msg, "bash-tab: "), "\n")
	return errors.New(first)
}
