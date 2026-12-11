package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/2SSK/pgterm/internal/config"
	"github.com/2SSK/pgterm/internal/tui"
	"github.com/2SSK/pgterm/templates"
)

// stdout runs pgterm with args and returns what it printed.
func stdout(t *testing.T, args ...string) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	runErr := run(args)
	os.Stdout = old
	_ = w.Close()
	out, _ := io.ReadAll(r)
	if runErr != nil {
		t.Fatalf("%v: %v", args, runErr)
	}
	return string(out)
}

func TestPrintFlags(t *testing.T) {
	if got := stdout(t, "--version"); got != "pgterm dev\n" {
		t.Errorf("--version: %q", got)
	}
	if got := stdout(t, "--default-config"); !bytes.Equal([]byte(got), templates.Config) {
		t.Error("--default-config prints the first-run template")
	}
	if got := stdout(t, "--example-config"); !bytes.Equal([]byte(got), templates.ConfigExample) {
		t.Error("--example-config prints the example")
	}
	if got := stdout(t, "--help"); !strings.Contains(got, "--version") {
		t.Errorf("--help: %q", got)
	}
}

// TestFollowTheme: each signal reads colors_file again and sends the new
// theme; a file that breaks keeps the colours on screen.
func TestFollowTheme(t *testing.T) {
	colors := filepath.Join(t.TempDir(), "colors.toml")
	cfg := config.Default()
	cfg.Main.ColorsFile = colors
	signals := make(chan os.Signal)
	sent := make(chan tea.Msg, 4)
	done := make(chan struct{})
	go func() { followTheme(cfg, signals, func(m tea.Msg) { sent <- m }); close(done) }()

	if err := os.WriteFile(colors, []byte("[colors]\nkeyword = \"#112233\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	signals <- syscall.SIGUSR1
	msg, ok := (<-sent).(tui.ThemeMsg)
	if !ok || msg.Theme.Keyword != lipgloss.Color("#112233") {
		t.Fatalf("sent %#v, want a ThemeMsg with the file's keyword", msg)
	}

	if err := os.WriteFile(colors, []byte("[colors]\nkeyword = \"red\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	signals <- syscall.SIGUSR1
	close(signals)
	<-done
	if len(sent) != 0 {
		t.Errorf("a broken colors_file sent %v; the screen should keep its colours", <-sent)
	}
}
