package main

import (
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/2SSK/pgterm/internal/exitcode"
)

func runCLI(args []string, loadConfig configLoader, connect dbConnector, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "run" {
		fmt.Fprintln(stderr, "usage: pgterm run -Q \"SQL\"")
		return exitcode.Usage
	}

	sql, err := parseArgs(args[1:], stderr)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitcode.Usage
	}

	return run(sql, loadConfig, connect, stdout, stderr)
}

func parseArgs(args []string, stderr io.Writer) (string, error) {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)

	query := fs.String("Q", "", "SQL query")

	if err := fs.Parse(args); err != nil {
		return "", err
	}

	if fs.NArg() > 0 {
		return "", fmt.Errorf("unexpected arguments: %v", fs.Args())
	}

	if *query == "" {
		return "", errors.New("missing required flag: -Q")
	}

	return *query, nil
}
