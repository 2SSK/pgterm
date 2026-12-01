package config

import "testing"

func TestLoadMissingDSN(t *testing.T) {
	t.Setenv("PGTERM_DSN", "")

	_, err := Load()

	if err == nil {
		t.Fatal("exptected error when PGTERM_DSN is unset")
	}
}

func TestLoadValidDSN(t *testing.T) {
	want := "postgres://postgres:password@localhost:5432/testdb"

	t.Setenv("PGTERM_DSN", want)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() returned expected error: %v", err)
	}

	if cfg.PgtermDsn != want {
		t.Errorf("DSN = %q, want %q", cfg.PgtermDsn, want)
	}
}
