package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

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
