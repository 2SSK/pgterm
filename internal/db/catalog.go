package db

import (
	"context"
	"strings"
)

// Catalog is what completion knows about the database: the relations a
// user can see with their columns, the functions, and the search path.
// Names come with the server's quote_ident form, so inserting one is
// always valid SQL.
type Catalog struct {
	Relations  []Relation
	Functions  []Function
	SearchPath []string // schemas an unqualified name is looked up in, pg_catalog included
}

// Relation is a table, view, materialized view or foreign table.
type Relation struct {
	Schema, Name string
	Quoted       string // quote_ident(name)
	Kind         byte   // pg_class.relkind
	Columns      []CatalogColumn
}

// CatalogColumn is a column of a Relation, in table order.
type CatalogColumn struct {
	Name, Quoted, Type string
}

// Function is a function or aggregate name; overloads are one entry.
type Function struct {
	Schema, Name, Quoted string
}

// Catalog reads the catalog for completion. Only schemas the user may use
// are read, and never pg_toast or other sessions' temp schemas.
func (db *DB) Catalog(ctx context.Context) (Catalog, error) {
	var c Catalog
	res, err := db.Query(ctx, `SELECT n.nspname, c.relname, quote_ident(c.relname), c.relkind,
       a.attname, quote_ident(a.attname), format_type(a.atttypid, a.atttypmod)
  FROM pg_catalog.pg_class c
  JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
  LEFT JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
 WHERE c.relkind IN ('r', 'p', 'v', 'm', 'f')
   AND n.nspname <> 'pg_toast' AND n.nspname NOT LIKE 'pg\_temp\_%' AND n.nspname NOT LIKE 'pg\_toast\_temp\_%'
   AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
 ORDER BY n.nspname, c.relname, a.attnum`, 0)
	if err != nil {
		return c, err
	}
	for _, row := range res.Rows {
		schema, name := string(row[0]), string(row[1])
		n := len(c.Relations)
		if n == 0 || c.Relations[n-1].Schema != schema || c.Relations[n-1].Name != name {
			c.Relations = append(c.Relations, Relation{Schema: schema, Name: name, Quoted: string(row[2]), Kind: row[3][0]})
			n++
		}
		if row[4] != nil {
			r := &c.Relations[n-1]
			r.Columns = append(r.Columns, CatalogColumn{Name: string(row[4]), Quoted: string(row[5]), Type: string(row[6])})
		}
	}
	res, err = db.Query(ctx, `SELECT DISTINCT n.nspname, p.proname, quote_ident(p.proname)
  FROM pg_catalog.pg_proc p
  JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
 WHERE p.prokind IN ('f', 'a', 'w')
   AND n.nspname <> 'pg_toast' AND n.nspname NOT LIKE 'pg\_temp\_%'
   AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
 ORDER BY 1, 2`, 0)
	if err != nil {
		return c, err
	}
	for _, row := range res.Rows {
		c.Functions = append(c.Functions, Function{Schema: string(row[0]), Name: string(row[1]), Quoted: string(row[2])})
	}
	res, err = db.Query(ctx, `SELECT array_to_string(pg_catalog.current_schemas(true), ',')`, 0)
	if err != nil {
		return c, err
	}
	if len(res.Rows) == 1 && res.Rows[0][0] != nil {
		c.SearchPath = strings.Split(string(res.Rows[0][0]), ",")
	}
	return c, nil
}
