package main

import (
	"os"

	"github.com/2SSK/pgterm/internal/config"
)

func main() {
	os.Exit(runCLI(os.Args[1:], config.Load, connect, os.Stdout, os.Stderr))
}
