package gui

import (
	"fmt"

	"fyne.io/fyne/v2/widget"
	"github.com/yteraoka/athq/internal/core"
)

// The catalog pane, the columns pane and the header above them.

func (u *UI) reload() {
	if !u.requireBackend() {
		return
	}
	u.loadDatabases()
	u.loadOutputSetting()
}

// loadDatabases reads the catalog again. Whatever an earlier read still
// returns is ignored, tables included, since it may be of another catalog.
func (u *UI) loadDatabases() {
	b := u.backend
	u.catGen++
	gen := u.catGen
	u.setStatus("loading the catalog…", false)
	u.background(func() {
		names, err := b.DatabaseNames(u.ctx)
		u.do(func() {
			if gen == u.catGen {
				u.databasesLoaded(names, err)
			}
		})
	})
}

func (u *UI) databasesLoaded(names []string, err error) {
	if err != nil {
		u.showProblem(err)
		return
	}
	u.cat.setDatabases(names)
	u.selectedID = ""
	u.showColumns(nil)
	u.tree.UnselectAll()
	u.tree.CloseAllBranches()
	u.tree.Refresh()

	options := names
	if db := u.dbSelect.Selected; db != "" && !u.cat.hasDatabase(db) {
		// Keep a configured database the catalog does not list, so the
		// choice is not silently lost.
		options = append([]string{db}, names...)
	}
	u.dbSelect.SetOptions(options)
	u.setStatus(fmt.Sprintf("%d databases", len(names)), false)

	// Open the database queries run against; it is the one wanted most.
	if db := u.cfg.Database; db != "" && u.cat.hasDatabase(db) {
		u.tree.OpenBranch(databaseID(db))
		u.tree.ScrollTo(databaseID(db))
	}
}

func (u *UI) branchOpened(id widget.TreeNodeID) {
	if !isDatabaseID(id) || u.backend == nil {
		return
	}
	db, _ := node(id)
	if !u.cat.needsLoad(db) {
		return
	}
	u.cat.loading[db] = true
	u.tree.Refresh()
	b, gen := u.backend, u.catGen
	u.background(func() {
		tables, err := b.Tables(u.ctx, db)
		u.do(func() {
			if gen == u.catGen {
				u.tablesLoaded(db, tables, err)
			}
		})
	})
}

func (u *UI) tablesLoaded(db string, tables []core.Table, err error) {
	u.cat.setTables(db, tables, err)
	u.tree.Refresh()
	if err != nil {
		u.setStatus(err.Error(), true)
		return
	}
	u.setStatus(fmt.Sprintf("%d tables in %s", len(tables), db), false)
}

func (u *UI) nodeSelected(id widget.TreeNodeID) {
	switch {
	case isTableID(id):
		u.selectedID = id
		u.showColumns(u.cat.columns(id))
	case isDatabaseID(id):
		// A database shows nothing of its own: selecting it opens or
		// closes it, as clicking the arrow does.
		u.tree.ToggleBranch(id)
		u.tree.UnselectAll()
	default:
		u.tree.UnselectAll()
	}
}

func (u *UI) showColumns(columns []core.TableColumn) {
	u.columns = columns
	u.columnList.UnselectAll()
	u.columnList.Refresh()
	u.columnList.ScrollToTop()
	if isTableID(u.selectedID) {
		u.insertTable.Enable()
	} else {
		u.insertTable.Disable()
	}
}

func columnText(c core.TableColumn) string {
	text := c.Name + "  " + c.Type
	if c.Partition {
		text += "  (partition"
		if c.Projection != "" {
			text += ": " + c.Projection
		}
		text += ")"
	}
	return text
}

func (u *UI) insertSelectedTable() {
	if !isTableID(u.selectedID) {
		return
	}
	db, table := node(u.selectedID)
	u.insert(core.QuoteIdentifier(db) + "." + core.QuoteIdentifier(table))
}

// insert types text at the cursor of the editor, replacing any selection, the
// way typing it would; going through the keyboard path keeps undo working.
func (u *UI) insert(text string) {
	for _, r := range text {
		u.editor.TypedRune(r)
	}
	u.win.Canvas().Focus(u.editor)
}

func (u *UI) loadOutputSetting() {
	b := u.backend
	cfg := b.Config()
	u.hdrGen++
	gen := u.hdrGen
	u.showHeader(cfg, nil, nil)
	u.background(func() {
		out, err := b.OutputSetting(u.ctx)
		u.do(func() {
			if gen == u.hdrGen {
				u.showHeader(cfg, &out, err)
			}
		})
	})
}

// showHeader names the work group and where results go. out is nil while the
// work group is still being read.
func (u *UI) showHeader(cfg core.Config, out *core.OutputSetting, err error) {
	text := "Work group: " + cfg.WorkGroup
	switch {
	case out == nil:
		text += "   Results: …"
	case err != nil:
		if cfg.OutputLocation != "" {
			text += "   Results: " + cfg.OutputLocation
		} else {
			text += "   Results: (unknown: the work group could not be read)"
		}
		u.setStatus(err.Error(), true)
	case out.Location == "":
		text += "   Results: (no location set)"
	case out.Ignored:
		text += "   Results: " + out.Location + "  (the work group overrides the configured location)"
	default:
		text += "   Results: " + out.Location
	}
	u.header.SetText(text)
}

// setDatabase switches the database queries run against, and remembers it
// for the next start.
func (u *UI) setDatabase(db string) {
	if u.cfg.Database == db {
		return
	}
	u.cfg.Database = db
	u.prefs.SetString(prefDatabase, db)
	if u.backend == nil {
		return
	}
	cfg := u.backend.Config()
	cfg.Database = db
	u.backend = u.backend.WithConfig(cfg)
	if db != "" {
		u.setStatus("queries now run against "+db, false)
	}
}
