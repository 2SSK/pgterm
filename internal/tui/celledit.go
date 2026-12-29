package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/2SSK/pgterm/internal/db"
	"github.com/2SSK/pgterm/internal/edit"
)

// cellEdit is the window that changes one cell (c in the results). It only
// writes an UPDATE into the edits tab; running it is up to the user, with
// pgterm's usual read-only and transaction rules.
type cellEdit struct {
	target edit.Target
	row    [][]byte
	label  string // table.column · key for the title
	input  textinput.Model
	null   bool // set the cell to NULL
	// For one key of a jsonb value: its path and the JSON it had. nil
	// edits the whole value.
	path edit.Path
	old  string
	// A new key of a jsonb value: naming while its name is typed, then
	// added is the name and the box takes its value.
	naming bool
	added  string
}

// jsonPicker chooses which place of a jsonb value to edit (c on a jsonb
// cell): the whole value, or one key or element.
type jsonPicker struct {
	target edit.Target
	row    [][]byte
	label  string
	nodes  []edit.Node
	pick   picker
}

// wholeValue and newKey are the picker items that edit the whole jsonb
// value and add a key to it.
const (
	wholeValue = "*"
	newKey     = "+"
)

// editCheckedMsg ends the catalog lookup that proves a cell editable.
type editCheckedMsg struct {
	tab    int
	cur    gridCursor
	target edit.Target
	err    error
}

// editTab is the tab generated UPDATEs go to, one per connection.
const editTab = "edits"

// startEdit is c on a result cell: it asks the catalog, off the update loop,
// whether the cell's row can be proven, then opens the edit window.
func (m *Model) startEdit() tea.Cmd {
	t := m.tab()
	res, g := t.result, t.grid
	switch {
	case m.running:
		m.message = "A query is running: wait or ctrl+c, then edit."
		return nil
	case len(res.Rows) == 0 || g.row >= len(res.Rows) || g.col >= len(res.Columns):
		return nil
	case len(res.Sources) != len(res.Columns):
		m.message = m.st.err.Render("This result cannot be edited: run the query again.")
		return nil
	}
	seen := map[uint32]bool{}
	var oids []uint32
	for _, s := range res.Sources {
		if s.Table != 0 && !seen[s.Table] {
			seen[s.Table] = true
			oids = append(oids, s.Table)
		}
	}
	d, id := m.db, t.id
	return func() tea.Msg {
		tables, err := d.Tables(context.Background(), oids)
		if err != nil {
			return editCheckedMsg{tab: id, cur: g, err: err}
		}
		target, err := edit.Check(res, tables, g.col)
		return editCheckedMsg{tab: id, cur: g, target: target, err: err}
	}
}

func (m *Model) editChecked(msg editCheckedMsg) tea.Cmd {
	t := m.tabByID(msg.tab)
	switch {
	case t == nil || t.id != m.tab().id:
		return nil
	case msg.err != nil:
		var pgErr *pgconn.PgError
		reason := msg.err.Error() // pgterm's own reason, already a sentence
		if errors.As(msg.err, &pgErr) {
			reason = errorText(msg.err)
		}
		m.message = m.st.err.Render("Not editable: " + reason)
		return nil
	}
	row := t.result.Rows[msg.cur.row]
	keys := make([]string, len(msg.target.Keys))
	for i, k := range msg.target.Keys {
		keys[i] = k.Name + " " + string(row[k.Col])
	}
	label := msg.target.Table + "." + msg.target.Column + " · " + strings.Join(keys, ", ")
	if msg.cur.col < len(t.result.Types) && t.result.Types[msg.cur.col] == "jsonb" && row[msg.target.Col] != nil {
		// An object opens the picker even with no keys yet: (new key) adds
		// its first one.
		doc := row[msg.target.Col]
		if nodes, err := edit.Nodes(doc); err == nil && (len(nodes) > 0 || bytes.HasPrefix(bytes.TrimSpace(doc), []byte("{"))) {
			return m.openJSONPicker(msg.target, row, label, nodes)
		}
	}
	return m.openCellEdit(msg.target, row, label, nil, string(row[msg.target.Col]), row[msg.target.Col] == nil)
}

