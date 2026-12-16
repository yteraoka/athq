package gui

import (
	"strings"

	"github.com/yteraoka/athq/internal/core"
)

// catalog is what the catalog tree shows: the databases, listed once, and the
// tables of each database, fetched the first time it is opened. It is only
// touched on the Fyne main goroutine.
type catalog struct {
	databases []string
	tables    map[string][]core.Table
	loading   map[string]bool
	errs      map[string]string
}

func newCatalog() *catalog {
	return &catalog{
		tables:  map[string][]core.Table{},
		loading: map[string]bool{},
		errs:    map[string]string{},
	}
}

// Tree node IDs carry the names they stand for. A NUL cannot occur in a
// database or table name, so it separates them unambiguously.
const (
	kindDatabase    = "d"
	kindTable       = "t"
	kindPlaceholder = "p" // "loading…" or the error under a database
	idSep           = "\x00"
)

func databaseID(db string) string     { return kindDatabase + idSep + db }
func tableID(db, table string) string { return kindTable + idSep + db + idSep + table }
func placeholderID(db string) string  { return kindPlaceholder + idSep + db }
func isDatabaseID(id string) bool     { return strings.HasPrefix(id, kindDatabase+idSep) }
func isTableID(id string) bool        { return strings.HasPrefix(id, kindTable+idSep) }
func splitNodeID(id string) (kind string, names []string) {
	parts := strings.Split(id, idSep)
	return parts[0], parts[1:]
}

// node names the database, and the table when the node is one, of a tree ID.
func node(id string) (db, table string) {
	_, names := splitNodeID(id)
	if len(names) > 0 {
		db = names[0]
	}
	if len(names) > 1 {
		table = names[1]
	}
	return db, table
}

func (c *catalog) children(id string) []string {
	if id == "" {
		ids := make([]string, len(c.databases))
		for i, db := range c.databases {
			ids[i] = databaseID(db)
		}
		return ids
	}
	if !isDatabaseID(id) {
		return nil
	}
	db, _ := node(id)
	tables, ok := c.tables[db]
	if !ok || len(tables) == 0 {
		// Something has to show under an open database that has no tables
		// (yet), or it looks like nothing happened.
		return []string{placeholderID(db)}
	}
	ids := make([]string, len(tables))
	for i, t := range tables {
		ids[i] = tableID(db, t.Name)
	}
	return ids
}

func (c *catalog) isBranch(id string) bool {
	return id == "" || isDatabaseID(id)
}

func (c *catalog) label(id string) string {
	kind, _ := splitNodeID(id)
	db, table := node(id)
	switch kind {
	case kindDatabase:
		return db
	case kindTable:
		return table
	case kindPlaceholder:
		switch {
		case c.errs[db] != "":
			return c.errs[db]
		case c.loading[db]:
			return "loading…"
		default:
			return "(no tables)"
		}
	}
	return id
}

// needsLoad says whether the tables of db have yet to be fetched.
func (c *catalog) needsLoad(db string) bool {
	_, loaded := c.tables[db]
	return !loaded && !c.loading[db]
}

func (c *catalog) setDatabases(names []string) {
	c.databases = names
	c.tables = map[string][]core.Table{}
	c.loading = map[string]bool{}
	c.errs = map[string]string{}
}

func (c *catalog) setTables(db string, tables []core.Table, err error) {
	delete(c.loading, db)
	if err != nil {
		c.errs[db] = err.Error()
		return
	}
	delete(c.errs, db)
	c.tables[db] = tables
}

func (c *catalog) columns(id string) []core.TableColumn {
	if !isTableID(id) {
		return nil
	}
	db, table := node(id)
	for _, t := range c.tables[db] {
		if t.Name == table {
			return t.Columns
		}
	}
	return nil
}

func (c *catalog) hasDatabase(db string) bool {
	for _, name := range c.databases {
		if name == db {
			return true
		}
	}
	return false
}
