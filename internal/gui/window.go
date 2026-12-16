package gui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/yteraoka/athq/internal/core"
)

// DefaultMaxRows is how many rows of a result are fetched for the table.
const DefaultMaxRows = 1000

// shutdownTimeout bounds how long closing the window waits for a running
// query to be stopped on the Athena side.
const shutdownTimeout = 10 * time.Second

// Options are the settings of a window that do not come from the Backend.
type Options struct {
	// Title of the window; "athq" when empty.
	Title string
	// InitialSQL is put in the editor.
	InitialSQL string
	// MaxRows is how many rows of a result are shown; DefaultMaxRows when
	// zero.
	MaxRows int
}

// UI is the main window: the catalog and the columns of the selected table on
// the left, the query editor and the result on the right.
//
// Everything but the Backend calls runs on the Fyne main goroutine; work that
// waits on AWS runs through goFn and hands its outcome back with fyne.Do.
type UI struct {
	win     fyne.Window
	backend Backend
	maxRows int

	// ctx lives as long as the window; every request derives from it.
	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup

	cat         *catalog
	tree        *widget.Tree
	selectedID  string
	columns     []core.TableColumn
	columnList  *widget.List
	insertTable *widget.Button

	header   *widget.Label
	dbSelect *widget.Select

	editor     *widget.Entry
	runButton  *widget.Button
	stopButton *widget.Button

	result   *resultView
	errorBox *widget.Label
	status   *widget.Label

	running   bool
	cancelRun context.CancelFunc
	runState  string
	runStart  time.Time

	// goFn starts background work, and do hands its outcome back to the main
	// goroutine; tick paces the elapsed time shown while a query runs (zero
	// for none). Tests replace them to drive the window step by step.
	goFn func(func())
	do   func(func())
	tick time.Duration
}

// New builds the window. Call Start to begin reading the catalog, then show
// the window.
func New(app fyne.App, backend Backend, opts Options) *UI {
	title := opts.Title
	if title == "" {
		title = "athq"
	}
	maxRows := opts.MaxRows
	if maxRows <= 0 {
		maxRows = DefaultMaxRows
	}
	ctx, stop := context.WithCancel(context.Background())

	u := &UI{
		win:     app.NewWindow(title),
		backend: backend,
		maxRows: maxRows,
		ctx:     ctx,
		stop:    stop,
		cat:     newCatalog(),
		goFn:    func(f func()) { go f() },
		do:      fyne.Do,
		tick:    200 * time.Millisecond,
	}
	u.build(opts.InitialSQL)
	u.win.SetMainMenu(u.mainMenu())
	u.win.Resize(fyne.NewSize(1280, 820))
	u.win.SetOnClosed(u.Shutdown)
	return u
}

// Window is the window to show.
func (u *UI) Window() fyne.Window { return u.win }

// Start reads the databases and the work group in the background.
func (u *UI) Start() {
	u.loadDatabases()
	u.loadOutputSetting()
}

// Shutdown stops a running query, waiting a little for Athena to confirm.
// It is safe to call more than once.
func (u *UI) Shutdown() {
	u.stop()
	done := make(chan struct{})
	go func() {
		u.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(shutdownTimeout):
	}
}

// Warn shows a problem that did not stop anything, such as a history file
// that could not be written. It may be called from any goroutine.
func (u *UI) Warn(err error) {
	u.do(func() { u.setStatus("warning: "+err.Error(), true) })
}

