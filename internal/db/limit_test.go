package db

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestQueryLimit(t *testing.T) {
	conn := connect(t)
	ctx := context.Background()
	rows := func(sql string, limit int) Result {
		t.Helper()
		res, err := conn.Query(ctx, sql, limit)
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return res
	}

	t.Run("cut at the limit, and says so", func(t *testing.T) {
		res := rows("SELECT g FROM generate_series(1, 5) g", 3)
		if len(res.Rows) != 3 || !res.More || string(res.Rows[2][0]) != "3" {
			t.Errorf("rows=%d more=%v", len(res.Rows), res.More)
		}
	})
	t.Run("exactly the limit is not more", func(t *testing.T) {
		if res := rows("SELECT g FROM generate_series(1, 3) g", 3); len(res.Rows) != 3 || res.More {
			t.Errorf("rows=%d more=%v", len(res.Rows), res.More)
		}
	})
	t.Run("0 keeps everything", func(t *testing.T) {
		if res := rows("SELECT g FROM generate_series(1, 2500) g", 0); len(res.Rows) != 2500 || res.More {
			t.Errorf("rows=%d more=%v", len(res.Rows), res.More)
		}
	})
	t.Run("the server stops: a huge streaming result is quick", func(t *testing.T) {
		// generate_series in the select list streams; in FROM it would build
		// every row first, like a sort, and no client can stop that early.
		start := time.Now()
		res := rows("SELECT generate_series(1, 50000000) AS g, repeat('x', 100)", 1000)
		if len(res.Rows) != 1000 || !res.More {
			t.Fatalf("rows=%d more=%v", len(res.Rows), res.More)
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("took %v: the server did not stop at the limit", d)
		}
	})
	t.Run("the session is clean after a cut", func(t *testing.T) {
		rows("SELECT g FROM generate_series(1, 10) g", 2)
		if res := rows("SELECT 'next'", 1); string(res.Rows[0][0]) != "next" || conn.TxStatus() != TxIdle {
			t.Errorf("next query: %q, tx %v", res.Rows, conn.TxStatus())
		}
	})
	t.Run("a cut leaves an open transaction open and healthy", func(t *testing.T) {
		if err := conn.SetWrite(ctx, true); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.SetWrite(ctx, false) }()
		if err := conn.Begin(ctx); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Rollback(ctx) }()
		rows("CREATE TEMP TABLE pgterm_limit (a int)", 0)
		rows("INSERT INTO pgterm_limit SELECT generate_series(1, 5)", 0)

		// UPDATE … RETURNING with a limit of 2: every row is still updated,
		// though the server sends no command tag when it stops early.
		res := rows("UPDATE pgterm_limit SET a = a * 10 RETURNING a", 2)
		if len(res.Rows) != 2 || !res.More {
			t.Errorf("rows=%d more=%v", len(res.Rows), res.More)
		}
		if conn.TxStatus() != TxOpen {
			t.Fatalf("transaction status %v after a cut", conn.TxStatus())
		}
		if res := rows("SELECT count(*) FROM pgterm_limit WHERE a >= 10", 0); string(res.Rows[0][0]) != "5" {
			t.Errorf("updated %s of 5 rows", res.Rows[0][0])
		}
	})
	t.Run("an error reports the server's code", func(t *testing.T) {
		_, err := conn.Query(ctx, "SELECT 1/0", 10)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "22012" {
			t.Errorf("err = %v", err)
		}
		if res := rows("SELECT 1", 1); len(res.Rows) != 1 {
			t.Error("usable after an error")
		}
	})
	t.Run("COPY FROM STDIN is refused, not left waiting", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		_, err := conn.Query(ctx, "COPY (SELECT 1) TO STDOUT", 10)
		if err != nil {
			t.Logf("COPY TO STDOUT: %v", err)
		}
		_, err = conn.Query(ctx, "CREATE TEMP TABLE IF NOT EXISTS pgterm_copy (a int)", 0)
		if err == nil {
			_, err = conn.Query(ctx, "COPY pgterm_copy FROM STDIN", 10)
		}
		if err == nil {
			t.Error("COPY FROM STDIN must fail")
		}
		if res := rows("SELECT 1", 1); len(res.Rows) != 1 {
			t.Error("usable after COPY")
		}
	})
	t.Run("a batch keeps the last result's first rows", func(t *testing.T) {
		res, err := conn.Batch(ctx, "SELECT 1; SELECT g FROM generate_series(1, 5) g", 2)
		if err != nil || len(res.Rows) != 2 || !res.More {
			t.Errorf("rows=%d more=%v err=%v", len(res.Rows), res.More, err)
		}
	})
	t.Run("a statement without rows", func(t *testing.T) {
		if res := rows("SET search_path = public", 10); res.Tag != "SET" || res.Columns != nil {
			t.Errorf("%+v", res)
		}
	})
}

func TestCopyTo(t *testing.T) {
	conn := connect(t)
	var b strings.Builder
	tag, err := conn.CopyTo(context.Background(), "COPY (SELECT g, NULLIF(g, 2) AS n, '' AS e FROM generate_series(1, 3) g) TO STDOUT csv header", &b)
	if err != nil || tag != "COPY 3" {
		t.Fatalf("tag %q err %v", tag, err)
	}
	if b.String() != "g,n,e\n1,1,\"\"\n2,,\"\"\n3,3,\"\"\n" {
		t.Errorf("csv %q", b.String())
	}
	if _, err := conn.Query(context.Background(), "SELECT 1", 1); err != nil {
		t.Errorf("usable after COPY: %v", err)
	}
}

func TestCopyFrom(t *testing.T) {
	conn := connect(t)
	ctx := context.Background()
	csv := "id,name,note\n1,Ana,\n2,\"Bo, \"\"B\"\"\",\"\"\n"

	_, err := conn.CopyFrom(ctx, "COPY pg_temp.nothing FROM STDIN csv header", strings.NewReader(csv))
	if err == nil {
		t.Error("a read-only session refuses or the table is missing: either way an error")
	}
	if err := conn.SetWrite(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := conn.Begin(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Rollback(ctx) }()
	if _, err := conn.Query(ctx, "CREATE TEMP TABLE loaded (id int PRIMARY KEY, name text, note text)", 0); err != nil {
		t.Fatal(err)
	}
	tag, err := conn.CopyFrom(ctx, "COPY loaded FROM STDIN csv header", strings.NewReader(csv))
	if err != nil || tag != "COPY 2" {
		t.Fatalf("tag %q err %v", tag, err)
	}
	res, _ := conn.Query(ctx, "SELECT name, note IS NULL, note FROM loaded ORDER BY id", 0)
	if string(res.Rows[0][1]) != "t" || string(res.Rows[1][0]) != `Bo, "B"` || string(res.Rows[1][1]) != "f" || string(res.Rows[1][2]) != "" {
		t.Errorf("an empty field is NULL, \"\" is an empty string, quotes are undone: %q", res.Rows)
	}
	if _, err := conn.CopyFrom(ctx, "COPY loaded FROM STDIN csv", strings.NewReader("3,x,y\nnot-a-number,x,y\n")); err == nil {
		t.Error("a bad row is an error")
	}
	if conn.TxStatus() != TxFailed {
		t.Errorf("and the transaction is failed: %v", conn.TxStatus())
	}
}
