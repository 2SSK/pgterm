package render

import (
	"testing"
)

func TestMarkdown(t *testing.T) {
	tests := []struct {
		name    string
		columns []string
		rows    [][][]byte
		want    string
	}{
		{
			name:    "normal rows",
			columns: []string{"datname", "size"},
			rows: [][][]byte{
				{[]byte("postgres"), []byte("7 MB")},
				{[]byte("app_a"), nil},
			},
			want: "| datname | size |\n" +
				"| --- | --- |\n" +
				"| postgres | 7 MB |\n" +
				"| app_a | _NULL_ |\n",
		},
		{
			name:    "zero rows",
			columns: []string{"n"},
			rows:    nil,
			want: "| n |\n" +
				"| --- |\n",
		},
		{
			name:    "NULL versus empty string",
			columns: []string{"null_value", "empty_value"},
			rows: [][][]byte{
				{nil, []byte("")},
			},
			want: "| null_value | empty_value |\n" +
				"| --- | --- |\n" +
				"| _NULL_ |  |\n",
		},
		{
			name:    "special characters",
			columns: []string{"value"},
			rows: [][][]byte{
				{[]byte("a|b\\c\nnext")},
			},
			want: "| value |\n" +
				"| --- |\n" +
				"| a\\|b\\\\c<br>next |\n",
		},
		{
			name:    "literal NULL marker",
			columns: []string{"value"},
			rows: [][][]byte{
				{[]byte("_NULL_")},
			},
			want: "| value |\n" +
				"| --- |\n" +
				"| \\_NULL\\_ |\n",
		},
		{
			name:    "zero columns",
			columns: nil,
			rows:    nil,
			want:    "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Markdown(tt.columns, tt.rows)

			if got != tt.want {
				t.Errorf(
					"Markdown() mismatch\n got: %q\nwant: %q",
					got,
					tt.want,
				)
			}
		})
	}
}