func (u *UI) build(initialSQL string) {
	u.tree = widget.NewTree(u.cat.children, u.cat.isBranch,
		func(bool) fyne.CanvasObject { return widget.NewLabel("") },
		func(id widget.TreeNodeID, _ bool, o fyne.CanvasObject) {
			l := o.(*widget.Label)
			l.Importance = widget.MediumImportance
			if !isDatabaseID(id) && !isTableID(id) {
				l.Importance = widget.LowImportance
			}
			l.SetText(u.cat.label(id))
		})
	u.tree.OnBranchOpened = u.branchOpened
	u.tree.OnSelected = u.nodeSelected

	u.columnList = widget.NewList(
		func() int { return len(u.columns) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, o fyne.CanvasObject) {
			l := o.(*widget.Label)
			c := u.columns[i]
			l.Importance = widget.MediumImportance
			if c.Partition {
				l.Importance = widget.HighImportance
			}
			l.SetText(columnText(c))
		})
	u.columnList.OnSelected = func(i widget.ListItemID) {
		// One click inserts the name; unselecting lets the same column be
		// inserted again.
		if i < len(u.columns) {
			u.insert(core.QuoteIdentifier(u.columns[i].Name))
		}
		u.columnList.UnselectAll()
	}
	u.insertTable = widget.NewButtonWithIcon("Insert", theme.ContentAddIcon(), u.insertSelectedTable)
	u.insertTable.Disable()

	u.header = widget.NewLabel("")
	u.header.Truncation = fyne.TextTruncateEllipsis
	u.dbSelect = widget.NewSelect(nil, u.setDatabase)
	u.dbSelect.PlaceHolder = "(no database)"
	if db := u.backend.Config().Database; db != "" {
		u.dbSelect.SetOptions([]string{db})
		u.dbSelect.Selected = db
	}

	u.editor = widget.NewMultiLineEntry()
	u.editor.TextStyle = fyne.TextStyle{Monospace: true}
	u.editor.SetPlaceHolder("SELECT ...")
	u.editor.SetText(initialSQL)

	u.runButton = widget.NewButtonWithIcon("Run", theme.MediaPlayIcon(), u.RunQuery)
	u.runButton.Importance = widget.HighImportance
	u.stopButton = widget.NewButtonWithIcon("Stop", theme.MediaStopIcon(), u.StopQuery)
	u.stopButton.Disable()

	u.result = newResultView()
	u.errorBox = widget.NewLabel("")
	u.errorBox.Wrapping = fyne.TextWrapWord
	u.errorBox.Importance = widget.DangerImportance
	u.errorBox.Hide()

	u.status = widget.NewLabel("loading the catalog…")
	u.status.Truncation = fyne.TextTruncateEllipsis

	toolbar := container.NewBorder(nil, nil, nil,
		container.NewHBox(widget.NewLabel("Database"), u.dbSelect, u.runButton, u.stopButton),
		u.header)

	columnsPane := container.NewBorder(
		container.NewBorder(nil, nil, nil, u.insertTable, widget.NewLabelWithStyle("Columns", fyne.TextAlignLeading, fyne.TextStyle{Bold: true})),
		nil, nil, nil, u.columnList)
	catalogPane := container.NewBorder(
		widget.NewLabelWithStyle("Catalog", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		nil, nil, nil, u.tree)
	sidebar := container.NewVSplit(catalogPane, columnsPane)
	sidebar.Offset = 0.55

	resultPane := container.NewStack(u.result.table, container.NewVScroll(u.errorBox))
	work := container.NewVSplit(u.editor, resultPane)
	work.Offset = 0.4

	body := container.NewHSplit(sidebar, work)
	body.Offset = 0.24

	u.win.SetContent(container.NewBorder(toolbar, u.status, nil, nil, body))
	u.win.Canvas().Focus(u.editor)
}

// runShortcut is ctrl+enter, or cmd+enter on macOS. It lives in the main menu
// because a focused entry takes every other shortcut for itself.
var runShortcut = &desktop.CustomShortcut{KeyName: fyne.KeyReturn, Modifier: fyne.KeyModifierShortcutDefault}

func (u *UI) mainMenu() *fyne.MainMenu {
	run := fyne.NewMenuItem("Run", u.RunQuery)
	run.Shortcut = runShortcut
	stop := fyne.NewMenuItem("Stop", u.StopQuery)
	reload := fyne.NewMenuItem("Reload the catalog", u.loadDatabases)
	reload.Shortcut = &desktop.CustomShortcut{KeyName: fyne.KeyR, Modifier: fyne.KeyModifierShortcutDefault}
	return fyne.NewMainMenu(fyne.NewMenu("Query", run, stop, fyne.NewMenuItemSeparator(), reload))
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

func (u *UI) setStatus(text string, isError bool) {
	u.status.Importance = widget.MediumImportance
	if isError {
		u.status.Importance = widget.DangerImportance
	}
	u.status.SetText(text)
}

// background runs f through goFn, counted so Shutdown can wait for it.
func (u *UI) background(f func()) {
	u.wg.Add(1)
	u.goFn(func() {
		defer u.wg.Done()
		f()
	})
}

// Catalog

func (u *UI) loadDatabases() {
	b := u.backend
	u.setStatus("loading the catalog…", false)
	u.background(func() {
		names, err := b.DatabaseNames(u.ctx)
		u.do(func() { u.databasesLoaded(names, err) })
	})
}

func (u *UI) databasesLoaded(names []string, err error) {
	if err != nil {
		u.setStatus(err.Error(), true)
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
	if db := u.backend.Config().Database; db != "" && u.cat.hasDatabase(db) {
		u.tree.OpenBranch(databaseID(db))
		u.tree.ScrollTo(databaseID(db))
	}
}

func (u *UI) branchOpened(id widget.TreeNodeID) {
	if !isDatabaseID(id) {
		return
	}
	db, _ := node(id)
	if !u.cat.needsLoad(db) {
		return
	}
	u.cat.loading[db] = true
	u.tree.Refresh()
	b := u.backend
	u.background(func() {
		tables, err := b.Tables(u.ctx, db)
		u.do(func() { u.tablesLoaded(db, tables, err) })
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

// Work group and database

func (u *UI) loadOutputSetting() {
	b := u.backend
	u.showHeader(b.Config(), nil, nil)
	u.background(func() {
		out, err := b.OutputSetting(u.ctx)
		u.do(func() { u.showHeader(b.Config(), &out, err) })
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
		text += "   Results: " + out.Location + "  (the work group overrides " + core.EnvOutputLocation + ")"
	default:
		text += "   Results: " + out.Location
	}
	u.header.SetText(text)
}

// setDatabase switches the database queries run against.
func (u *UI) setDatabase(db string) {
	cfg := u.backend.Config()
	if cfg.Database == db {
		return
	}
	cfg.Database = db
	u.backend = u.backend.WithConfig(cfg)
	if db != "" {
		u.setStatus("queries now run against "+db, false)
	}
}

// Queries

// RunQuery runs the selected text of the editor, or all of it.
func (u *UI) RunQuery() {
	if u.running {
		return
	}
	sql := strings.TrimSpace(u.editor.SelectedText())
	if sql == "" {
		sql = strings.TrimSpace(u.editor.Text)
	}
	if sql == "" {
		u.setStatus("nothing to run", true)
		return
	}

	ctx, cancel := context.WithCancel(u.ctx)
	u.running = true
	u.cancelRun = cancel
	u.runState = string(types.QueryExecutionStateQueued)
	u.runStart = time.Now()
	u.runButton.Disable()
	u.stopButton.Enable()
	u.showRunning()

	b, limit := u.backend, u.maxRows
	done := make(chan struct{})
	if u.tick > 0 {
		go u.tickWhileRunning(done)
	}
	u.background(func() {
		defer close(done)
		qe, err := b.RunStatement(ctx, sql, func(state string, _ time.Duration) {
			u.do(func() {
				if u.running {
					u.runState = state
					u.showRunning()
				}
			})
		})
		var rt *core.ResultTable
		if err == nil {
			rt, err = b.FetchResult(ctx, qe, limit)
		}
		var st core.Stats
		if qe != nil {
			st = b.QueryStats(qe)
		}
		u.do(func() { u.queryDone(qe, st, rt, err) })
	})
}

// StopQuery cancels the running query, which stops it on Athena too.
func (u *UI) StopQuery() {
	if u.running && u.cancelRun != nil {
		u.cancelRun()
		u.setStatus("stopping…", false)
	}
}

func (u *UI) tickWhileRunning(done <-chan struct{}) {
	t := time.NewTicker(u.tick)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			u.do(func() {
				if u.running {
					u.showRunning()
				}
			})
		}
	}
}

func (u *UI) showRunning() {
	u.setStatus(fmt.Sprintf("%s %s", strings.ToLower(u.runState), core.FormatDuration(time.Since(u.runStart))), false)
}

func (u *UI) queryDone(qe *types.QueryExecution, st core.Stats, rt *core.ResultTable, err error) {
	u.running = false
	if u.cancelRun != nil {
		u.cancelRun()
		u.cancelRun = nil
	}
	u.runButton.Enable()
	u.stopButton.Disable()

	if err != nil {
		u.showError(err, qe)
		if errors.Is(err, core.ErrCanceled) {
			u.setStatus("stopped", false)
		} else {
			u.setStatus("the query failed", true)
		}
		return
	}
	u.errorBox.Hide()
	u.result.table.Show()
	u.result.show(rt)
	u.setStatus(statsLine(st, rt), false)
}

func (u *UI) showError(err error, qe *types.QueryExecution) {
	text := err.Error()
	if qe != nil {
		if id := aws.ToString(qe.QueryExecutionId); id != "" {
			text += "\n\nexecution id " + id
		}
	}
	u.result.show(nil)
	u.result.table.Hide()
	u.errorBox.SetText(text)
	u.errorBox.Show()
}
