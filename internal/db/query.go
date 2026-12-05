package db

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// types names the built-in types by OID; read-only after start, so safe to
// share.
var types = pgtype.NewMap()

func typeName(oid uint32) string {
	if t, ok := types.TypeForOID(oid); ok {
		return t.Name
	}
	return strconv.FormatUint(uint64(oid), 10)
}

// Query runs one statement with the extended protocol. Several statements in
// sql are refused by the server (42601).
func (db *DB) Query(ctx context.Context, sql string) (Result, error) {
	return read(db.conn.ExecParams(ctx, sql, nil, nil, nil, nil))
}

// Batch runs several statements with the simple protocol and returns the
// last statement's result. Outside an explicit transaction the server runs
// the batch as one implicit transaction: an error rolls back all of it.
func (db *DB) Batch(ctx context.Context, sql string) (Result, error) {
	mrr := db.conn.Exec(ctx, sql)
	var last Result
	for mrr.NextResult() {
		res, err := read(mrr.ResultReader())
		if err != nil {
			_ = mrr.Close()
			return Result{}, err
		}
		last = res
	}
	if err := mrr.Close(); err != nil {
		return Result{}, err
	}
	return last, nil
}

// read copies every value before advancing: the reader reuses its buffers.
// NULL stays nil and an empty value stays a non-nil empty slice.
func read(rr *pgconn.ResultReader) (Result, error) {
	fields := rr.FieldDescriptions()
	columns := make([]string, len(fields))
	names := make([]string, len(fields))
	for i, field := range fields {
		columns[i] = field.Name
		names[i] = typeName(field.DataTypeOID)
	}

	var rows [][][]byte
	for rr.NextRow() {
		values := rr.Values()
		row := make([][]byte, len(values))
		for i, value := range values {
			if value != nil {
				row[i] = make([]byte, len(value))
				copy(row[i], value)
			}
		}
		rows = append(rows, row)
	}

	tag, err := rr.Close()
	if err != nil {
		return Result{}, err
	}
	return Result{Columns: columns, Types: names, Rows: rows, Tag: tag.String()}, nil
}
