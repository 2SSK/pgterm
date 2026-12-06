// Package complete suggests what to type next in SQL, as pgcli does:
// tables after FROM, columns after SELECT or WHERE, a table's columns after
// its alias and a dot, keywords elsewhere. It reads the text around the
// cursor with a small lexer, not a parser, and the database from a
// catalog read beforehand.
package complete

import (
	"slices"
	"strings"
	"unicode"

	"github.com/2SSK/pgterm/internal/db"
)

// Item is one suggestion.
type Item struct {
	Label  string // as shown and matched
	Insert string // as typed into the editor: quoted where SQL needs it
	Kind   string // table, view, column, function, schema, keyword
	Detail string // e.g. the column's table and type
}

// Result is the suggestions for the word at the cursor, which starts at
// Start: accepting one replaces src[Start:cursor].
type Result struct {
	Start int
	Items []Item
}

// Index is a catalog prepared for lookups.
type Index struct {
	cat     db.Catalog
	path    map[string]int // schema → position in the search path
	schemas []string
}

// New prepares a catalog.
func New(cat db.Catalog) *Index {
	ix := &Index{cat: cat, path: map[string]int{}}
	for i, s := range cat.SearchPath {
		ix.path[s] = i
	}
	seen := map[string]bool{}
	for _, r := range cat.Relations {
		if !seen[r.Schema] {
			seen[r.Schema] = true
			ix.schemas = append(ix.schemas, r.Schema)
		}
	}
	return ix
}

const limit = 100

// the previous word decides what comes next.
var (
	tableWords  = []string{"from", "join", "update", "into", "table", "truncate"}
	columnWords = []string{"select", "where", "and", "or", "on", "by", "set", "having", "returning", "when", "then", "else", "not", "distinct", "values", "using"}
	// words that end a table reference instead of naming its alias
	notAlias = []string{"where", "join", "inner", "left", "right", "full", "cross", "natural", "on", "using", "group", "order", "limit", "offset", "set", "values", "select", "union", "except", "intersect", "returning", "window", "having", "lateral", "for", "default", "fetch"}
)

// Complete suggests what fits at byte offset cursor of src.
func (ix *Index) Complete(src string, cursor int) Result {
	cursor = min(max(cursor, 0), len(src))
	start := cursor
	for start > 0 && isWordByte(src[start-1]) {
		start--
	}
	res := Result{Start: start}
	all := lex(src)
	from, to := 0, len(all) // the statement around the cursor
	for i, t := range all {
		if t.kind == 's' || t.kind == 'c' || t.kind == 'q' {
			if t.start < cursor && (cursor < t.end || t.open && cursor <= t.end) {
				return res // inside a string, comment or quoted name
			}
		}
		if t.kind == 'p' && t.text == ";" {
			if t.end <= start {
				from = i + 1
			} else if t.start >= cursor && to == len(all) {
				to = i
			}
		}
	}
	var stmt, before []token
	for _, t := range all[from:to] {
		if t.kind == 'c' {
			continue
		}
		stmt = append(stmt, t)
		if t.end <= start && (t.kind != 'w' || t.start != start) {
			before = append(before, t)
		}
	}
	prefix := src[start:cursor]
	scope := ix.scope(stmt)

	// After a dot: the qualifier's columns, or a schema's relations.
	if n := len(before); n >= 2 && before[n-1].text == "." && before[n-1].end == start {
		q := before[n-2]
		if q.kind != 'w' && q.kind != 'q' {
			return res
		}
		name := q.name()
		for _, s := range scope {
			if s.alias == name || s.alias == "" && s.rel.Name == name {
				res.Items = rank(prefix, columnItems([]*db.Relation{s.rel}))
				return res
			}
		}
		for _, s := range scope {
			if s.rel.Name == name {
				res.Items = rank(prefix, columnItems([]*db.Relation{s.rel}))
				return res
			}
		}
		res.Items = rank(prefix, ix.schemaItems(name))
		return res
	}

	tables := func() []Item { return ix.visibleRelations() }
	columns := func() []Item {
		rels := make([]*db.Relation, len(scope))
		for i, s := range scope {
			rels[i] = s.rel
		}
		return append(columnItems(rels), ix.visibleFunctions()...)
	}
	keywordsOnly := func() []Item { return keywordItems(prefix) }

	var items []Item
	switch {
	case len(before) == 0:
		items = keywordsOnly()
	default:
		p := before[len(before)-1]
		switch {
		case p.is(tableWords...):
			items = tables()
		case p.kind == 'p' && p.text == ",":
			if clause(before).is(tableWords...) {
				items = tables()
			} else {
				items = columns()
			}
		case p.is(columnWords...) || p.kind == 'p' && strings.ContainsAny(p.text, "(=<>+-*/|!%"):
			items = append(columns(), keywordItems(prefix)...)
		default:
			items = keywordsOnly()
		}
	}
	res.Items = rank(prefix, items)
	return res
}

