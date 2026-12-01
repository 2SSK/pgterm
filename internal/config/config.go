package config

import (
	"fmt"
	"os"
)

type Config struct {
	PgtermDsn string
}

func Load() (Config, error) {
	dsn := os.Getenv("PGTERM_DSN")
	if dsn == "" {
		return Config{}, fmt.Errorf("PGTERM_DSN is not set")
	}

	return Config{
		PgtermDsn: dsn,
	}, nil
}
