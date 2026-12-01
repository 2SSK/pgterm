package db

import "context"

func (db *DB) Query(ctx context.Context, sql string) ([][][]byte, error) {
	result := db.conn.ExecParams(ctx, sql, nil, nil, nil, nil)

	var rows [][][]byte

	for result.NextRow() {
		values := result.Values()

		row := make([][]byte, len(values))
		for i, value := range values {
			if value != nil {
				row[i] = append([]byte(nil), value...)
			}
		}
		rows = append(rows, row)
	}
	_, err := result.Close()
	if err != nil {
		return nil, err
	}
	return rows, nil
}
