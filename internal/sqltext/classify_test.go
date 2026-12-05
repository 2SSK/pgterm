package sqltext

import "testing"

func TestTransactionControl(t *testing.T) {
	for _, s := range []string{"begin", "BEGIN;", "start transaction", "commit", "END", "rollback", "abort",
		"savepoint a", "release savepoint a", "rollback to savepoint a", "  -- note\n commit", "/* x */ begin isolation level serializable"} {
		if !TransactionControl(s) {
			t.Errorf("TransactionControl(%q) = false", s)
		}
	}
	for _, s := range []string{"select 1", "update t set begin = 1", "beginning", "prepare transaction 'x'", ""} {
		if TransactionControl(s) {
			t.Errorf("TransactionControl(%q) = true", s)
		}
	}
}

func TestNoTransaction(t *testing.T) {
	for _, s := range []string{
		"vacuum", "VACUUM (verbose) t", "vacuum analyze t;",
		"create index concurrently i on t (a)", "create unique index concurrently i on t (a)",
		"drop index concurrently i", "reindex index concurrently i", "reindex database app", "reindex system app",
		"create database x", "drop database x", "alter system set work_mem = '64MB'",
		"create tablespace s location '/x'", "drop tablespace s",
		"-- maintenance\nvacuum t",
	} {
		if !NoTransaction(s) {
			t.Errorf("NoTransaction(%q) = false", s)
		}
	}
	for _, s := range []string{"select 1", "create index i on t (a)", "reindex index i", "alter table t add c int",
		"analyze t", "update vacuum set x = 1", "create table concurrently_used (a int)"} {
		if NoTransaction(s) {
			t.Errorf("NoTransaction(%q) = true", s)
		}
	}
}
