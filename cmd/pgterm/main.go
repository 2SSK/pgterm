package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/2SSK/pgterm/internal/config"
	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/exitcode"
	"github.com/jackc/pgx/v5/pgconn"
)

func main() {
	os.Exit(run(
		config.Load,
		func(ctx context.Context, dsn string) (database, error) {
			return db.Connect(ctx, dsn)
		},
		os.Stdout,
		os.Stderr,
	))
}

type configLoader func() (config.Config, error)

type database interface {
	Query(ctx context.Context, sql string) ([][][]byte, error)
	Close(ctx context.Context) error
}

type dbConnector func(
	ctx context.Context,
	dsn string,
) (database, error)

func run(loadConfig configLoader, connect dbConnector, stdout io.Writer, stderr io.Writer) int {
	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintln(stderr, "load config: ", err)
		return exitcode.Software
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)

	conn, err := connect(ctx, cfg.PgtermDsn)

	// Connection timeout is no longer needed.
	cancel()

	if err != nil {
		fmt.Fprintln(stderr, "connect:", err)
		return exitcode.Unavailable
	}

	// Closing must not depend on the connection timeout.
	defer conn.Close(context.Background())

	// Query has no timeout for now.
	rows, err := conn.Query(context.Background(), "SELECT 1")
	if err != nil {
		var pgErr *pgconn.PgError

		if errors.As(err, &pgErr) {
			fmt.Fprintln(stderr, err)
			return exitcode.SQL
		}

		fmt.Fprintln(stderr, err)
		return exitcode.Software
	}

	for _, row := range rows {
		for _, value := range row {
			fmt.Fprintf(stdout, "%s\t", value)
		}
		fmt.Fprintln(stdout)
	}

	return exitcode.Success
}
