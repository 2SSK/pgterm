package db

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgproto3"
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

// Query runs one statement with the extended protocol and keeps at most
// limit rows (0: all). The limit goes to the server in the Execute message,
// as JDBC's fetch size and psql's FETCH_COUNT do: the server stops producing
// rows there and drops the rest at Sync. Nothing is cancelled, so an open
// transaction is untouched, and a statement that writes (UPDATE … RETURNING)
// still runs to completion: only what is shown is cut. Result.More reports
// rows left behind.
//
// Several statements in sql are refused by the server (42601).
func (db *DB) Query(ctx context.Context, sql string, limit int) (Result, error) {
	// The protocol is driven by hand here, bypassing pgconn's own checks.
	// Once a read has failed, pgconn closes the connection in the
	// background, and that close writes too: nothing may be sent after it.
	if db.conn.IsClosed() {
		return Result{}, ErrLost
	}
	fe := db.conn.Frontend()
	fe.SendParse(&pgproto3.Parse{Query: sql})
	fe.SendBind(&pgproto3.Bind{})
	fe.SendDescribe(&pgproto3.Describe{ObjectType: 'P'})
	maxRows := uint32(0)
	if limit > 0 {
		maxRows = uint32(limit) + 1 // one more tells whether more exist
	}
	fe.SendExecute(&pgproto3.Execute{MaxRows: maxRows})
	fe.SendSync(&pgproto3.Sync{})
	if err := fe.Flush(); err != nil {
		return Result{}, fmt.Errorf("send query: %w", err)
	}

	var (
		res    Result
		resErr error
	)
	for {
		msg, err := db.conn.ReceiveMessage(ctx)
		if err != nil {
			return Result{}, err // the connection is gone
		}
		switch msg := msg.(type) {
		case *pgproto3.RowDescription:
			res.Columns = make([]string, len(msg.Fields))
			res.Types = make([]string, len(msg.Fields))
			res.Sources = make([]Source, len(msg.Fields))
			for i, f := range msg.Fields {
				res.Columns[i] = string(f.Name)
				res.Types[i] = typeName(f.DataTypeOID)
				res.Sources[i] = Source{Table: f.TableOID, Column: int16(f.TableAttributeNumber)}
			}
		case *pgproto3.DataRow:
			if limit > 0 && len(res.Rows) == limit {
				res.More = true
				continue
			}
			res.Rows = append(res.Rows, copyRow(msg.Values))
		case *pgproto3.CommandComplete:
			res.Tag = string(msg.CommandTag)
		case *pgproto3.CopyInResponse:
			// COPY … FROM STDIN waits for data pgterm does not have; refuse
			// it so the server ends the statement instead of waiting.
			fe.Send(&pgproto3.CopyFail{Message: "pgterm sends no data for COPY FROM STDIN"})
			if err := fe.Flush(); err != nil {
				return Result{}, fmt.Errorf("refuse COPY: %w", err)
			}
		case *pgproto3.ErrorResponse:
			resErr = pgconn.ErrorResponseToPgError(msg)
		case *pgproto3.ReadyForQuery:
			if resErr != nil {
				return Result{}, resErr
			}
			return res, nil
		}
	}
}

// ErrLost is a statement refused because the connection is gone.
var ErrLost = errors.New("the connection is lost")

// Batch runs several statements with the simple protocol and returns the
// last statement's result, keeping at most limit of its rows (0: all). The
// simple protocol cannot stop the server early, so rows past the limit are
// read and dropped: memory stays bounded, the transfer does not.
//
// Outside an explicit transaction the server runs the batch as one implicit
// transaction: an error rolls back all of it.
func (db *DB) Batch(ctx context.Context, sql string, limit int) (Result, error) {
	mrr := db.conn.Exec(ctx, sql)
	var last Result
	for mrr.NextResult() {
		res, err := read(mrr.ResultReader(), limit)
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

// read keeps the first limit rows (0: all) and drops the rest.
func read(rr *pgconn.ResultReader, limit int) (Result, error) {
	fields := rr.FieldDescriptions()
	res := Result{Columns: make([]string, len(fields)), Types: make([]string, len(fields)), Sources: make([]Source, len(fields))}
	for i, field := range fields {
		res.Columns[i] = field.Name
		res.Types[i] = typeName(field.DataTypeOID)
		res.Sources[i] = Source{Table: field.TableOID, Column: int16(field.TableAttributeNumber)}
	}
	for rr.NextRow() {
		if limit > 0 && len(res.Rows) == limit {
			res.More = true
			continue
		}
		res.Rows = append(res.Rows, copyRow(rr.Values()))
	}
	tag, err := rr.Close()
	if err != nil {
		return Result{}, err
	}
	res.Tag = tag.String()
	return res, nil
}

// copyRow copies every value: the reader reuses its buffers. NULL stays nil
// and an empty value stays a non-nil empty slice.
func copyRow(values [][]byte) [][]byte {
	row := make([][]byte, len(values))
	for i, value := range values {
		if value != nil {
			row[i] = make([]byte, len(value))
			copy(row[i], value)
		}
	}
	return row
}

// CopyTo runs a COPY … TO STDOUT and streams its rows to w as the server
// sends them: memory stays flat however many rows there are. It returns the
// command tag, e.g. "COPY 250000".
func (db *DB) CopyTo(ctx context.Context, sql string, w io.Writer) (string, error) {
	tag, err := db.conn.CopyTo(ctx, w, sql)
	if err != nil {
		return "", err
	}
	return tag.String(), nil
}

// CopyFrom runs a COPY … FROM STDIN and streams r to the server: memory
// stays flat however large the file is. It returns the command tag, e.g.
// "COPY 250000". A bad row ends it with the server's error.
func (db *DB) CopyFrom(ctx context.Context, sql string, r io.Reader) (string, error) {
	tag, err := db.conn.CopyFrom(ctx, r, sql)
	if err != nil {
		return "", err
	}
	return tag.String(), nil
}
