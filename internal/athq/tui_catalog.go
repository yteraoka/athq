package athq

import (
	"context"

	tea "charm.land/bubbletea/v2"
	"github.com/yteraoka/athq/internal/core"
)

// The catalog is held in memory for the life of the TUI session: databases are
// listed once at start up, and a database's tables are fetched the first time
// it is expanded. ListTableMetadata returns the columns too, so one call per
// database is enough to describe all of its tables.

type tuiDatabase struct {
	name     string
	tables   []core.Table
	expanded bool
	loaded   bool
	loading  bool
	loadErr  string
}

// catalogRow is one visible line of the catalog pane. table is -1 on the line
// of a database itself.
type catalogRow struct {
	db    int
	table int
}

func (r catalogRow) isDatabase() bool { return r.table < 0 }

// catalogRows flattens the expanded tree into the lines to draw.
func catalogRows(databases []tuiDatabase) []catalogRow {
	rows := make([]catalogRow, 0, len(databases))
	for i, db := range databases {
		rows = append(rows, catalogRow{db: i, table: -1})
		if !db.expanded {
			continue
		}
		for j := range db.tables {
			rows = append(rows, catalogRow{db: i, table: j})
		}
	}
	return rows
}

type msgTUIDatabases struct {
	databases []string
	err       error
}

type msgTUITables struct {
	database string
	tables   []core.Table
	err      error
}

func loadDatabasesCmd(ctx context.Context, svc *core.Service) tea.Cmd {
	return func() tea.Msg {
		names, err := svc.DatabaseNames(ctx)
		return msgTUIDatabases{databases: names, err: err}
	}
}

func loadTablesCmd(ctx context.Context, svc *core.Service, database string) tea.Cmd {
	return func() tea.Msg {
		tables, err := svc.Tables(ctx, database)
		return msgTUITables{database: database, tables: tables, err: err}
	}
}