// openCellEdit opens the edit box on a value: the cell's, or one place of
// a jsonb value (path).
func (m *Model) openCellEdit(target edit.Target, row [][]byte, label string, path edit.Path, value string, null bool) tea.Cmd {
	ti := textinput.New()
	ti.Prompt = ""
	ti.SetVirtualCursor(false)
	ti.Placeholder = "NULL"
	if path != nil {
		ti.Placeholder = "a JSON value; plain text becomes a string"
		label += " · " + path.Show()
	}
	ti.SetValue(value)
	ti.CursorEnd()
	m.cedit = &cellEdit{target: target, row: row, input: ti, null: null, label: label, path: path, old: value}
	return m.cedit.input.Focus()
}

func (m *Model) openJSONPicker(target edit.Target, row [][]byte, label string, nodes []edit.Node) tea.Cmd {
	p := newPicker("⏎ edit · ctrl+x remove · esc cancel", "Edit jsonb · "+label)
	p.details = true
	// The whole-value row describes itself rather than repeating the
	// document, which would match every filter.
	items := []pickItem{
		{id: wholeValue, label: "(whole value)", note: "replace the whole document", detail: "Edit the whole value as one JSON text."},
		{id: newKey, label: "(new key)", note: "add a key", detail: "Name a key the document lacks (hubUrl, or hub.slug inside an object), then give its value."},
	}
	for i, n := range nodes {
		items = append(items, pickItem{id: fmt.Sprint(i), label: n.Path.Show(), note: n.Value, detail: n.Path.Show() + " = " + n.Value})
	}
	m.jpick = &jsonPicker{target: target, row: row, label: label, nodes: nodes, pick: p}
	return m.jpick.pick.open(items)
}

func (m *Model) jsonPickerKey(k tea.KeyPressMsg) tea.Cmd {
	j := m.jpick
	if cmd, used := j.pick.key(k); used {
		return cmd
	}
	it, ok := j.pick.selected()
	switch k.String() {
	case "esc", "ctrl+c":
		m.jpick = nil
	case "enter":
		if !ok {
			return nil
		}
		m.jpick = nil
		switch it.id {
		case wholeValue:
			return m.openCellEdit(j.target, j.row, j.label, nil, string(j.row[j.target.Col]), false)
		case newKey:
			cmd := m.openCellEdit(j.target, j.row, j.label+" · new key", nil, "", false)
			m.cedit.naming = true
			m.cedit.input.Placeholder = "the key's name: hubUrl, or hub.slug inside an object"
			return cmd
		}
		var i int
		_, _ = fmt.Sscan(it.id, &i)
		n := j.nodes[i]
		return m.openCellEdit(j.target, j.row, j.label, n.Path, n.Value, false)
	case "ctrl+x":
		if !ok || it.id == wholeValue || it.id == newKey {
			return nil
		}
		var i int
		_, _ = fmt.Sscan(it.id, &i)
		n := j.nodes[i]
		sql, err := edit.JSONDelete(j.target, j.row, n.Path, n.Value)
		m.jpick = nil
		if err != nil {
			m.message = m.st.err.Render(err.Error())
			return nil
		}
		m.writeEdit(sql)
	}
	return nil
}

func (m *Model) cellEditKey(k tea.KeyPressMsg) tea.Cmd {
	c := m.cedit
	switch k.String() {
	case "esc", "ctrl+c":
		m.cedit = nil
		return nil
	case "ctrl+n":
		if c.naming {
			return nil
		}
		if c.path != nil { // inside a document, null is JSON's
			c.input.SetValue("null")
			c.input.CursorEnd()
			return nil
		}
		c.null = !c.null
		return nil
	case "enter":
		if c.naming {
			m.nameKey()
			return nil
		}
		var value []byte
		if !c.null {
			value = []byte(c.input.Value())
		}
		var (
			sql string
			err error
		)
		switch {
		case c.added != "":
			sql, err = edit.JSONAdd(c.target, c.row, c.added, edit.JSONValue(c.input.Value()))
		case c.path != nil:
			sql, err = edit.JSONSet(c.target, c.row, c.path, c.old, edit.JSONValue(c.input.Value()))
		default:
			sql, err = edit.Update(c.target, c.row, value)
		}
		switch {
		case errors.Is(err, edit.ErrUnchanged):
			m.cedit = nil
			m.message = "Unchanged: nothing to write."
			return nil
		case err != nil:
			m.cedit = nil
			m.message = m.st.err.Render(err.Error())
			return nil
		}
		m.cedit = nil
		m.writeEdit(sql)
		return nil
	}
	c.null = false // typing a value means a value
	cmd := updateInput(&c.input, k)
	return cmd
}