// clause is the last clause keyword before a comma: it tells a FROM list
// from a SELECT list.
func clause(before []token) token {
	depth := 0
	for i := len(before) - 1; i >= 0; i-- {
		t := before[i]
		switch {
		case t.text == ")":
			depth++
		case t.text == "(":
			if depth == 0 {
				return t
			}
			depth--
		case depth == 0 && (t.is(tableWords...) || t.is(columnWords...)):
			return t
		}
	}
	return token{}
}

type scoped struct {
	alias string // "" when the table has none
	rel   *db.Relation
}

// scope finds the tables a statement reads or writes, with their aliases:
// after FROM, JOIN, UPDATE and INTO, and each item of a FROM list.
func (ix *Index) scope(stmt []token) []scoped {
	var out []scoped
	for i := 0; i < len(stmt); i++ {
		if !stmt[i].is("from", "join", "update", "into") {
			continue
		}
		list := stmt[i].is("from")
		j := i + 1
		for j < len(stmt) {
			ref, next := ix.reference(stmt, j)
			if ref.rel != nil {
				out = append(out, ref)
			}
			j = next
			if !list || j >= len(stmt) || stmt[j].text != "," {
				break
			}
			j++
		}
	}
	return out
}

// reference reads [schema.]name [[AS] alias] at stmt[j].
func (ix *Index) reference(stmt []token, j int) (scoped, int) {
	isName := func(k int) bool { return k < len(stmt) && (stmt[k].kind == 'w' || stmt[k].kind == 'q') }
	if !isName(j) || stmt[j].is("only", "lateral") && isName(j+1) {
		if j < len(stmt) && stmt[j].is("only") {
			j++
		} else {
			return scoped{}, j + 1
		}
	}
	schema, name := "", stmt[j].name()
	j++
	if j+1 < len(stmt) && stmt[j].text == "." && isName(j+1) {
		schema, name = name, stmt[j+1].name()
		j += 2
	}
	ref := scoped{rel: ix.relation(schema, name)}
	if j < len(stmt) && stmt[j].is("as") {
		j++
	}
	if isName(j) && !stmt[j].is(notAlias...) {
		ref.alias = stmt[j].name()
		j++
	}
	return ref, j
}

// relation finds schema.name, or name in the search path's first schema
// that has it.
func (ix *Index) relation(schema, name string) *db.Relation {
	var best *db.Relation
	for i := range ix.cat.Relations {
		r := &ix.cat.Relations[i]
		if r.Name != name {
			continue
		}
		if schema != "" {
			if r.Schema == schema {
				return r
			}
			continue
		}
		if p, ok := ix.path[r.Schema]; ok && (best == nil || p < ix.path[best.Schema]) {
			best = r
		}
	}
	return best
}

var kindName = map[byte]string{'r': "table", 'p': "table", 'v': "view", 'm': "view", 'f': "table"}

// visibleRelations are the relations an unqualified name reaches, the
// user's before pg_catalog's, and every schema.
func (ix *Index) visibleRelations() []Item {
	var mine, system []Item
	for _, r := range ix.cat.Relations {
		if _, ok := ix.path[r.Schema]; !ok || !sameRel(ix.relation("", r.Name), r) {
			continue
		}
		it := Item{Label: r.Name, Insert: r.Quoted, Kind: kindName[r.Kind], Detail: r.Schema}
		if r.Schema == "pg_catalog" || r.Schema == "information_schema" {
			system = append(system, it)
		} else {
			mine = append(mine, it)
		}
	}
	out := byKind(mine, "table", "view")
	for _, s := range ix.schemas {
		out = append(out, Item{Label: s, Insert: quoteIdent(s), Kind: "schema"})
	}
	return append(out, byKind(system, "table", "view")...)
}

func sameRel(a *db.Relation, b db.Relation) bool {
	return a != nil && a.Schema == b.Schema && a.Name == b.Name
}

// byKind orders items by the given kinds, keeping their order within each.
func byKind(items []Item, kinds ...string) []Item {
	out := make([]Item, 0, len(items))
	for _, k := range kinds {
		for _, it := range items {
			if it.Kind == k {
				out = append(out, it)
			}
		}
	}
	return out
}

