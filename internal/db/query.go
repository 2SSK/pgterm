package db

import "context"

func (db *DB) Query(ctx context.Context, sql string) (Result, error) {
	result := db.conn.ExecParams(ctx, sql, nil, nil, nil, nil)

	fields := result.FieldDescriptions()

	columns := make([]string, len(fields))
	for i, field := range fields {
		columns[i] = string(field.Name)
	}

	var rows [][][]byte

	for result.NextRow() {
		values := result.Values()

		row := make([][]byte, len(values))
		for i, value := range values {
			if value != nil {
				row[i] = make([]byte, len(value))
				copy(row[i], value)
			}
		}

		rows = append(rows, row)
	}

	tag, err := result.Close()
	if err != nil {
		return Result{}, err
	}

	return Result{
		Columns: columns,
		Rows:    rows,
		Tag:     tag.String(),
	}, nil
}
