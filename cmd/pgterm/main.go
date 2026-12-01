package main

import (
	"context"
	"fmt"
	"os"

	"github.com/2SSK/pgterm/internal/config"
	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/exitcode"
)

func main() {
	os.Exit(run())
}

func run() int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "load config: ", err)
		return exitcode.Software
	}

	ctx := context.Background()

	conn, err := db.Connect(ctx, cfg.PgtermDsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect:", err)
		return exitcode.Unavailable
	}

	defer conn.Close(ctx)

	rows, err := conn.Query(ctx, "SELECT 1")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return exitcode.SQL
	}

	for _, row := range rows {
		for _, value := range row {
			fmt.Printf("%s\t", value)
		}
		fmt.Println()
	}

	return exitcode.Sucess
}