func (ix *Index) visibleFunctions() []Item {
	var out []Item
	for _, f := range ix.cat.Functions {
		if _, ok := ix.path[f.Schema]; ok {
			out = append(out, Item{Label: f.Name, Insert: f.Quoted, Kind: "function", Detail: f.Schema})
		}
	}
	return out
}

// schemaItems are the relations and functions of one schema.
func (ix *Index) schemaItems(schema string) []Item {
	var rels, funcs []Item
	for _, r := range ix.cat.Relations {
		if r.Schema == schema {
			rels = append(rels, Item{Label: r.Name, Insert: r.Quoted, Kind: kindName[r.Kind], Detail: r.Schema})
		}
	}
	for _, f := range ix.cat.Functions {
		if f.Schema == schema {
			funcs = append(funcs, Item{Label: f.Name, Insert: f.Quoted, Kind: "function", Detail: f.Schema})
		}
	}
	return append(byKind(rels, "table", "view"), funcs...)
}

// columnItems lists the relations' columns in table order, each name once.
func columnItems(rels []*db.Relation) []Item {
	var out []Item
	seen := map[string]bool{}
	for _, r := range rels {
		for _, c := range r.Columns {
			if seen[c.Quoted] {
				continue
			}
			seen[c.Quoted] = true
			out = append(out, Item{Label: c.Name, Insert: c.Quoted, Kind: "column", Detail: r.Name + " · " + c.Type})
		}
	}
	return out
}

// rank keeps the items that match prefix: those starting with it first,
// then those containing it, each group in its given order.
// A name offered twice (coalesce, a function and a keyword) is kept once.
func rank(prefix string, items []Item) []Item {
	p := strings.ToLower(strings.Trim(prefix, `"`))
	var starts, inside []Item
	seen := map[string]bool{}
	for _, it := range items {
		l := strings.ToLower(it.Label)
		if seen[strings.ToLower(it.Insert)] {
			continue
		}
		seen[strings.ToLower(it.Insert)] = true
		switch {
		case strings.HasPrefix(l, p):
			if l != p || it.Kind != "keyword" {
				starts = append(starts, it)
			}
		case p != "" && strings.Contains(l, p) && !system(it):
			inside = append(inside, it) // the server's own objects only by prefix: they are many
		}
	}
	out := append(starts, inside...)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func system(it Item) bool {
	return it.Detail == "pg_catalog" || it.Detail == "information_schema" ||
		it.Kind == "schema" && (it.Label == "pg_catalog" || it.Label == "information_schema")
}

// keywordItems are SQL keywords, in the case the prefix is typed in.
func keywordItems(prefix string) []Item {
	upper := strings.IndexFunc(prefix, unicode.IsUpper) >= 0 && strings.IndexFunc(prefix, unicode.IsLower) < 0
	out := make([]Item, len(keywords))
	for i, k := range keywords {
		if upper {
			k = strings.ToUpper(k)
		}
		out[i] = Item{Label: k, Insert: k, Kind: "keyword"}
	}
	return out
}

// quoteIdent quotes a name unless it is a plain lower-case identifier.
func quoteIdent(s string) string {
	plain := s != "" && (s[0] < '0' || s[0] > '9')
	for _, r := range s {
		if r != '_' && (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			plain = false
		}
	}
	if plain && !slices.Contains(keywords, s) {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// keywords, the common ones first within a letter.
var keywords = []string{
	"select", "from", "where", "and", "or", "not", "null", "is", "in", "as", "on",
	"join", "left", "right", "inner", "full", "outer", "cross", "lateral", "using",
	"group", "by", "order", "having", "limit", "offset", "fetch", "distinct", "all",
	"union", "intersect", "except", "with", "recursive", "case", "when", "then", "else", "end",
	"insert", "into", "values", "default", "returning", "update", "set", "delete", "truncate",
	"create", "alter", "drop", "table", "view", "materialized", "index", "schema", "function",
	"if", "exists", "like", "ilike", "between", "asc", "desc", "nulls", "first", "last",
	"true", "false", "cast", "coalesce", "explain", "analyze", "begin", "commit", "rollback",
	"primary", "key", "references", "foreign", "unique", "check", "constraint", "column",
	"add", "rename", "to", "grant", "revoke", "vacuum", "copy", "over", "partition", "window",
	"filter", "any", "some", "array", "interval", "current_date", "current_timestamp", "now",
}