// nameKey takes the name typed for a new jsonb key: a name the document
// already has, or a path through something that is not an object, is
// refused and the box stays open to fix it; a good one turns the box to the
// key's value.
func (m *Model) nameKey() {
	c := m.cedit
	name := strings.TrimSpace(c.input.Value())
	if _, err := edit.JSONAdd(c.target, c.row, name, "null"); err != nil {
		m.message = m.st.err.Render(err.Error())
		return
	}
	m.message = ""
	c.naming, c.added = false, name
	c.path = edit.Path(strings.Split(name, "."))
	c.label = strings.TrimSuffix(c.label, " · new key") + " · " + c.path.Show()
	c.input.SetValue("")
	c.input.Placeholder = "a JSON value; plain text becomes a string"
}

// writeEdit appends sql to the edits tab and puts the cursor on it, so ⏎
// runs exactly this statement.
func (m *Model) writeEdit(sql string) {
	at := -1
	for i, t := range m.tabs {
		if t.name == editTab {
			at = i
		}
	}
	if at < 0 {
		m.openTab(m.cur+1, editTab)
		at = m.cur
	}
	m.cur, m.focus = at, paneEditor
	t := m.tab()
	text := strings.TrimRight(t.ed.Value(), "\n")
	if text != "" {
		text += "\n\n"
	}
	t.ed.SetValue(text + sql)
	m.layout()                                      // a new tab's editor gets its size before the cursor moves, or it scrolls sideways
	t.ed.Key(tea.KeyPressMsg{Code: 'G', Text: "G"}) // onto the new statement
	m.message = "UPDATE written to the edits tab: read it, :rw, ⏎ runs it, then :commit or :rollback."
}

// checkEdit warns when a statement pgterm wrote ran but did not change
// exactly one row.
func (m *Model) checkEdit(sql string, res db.Result) {
	if !strings.Contains(sql, edit.ExpectOneRow) || res.Tag == "UPDATE 1" || res.Tag == "" {
		return
	}
	switch {
	case res.Tag == "UPDATE 0":
		m.message = m.st.warn.Render("UPDATE 0: the row changed or went away since you loaded it.") + " Run the query again and edit the fresh value."
	case m.tx != db.TxIdle:
		m.message = m.st.err.Render(fmt.Sprintf("%s: an edit should change 1 row.", res.Tag)) + " :rollback undoes it."
	default:
		m.message = m.st.err.Render(fmt.Sprintf("%s: an edit should change 1 row, and it is committed.", res.Tag))
	}
}

func cellEditWidth(width int) int { return min(max(width*60/100, 50), width) }

// cellInputWidth is how wide the edit window's field is drawn.
func cellInputWidth(width int) int { return max(cellEditWidth(width)-6, 10) }

// cellEditBox draws the edit window and where its cursor goes.
func (m Model) cellEditBox() (box string, cx, cy int) {
	c := m.cedit
	w := cellEditWidth(m.width)
	value := c.input.View()
	if c.null {
		value = m.st.null.Render(m.st.nullText) + m.st.dim.Render("  (type to replace)")
	}
	lines := []string{"", m.st.dim.Render(c.label), "", value, ""}
	box = m.st.frame(w, len(lines)+2, m.st.header.Render("Edit cell"), "",
		m.st.dim.Render("⏎ write the UPDATE · ctrl+n NULL · esc cancel"), "", lines)
	if c.null {
		return box, -1, 0
	}
	cx, cy = 2, 4
	if cur := c.input.Cursor(); cur != nil {
		cx += cur.X
	}
	return box, cx, cy
}
