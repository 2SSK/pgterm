package tui

import (
	"charm.land/lipgloss/v2"

	"github.com/2SSK/pgterm/internal/editor"
	"github.com/2SSK/pgterm/internal/sqltext"
	"github.com/2SSK/pgterm/internal/theme"
)

// styles is every lipgloss style the screen uses, built once from a theme.
type styles struct {
	theme    theme.Theme
	nullText string // how SQL NULL reads, drawn with null
	dim      lipgloss.Style
	null     lipgloss.Style
	header   lipgloss.Style
	border   lipgloss.Style
	err      lipgloss.Style

	status lipgloss.Style // the bar's background and text
	mode   lipgloss.Style // the mode block, background set per mode
	read   lipgloss.Style
	write  lipgloss.Style
	failed lipgloss.Style
	warn   lipgloss.Style // a question that needs an answer

	cursorCell  lipgloss.Style // the selected cell of the grid
	selectedRow lipgloss.Style // a picker's selected row
	frameLine   lipgloss.Style // a floating window's border
	groupHead   lipgloss.Style // a heading in a picker
	keyCol      lipgloss.Style // keys in the keys window

	tabCurrent lipgloss.Style
	tabOther   lipgloss.Style

	editor editor.Styles
}

func newStyles(t theme.Theme, nullText string) styles {
	status := lipgloss.NewStyle().Background(t.StatusBg).Foreground(t.StatusFg)
	return styles{
		theme:    t,
		nullText: nullText,
		dim:      lipgloss.NewStyle().Foreground(t.Dim),
		null:     lipgloss.NewStyle().Foreground(t.Dim).Italic(true),
		header:   lipgloss.NewStyle().Foreground(t.Header).Bold(true),
		border:   lipgloss.NewStyle().Foreground(t.Border),
		err:      lipgloss.NewStyle().Foreground(t.Error).Bold(true),
		status:   status,
		mode:     lipgloss.NewStyle().Foreground(t.ModeFg).Bold(true).Padding(0, 1),
		read:     status.Foreground(t.Read).Padding(0, 1),
		write:    status.Foreground(t.Write).Bold(true).Padding(0, 1),
		failed:   status.Foreground(t.Error).Bold(true).Padding(0, 1),
		warn:     lipgloss.NewStyle().Foreground(t.Write).Bold(true),

		cursorCell:  lipgloss.NewStyle().Background(t.Selection).Foreground(t.CursorLineNr).Bold(true),
		selectedRow: lipgloss.NewStyle().Background(t.RowBand).Foreground(t.Fg).Bold(true),
		frameLine:   lipgloss.NewStyle().Foreground(t.Normal),
		groupHead:   lipgloss.NewStyle().Foreground(t.String).Bold(true),
		keyCol:      lipgloss.NewStyle().Foreground(t.Normal),

		tabCurrent: lipgloss.NewStyle().Background(t.StatusBg).Foreground(t.Fg).Bold(true),
		tabOther:   lipgloss.NewStyle().Foreground(t.Dim),
		editor: editor.Styles{
			LineNr:       lipgloss.NewStyle().Foreground(t.LineNr),
			CursorLineNr: lipgloss.NewStyle().Foreground(t.CursorLineNr).Bold(true),
			Current:      lipgloss.NewStyle().Bold(true),
			Other:        lipgloss.NewStyle().Foreground(t.Dim),
			Selection:    lipgloss.NewStyle().Background(t.Selection),
			Flash:        lipgloss.NewStyle().Background(t.CursorLineNr).Foreground(t.ModeFg),
			// indexed by sqltext.Kind
			Syntax: []lipgloss.Style{
				sqltext.Plain:    lipgloss.NewStyle(),
				sqltext.Keyword:  lipgloss.NewStyle().Foreground(t.Keyword),
				sqltext.String:   lipgloss.NewStyle().Foreground(t.String),
				sqltext.Number:   lipgloss.NewStyle().Foreground(t.Number),
				sqltext.Comment:  lipgloss.NewStyle().Foreground(t.Comment).Italic(true),
				sqltext.Operator: lipgloss.NewStyle().Foreground(t.Operator),
				sqltext.Function: lipgloss.NewStyle().Foreground(t.Function),
				sqltext.Type:     lipgloss.NewStyle().Foreground(t.SQLType),
				sqltext.Variable: lipgloss.NewStyle().Foreground(t.Variable),
			},
		},
	}
}
