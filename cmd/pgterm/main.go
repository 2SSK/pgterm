// Command pgterm is a vim-native PostgreSQL TUI.
//
//	pgterm [name | url]
//
// name is a [connections.<name>] table in ~/.config/pgterm/config.toml; a
// postgres:// URL or key=value string connects directly. With neither, the
// config's default_connection (or its only connection) is used.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"

	"github.com/2SSK/pgterm/internal/config"
	"github.com/2SSK/pgterm/internal/connect"
	"github.com/2SSK/pgterm/internal/library"
	"github.com/2SSK/pgterm/internal/theme"
	"github.com/2SSK/pgterm/internal/tui"
	"github.com/2SSK/pgterm/internal/workspace"
)

const usage = `usage: pgterm [name | url]

  name   a [connections.<name>] table in the config file
  url    postgres://user@host:port/db, or key=value settings

The config file is %s
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pgterm:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	path, err := config.DefaultPath()
	if err != nil {
		return err
	}
	arg := ""
	switch {
	case len(args) > 1:
		fmt.Fprintf(os.Stderr, usage, path)
		return errors.New("too many arguments")
	case len(args) == 1 && (args[0] == "-h" || args[0] == "--help"):
		fmt.Printf(usage, path)
		return nil
	case len(args) == 1:
		arg = args[0]
	}

	cfg, created, err := config.Load(path)
	if err != nil {
		return err
	}
	if created {
		fmt.Fprintf(os.Stderr, "pgterm: wrote %s; every option is listed there with its default.\n", path)
	}
	target, err := connect.Resolve(cfg, path, arg)
	if err != nil {
		return err
	}
	th, err := theme.ByName(cfg.Main.Theme)
	if err != nil {
		return err
	}
	for role, value := range cfg.Colors {
		if err := th.Set(role, value); err != nil {
			return err
		}
	}

	conn, err := connect.Open(context.Background(), target, promptPassword)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	// The process is exiting; a failed close has nothing left to protect.
	defer func() { _ = conn.Close(context.Background()) }()

	label, key := conn.Label(), conn.Label()
	if target.Name != "" {
		label, key = target.Name+" · "+conn.Label(), target.Name
	}
	tabsDir, err := workspace.DefaultDir()
	if err != nil {
		return err
	}
	store := workspace.Open(tabsDir, key)
	ws, err := store.Load()
	if err != nil {
		return err
	}
	queryDir, err := library.DefaultDir()
	if err != nil {
		return err
	}

	final, err := tea.NewProgram(tui.New(conn, tui.Options{
		Label:          label,
		Workspace:      ws,
		Store:          store,
		Library:        library.Open(queryDir),
		Theme:          th,
		NullString:     cfg.Main.NullString,
		RelativeNumber: cfg.Editor.RelativeNumber,
		InsertEscape:   cfg.Editor.InsertEscape,
	})).Run()
	if err != nil {
		return fmt.Errorf("run tui: %w", err)
	}
	// Edits from the last second before quitting have not been saved yet.
	if m, ok := final.(tui.Model); ok {
		if err := store.Save(m.Workspace()); err != nil {
			return fmt.Errorf("save tabs: %w", err)
		}
	}
	return nil
}

// promptPassword asks on the terminal, without echo. It refuses when stdin
// is not a terminal, so scripts get the server's error instead of a hang.
func promptPassword(label string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("not a terminal")
	}
	fmt.Fprintf(os.Stderr, "Password for %s: ", label)
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	return string(b), err
}
