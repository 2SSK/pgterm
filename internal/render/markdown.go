package render

import "strings"

func Markdown(columns []string, rows [][][]byte) string {
	if len(columns) == 0 {
		return ""
	}

	var b strings.Builder

	// Header
	writeRow(&b, columns)

	// Separator
	separators := make([]string, len(columns))
	for i := range separators {
		separators[i] = "---"
	}
	writeRow(&b, separators)

	// Data
	for _, row := range rows {
		b.WriteString("| ")

		for i := range columns {
			if i > 0 {
				b.WriteString(" | ")
			}

			if i >= len(row) || row[i] == nil {
				b.WriteString("_NULL_")
				continue
			}

			b.WriteString(escapeCell(string(row[i])))
		}

		b.WriteString(" |\n")
	}

	return b.String()
}

func writeRow(b *strings.Builder, cells []string) {
	b.WriteString("| ")

	for i, cell := range cells {
		if i > 0 {
			b.WriteString(" | ")
		}

		b.WriteString(escapeCell(cell))
	}

	b.WriteString(" |\n")
}

func escapeCell(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "|", "\\|")
	value = strings.ReplaceAll(value, "\r\n", "<br>")
	value = strings.ReplaceAll(value, "\n", "<br>")
	value = strings.ReplaceAll(value, "\r", "<br>")
	value = strings.ReplaceAll(value, "_NULL_", "\\_NULL\\_")

	return value
}
