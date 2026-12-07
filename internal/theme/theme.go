// Package theme holds pgterm's colours by role. Screens style by role, never
// by literal colour, so a theme swap (or the terminal's own palette) changes
// everything at once.
package theme

import (
	"fmt"
	"image/color"
	"regexp"
	"sort"
	"strconv"
	"strings"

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
	Stripe       color.Color // background of every other result row
	RowBand      color.Color // background of the result row under the cursor

	StatusBg, StatusFg color.Color
	ModeFg             color.Color // text on the yank flash
	Normal, Insert     color.Color // the mode word in the status bar
	Visual, Output     color.Color

	// SQL syntax
	Keyword, String, Number, Comment      color.Color
	Operator, Function, SQLType, Variable color.Color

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
		Stripe:       c("#1f2335"),
		RowBand:      c("#292e42"),
		StatusBg:     c("#292e42"),
		StatusFg:     c("#a9b1d6"),
		ModeFg:       c("#1a1b26"),
		Normal:       c("#7aa2f7"),
		Insert:       c("#9ece6a"),
		Visual:       c("#bb9af7"),
		Output:       c("#7dcfff"),
		Keyword:      c("#bb9af7"),
		String:       c("#9ece6a"),
		Number:       c("#ff9e64"),
		Comment:      c("#565f89"),
		Operator:     c("#89ddff"),
		Function:     c("#7aa2f7"),
		SQLType:      c("#2ac3de"),
		Variable:     c("#e0af68"),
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
		Stripe:       lipgloss.NoColor{},
		RowBand:      c("0"),
		StatusBg:     c("0"),
		StatusFg:     c("7"),
		ModeFg:       c("0"),
		Normal:       c("4"),
		Insert:       c("2"),
		Visual:       c("5"),
		Output:       c("6"),
		Keyword:      c("5"),
		String:       c("2"),
		Number:       c("3"),
		Comment:      c("8"),
		Operator:     c("6"),
		Function:     c("4"),
		SQLType:      c("6"),
		Variable:     c("3"),
		Header:       c("4"),
		Read:         c("8"),
		Write:        c("3"),
		Error:        c("1"),
	}
}

// ByName returns a built-in theme.
func ByName(name string) (Theme, error) {
	switch name {
	case "tokyonight":
		return TokyoNight(), nil
	case "terminal":
		return Terminal(), nil
	}
	return Theme{}, fmt.Errorf("theme %q: want tokyonight or terminal", name)
}

// roles maps the names used in config.toml [colors] to the theme's fields.
func (t *Theme) roles() map[string]*color.Color {
	return map[string]*color.Color{
		"bg": &t.Bg, "fg": &t.Fg, "dim": &t.Dim,
		"line_nr": &t.LineNr, "cursor_line_nr": &t.CursorLineNr,
		"selection": &t.Selection, "border": &t.Border, "stripe": &t.Stripe, "row_band": &t.RowBand,
		"status_bg": &t.StatusBg, "status_fg": &t.StatusFg, "mode_fg": &t.ModeFg,
		"normal": &t.Normal, "insert": &t.Insert, "visual": &t.Visual, "output": &t.Output,
		"keyword": &t.Keyword, "string": &t.String, "number": &t.Number, "comment": &t.Comment,
		"operator": &t.Operator, "function": &t.Function, "type": &t.SQLType, "variable": &t.Variable,
		"header": &t.Header, "read": &t.Read, "write": &t.Write, "error": &t.Error,
	}
}

// Roles lists the colour roles config.toml may override, sorted.
func Roles() []string {
	var t Theme
	names := make([]string, 0, 32)
	for name := range t.roles() {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Set overrides one role with a colour: "#rrggbb", or an ANSI number 0–255.
func (t *Theme) Set(role, value string) error {
	field, ok := t.roles()[role]
	if !ok {
		return fmt.Errorf("colour role %q: want one of %s", role, strings.Join(Roles(), ", "))
	}
	if n, err := strconv.Atoi(value); !hexColour.MatchString(value) && (err != nil || n < 0 || n > 255) {
		return fmt.Errorf("colour %s = %q: want \"#rrggbb\" or an ANSI number 0-255", role, value)
	}
	*field = lipgloss.Color(value)
	return nil
}
