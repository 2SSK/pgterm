package edit

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Path is one place in a JSON document: object keys and array indexes, as
// jsonb_set and #- take them.
type Path []string

// Show writes a path for reading: address.city, tags[1].
func (p Path) Show() string {
	var b strings.Builder
	for i, part := range p {
		if isIndex(part) {
			b.WriteString("[" + part + "]")
			continue
		}
		if i > 0 {
			b.WriteByte('.')
		}
		b.WriteString(part)
	}
	return b.String()
}

func isIndex(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil && s != "" && s[0] != '+'
}

// array is the path as a SQL text[]: ARRAY['address', 'city'].
func (p Path) array() string {
	parts := make([]string, len(p))
	for i, part := range p {
		parts[i] = literal([]byte(part))
	}
	return "ARRAY[" + strings.Join(parts, ", ") + "]"
}

// Node is a place in a document and the JSON value there, compact.
type Node struct {
	Path  Path
	Value string
}

// node is a JSON value with object members kept in the document's order.
type node struct {
	keys     []string
	children []*node
	object   bool
	array    bool
	scalar   string // compact JSON of a string, number, true, false, null
}

// Nodes lists every place in a JSON document, in the document's order, each
// member and element after its parent. The root itself is not listed.
func Nodes(doc []byte) ([]Node, error) {
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber() // 1.50 stays 1.50
	root, err := parse(dec)
	if err != nil {
		return nil, fmt.Errorf("not JSON: %w", err)
	}
	var out []Node
	var list func(n *node, path Path)
	list = func(n *node, path Path) {
		for i, child := range n.children {
			p := append(append(Path{}, path...), n.keys[i])
			out = append(out, Node{Path: p, Value: compact(child)})
			list(child, p)
		}
	}
	list(root, nil)
	return out, nil
}

func parse(dec *json.Decoder) (*node, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch tok {
	case json.Delim('{'):
		n := &node{object: true}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			child, err := parse(dec)
			if err != nil {
				return nil, err
			}
			n.keys = append(n.keys, key.(string))
			n.children = append(n.children, child)
		}
		_, err := dec.Token()
		return n, err
	case json.Delim('['):
		n := &node{array: true}
		for i := 0; dec.More(); i++ {
			child, err := parse(dec)
			if err != nil {
				return nil, err
			}
			n.keys = append(n.keys, strconv.Itoa(i))
			n.children = append(n.children, child)
		}
		_, err := dec.Token()
		return n, err
	case json.Delim('}'), json.Delim(']'):
		return nil, errors.New("unexpected end")
	}
	if num, ok := tok.(json.Number); ok {
		return &node{scalar: num.String()}, nil
	}
	b, err := json.Marshal(tok)
	return &node{scalar: string(b)}, err
}

func compact(n *node) string {
	switch {
	case n.object:
		parts := make([]string, len(n.children))
		for i, c := range n.children {
			k, _ := json.Marshal(n.keys[i])
			parts[i] = string(k) + ": " + compact(c)
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case n.array:
		parts := make([]string, len(n.children))
		for i, c := range n.children {
			parts[i] = compact(c)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return n.scalar
}

// JSONValue reads what was typed for a JSON value: valid JSON as it is,
// anything else as a string, so typing app means "app".
func JSONValue(typed string) string {
	t := strings.TrimSpace(typed)
	if json.Valid([]byte(t)) && t != "" {
		return t
	}
	b, _ := json.Marshal(typed)
	return string(b)
}

// JSONSet writes the UPDATE that sets one place in a jsonb cell, leaving
// the rest of the document as it is in the database, so a change made
// meanwhile to another key is kept. It matches the old value of that place
// only: a change to the same place makes it change 0 rows.
func JSONSet(t Target, row [][]byte, path Path, old, value string) (string, error) {
	if old == value {
		return "", ErrUnchanged
	}
	return jsonUpdate(t, row,
		fmt.Sprintf("jsonb_set(%s, %s, %s::jsonb)", t.Column, path.array(), literal([]byte(value))),
		fmt.Sprintf("%s #> %s IS NOT DISTINCT FROM %s::jsonb", t.Column, path.array(), literal([]byte(old))))
}

// JSONDelete writes the UPDATE that removes one place from a jsonb cell
// (#-), guarded by its old value as JSONSet is.
func JSONDelete(t Target, row [][]byte, path Path, old string) (string, error) {
	return jsonUpdate(t, row,
		fmt.Sprintf("%s #- %s", t.Column, path.array()),
		fmt.Sprintf("%s #> %s IS NOT DISTINCT FROM %s::jsonb", t.Column, path.array(), literal([]byte(old))))
}

// JSONAdd writes the UPDATE that adds a key to a jsonb cell. name is the
// key, or a dotted path into objects that exist (hub.slug). It refuses a key
// the document already has, so a value is never replaced unseen; and the
// UPDATE adds it only while the key is still missing, so one added meanwhile
// makes it change 0 rows.
func JSONAdd(t Target, row [][]byte, name, value string) (string, error) {
	if row[t.Col] == nil {
		return "", fmt.Errorf("%s is NULL: edit the whole value instead", t.Column)
	}
	path := Path(strings.Split(name, "."))
	if slices.Contains(path, "") {
		return "", errors.New("name the key: hubUrl, or hub.slug inside an object")
	}
	dec := json.NewDecoder(bytes.NewReader(row[t.Col]))
	dec.UseNumber()
	n, err := parse(dec)
	if err != nil {
		return "", fmt.Errorf("not JSON: %w", err)
	}
	for i, key := range path {
		at := path[:i+1].Show()
		if !n.object {
			if i == 0 {
				return "", fmt.Errorf("%s is not an object: edit the whole value", t.Column)
			}
			return "", fmt.Errorf("%s is not an object", path[:i].Show())
		}
		k := slices.Index(n.keys, key)
		switch {
		case k >= 0 && i == len(path)-1:
			return "", fmt.Errorf("%s exists: pick it in the list", at)
		case k < 0 && i < len(path)-1:
			return "", fmt.Errorf("%s does not exist", at)
		case k >= 0:
			n = n.children[k]
		}
	}
	return jsonUpdate(t, row,
		fmt.Sprintf("jsonb_set(%s, %s, %s::jsonb, true)", t.Column, path.array(), literal([]byte(value))),
		fmt.Sprintf("%s #> %s IS NULL", t.Column, path.array()))
}

func jsonUpdate(t Target, row [][]byte, set, guard string) (string, error) {
	if row[t.Col] == nil {
		return "", fmt.Errorf("%s is NULL: there is no key to change; edit the whole value", t.Column)
	}
	var b strings.Builder
	b.WriteString(ExpectOneRow + "\nUPDATE ")
	if t.Only {
		b.WriteString("ONLY ")
	}
	b.WriteString(t.Table + "\n   SET " + t.Column + " = " + set + "\n")
	if err := writeKeys(&b, t, row); err != nil {
		return "", err
	}
	b.WriteString("   AND " + guard + ";")
	return b.String(), nil
}
