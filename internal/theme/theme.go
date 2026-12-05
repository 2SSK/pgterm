// Package theme holds pgterm's colours by role. Screens style by role, never
// by literal colour, so a theme swap (or the terminal's own palette) changes
// everything at once.
package theme

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Theme maps each role to a colour. Bg and Fg may be nil: the terminal's own
// background and foreground are then left alone.
type Theme struct {
	Name string

	Bg, Fg color.Color

	Dim          color.Color // hints, labels, NULL, statements that will not run
	LineNr       color.Color
	CursorLineNr color.Color
	Selection    color.Color // background of a visual selection
	Border       color.Color // grid rules

	StatusBg, StatusFg color.Color
	ModeFg             color.Color // text on a mode block
	Normal, Insert     color.Color // mode block backgrounds
	Visual, Output     color.Color

	Header color.Color // grid column names
	Read   color.Color
	Write  color.Color
	Error  color.Color
}

// TokyoNight is the "night" variant of folke/tokyonight.nvim.
func TokyoNight() Theme {
	c := lipgloss.Color
	return Theme{
		Name:         "tokyonight",
		Bg:           c("#1a1b26"),
		Fg:           c("#c0caf5"),
		Dim:          c("#565f89"),
		LineNr:       c("#3b4261"),
		CursorLineNr: c("#ff9e64"),
		Selection:    c("#283457"),
		Border:       c("#3b4261"),
		StatusBg:     c("#292e42"),
		StatusFg:     c("#a9b1d6"),
		ModeFg:       c("#1a1b26"),
		Normal:       c("#7aa2f7"),
		Insert:       c("#9ece6a"),
		Visual:       c("#bb9af7"),
		Output:       c("#7dcfff"),
		Header:       c("#7aa2f7"),
		Read:         c("#565f89"),
		Write:        c("#e0af68"),
		Error:        c("#f7768e"),
	}
}

// Terminal uses only the 16 ANSI colours, so the terminal's own theme applies.
func Terminal() Theme {
	c := lipgloss.Color
	return Theme{
		Name:         "terminal",
		Dim:          c("8"),
		LineNr:       c("8"),
		CursorLineNr: c("3"),
		Selection:    c("8"),
		Border:       c("8"),
		StatusBg:     c("0"),
		StatusFg:     c("7"),
		ModeFg:       c("0"),
		Normal:       c("4"),
		Insert:       c("2"),
		Visual:       c("5"),
		Output:       c("6"),
		Header:       c("4"),
		Read:         c("8"),
		Write:        c("3"),
		Error:        c("1"),
	}
}
