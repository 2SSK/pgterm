package main

import (
	"context"
	"fmt"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/2SSK/pgterm/internal/config"
	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/tui"
)

// connectTimeout bounds only the connect. Queries have no deadline: a slow
// report is legitimate, and the user can see it running.
const connectTimeout = 5 * time.Second

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "pgterm:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	conn, err := db.Connect(ctx, cfg.PgtermDsn)
	cancel()
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	// The process is exiting; a failed close has nothing left to protect.
	defer func() { _ = conn.Close(context.Background()) }()

	if _, err := tea.NewProgram(tui.New(conn, conn.Label())).Run(); err != nil {
		return fmt.Errorf("run tui: %w", err)
	}
	return nil
}
