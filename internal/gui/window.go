package gui

import (
	"context"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/yteraoka/athq/internal/core"
)

// DefaultMaxRows is how many rows of a result are fetched for the table.
const DefaultMaxRows = 1000

// shutdownTimeout bounds how long closing the window waits for a running
// query to be stopped on the Athena side.
const shutdownTimeout = 10 * time.Second

// Options are the settings of a window.
type Options struct {
	// Config is what was asked for on the command line. Fields left empty
	// are taken from the saved settings, then from the environment and the
	// defaults.
	Config core.Config
	// Connect reaches AWS; ConnectAWS when nil.
	Connect Connector
	// InitialSQL is put in the editor.
	InitialSQL string
	// MaxRows is how many rows of a result are shown; DefaultMaxRows when
	// zero.
	MaxRows int
	// Version is shown in the About box.
	Version string
}

// UI is the main window: the catalog and the columns of the selected table on
// the left, the query editor and the result on the right.
//
// Everything but the Backend calls runs on the Fyne main goroutine; work that
// waits on AWS or the disk runs through goFn and hands its outcome back with
// do.
type UI struct {
	app     fyne.App
	win     fyne.Window
	prefs   fyne.Preferences
	connect Connector
	version string
	maxRows int

	// cfg is the configuration asked for, before the environment and the
	// defaults fill it in; backend is nil until connected with it.
	cfg     core.Config
	backend Backend

	// Each counts the requests of its kind, so a reply that has been
	// overtaken by a newer request is dropped.
	connGen, catGen, hdrGen int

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

	// The result on show, with the execution it came from so it can be
	// saved in full, and the cell selected in it.
	result     *resultView
	qe         *types.QueryExecution
	selected   widget.TableCellID
	hasCell    bool
	copyCell   *widget.Button
	copyRow    *widget.Button
	copyAll    *widget.Button
	saveResult *widget.Button
	errorBox   *widget.Label
	status     *widget.Label

	running   bool
	cancelRun context.CancelFunc
	runState  string
	runStart  time.Time

	// What the last saved or opened query was called, so saving it again
	// suggests the same.
	savedName, savedDesc string

	// goFn starts background work, and do hands its outcome back to the main
	// goroutine; tick paces the elapsed time shown while a query runs (zero
	// for none). Tests replace them to drive the window step by step.
	goFn func(func())
	do   func(func())
	tick time.Duration
}

// New builds the window. Call Start to connect and read the catalog, then
// show the window.
func New(app fyne.App, opts Options) *UI {
	maxRows := opts.MaxRows
	if maxRows <= 0 {
		maxRows = DefaultMaxRows
	}
	connect := opts.Connect
	if connect == nil {
		connect = ConnectAWS
	}
	ctx, stop := context.WithCancel(context.Background())

	u := &UI{
		app:     app,
		win:     app.NewWindow("athq"),
		prefs:   app.Preferences(),
		connect: connect,
		version: opts.Version,
		maxRows: maxRows,
		ctx:     ctx,
		stop:    stop,
		cat:     newCatalog(),
		goFn:    func(f func()) { go f() },
		do:      fyne.Do,
		tick:    200 * time.Millisecond,
	}
	u.cfg = withPreferences(opts.Config, u.prefs)
	u.build(opts.InitialSQL)
	u.win.SetMainMenu(u.mainMenu())
	u.win.Canvas().AddShortcut(&fyne.ShortcutCopy{}, func(fyne.Shortcut) { u.CopyCell() })
	u.win.Resize(fyne.NewSize(1280, 820))
	u.win.SetOnClosed(u.Shutdown)
	u.updateTitle()
	return u
}

// Window is the window to show.
func (u *UI) Window() fyne.Window { return u.win }

// Start connects to AWS in the background and then reads the catalog.
func (u *UI) Start() {
	u.connectWith(u.cfg)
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

// connectWith replaces the connection. Whatever an earlier attempt still
// returns is ignored.
func (u *UI) connectWith(cfg core.Config) {
	u.cfg = cfg
	u.backend = nil
	u.connGen++
	gen := u.connGen
	u.updateTitle()
	u.setStatus("connecting…", false)
	connect := u.connect
	u.background(func() {
		b, err := connect(u.ctx, cfg, u.Warn)
		u.do(func() {
			if gen == u.connGen {
				u.connected(b, err)
			}
		})
	})
}

func (u *UI) connected(b Backend, err error) {
	if err != nil {
		u.showProblem(err)
		return
	}
	u.backend = b
	u.loadDatabases()
	u.loadOutputSetting()
}

func (u *UI) updateTitle() {
	title := "athq"
	if u.cfg.Profile != "" {
		title += " — " + u.cfg.Profile
	}
	if u.cfg.Region != "" {
		title += " (" + u.cfg.Region + ")"
	}
	u.win.SetTitle(title)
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
	if db := u.cfg.Database; db != "" {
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
	u.result.table.OnSelected = func(id widget.TableCellID) {
		u.selected, u.hasCell = id, true
		u.updateResultButtons()
	}
	u.result.table.OnUnselected = func(widget.TableCellID) {
		u.hasCell = false
		u.updateResultButtons()
	}
	u.copyCell = widget.NewButtonWithIcon("Cell", theme.ContentCopyIcon(), u.CopyCell)
	u.copyRow = widget.NewButtonWithIcon("Row", theme.ContentCopyIcon(), u.CopyRow)
	u.copyAll = widget.NewButtonWithIcon("All as TSV", theme.ContentCopyIcon(), u.CopyAll)
	u.saveResult = widget.NewButtonWithIcon("Save…", theme.DocumentSaveIcon(), u.ShowSaveResult)
	u.updateResultButtons()

	u.errorBox = widget.NewLabel("")
	u.errorBox.Wrapping = fyne.TextWrapWord
	u.errorBox.Importance = widget.DangerImportance
	u.errorBox.Hide()

	u.status = widget.NewLabel("")
	u.status.Truncation = fyne.TextTruncateEllipsis

	toolbar := container.NewBorder(nil, nil, nil,
		container.NewHBox(widget.NewLabel("Database"), u.dbSelect, u.runButton, u.stopButton),
		u.header)

	columnsPane := container.NewBorder(
		container.NewBorder(nil, nil, nil, u.insertTable, boldLabel("Columns")),
		nil, nil, nil, u.columnList)
	catalogPane := container.NewBorder(boldLabel("Catalog"), nil, nil, nil, u.tree)
	sidebar := container.NewVSplit(catalogPane, columnsPane)
	sidebar.Offset = 0.55

	resultBar := container.NewHBox(boldLabel("Result"), layout.NewSpacer(),
		widget.NewLabel("Copy"), u.copyCell, u.copyRow, u.copyAll, u.saveResult)
	resultPane := container.NewBorder(resultBar, nil, nil, nil,
		container.NewStack(u.result.table, container.NewVScroll(u.errorBox)))
	work := container.NewVSplit(u.editor, resultPane)
	work.Offset = 0.4

	body := container.NewHSplit(sidebar, work)
	body.Offset = 0.24

	u.win.SetContent(container.NewBorder(toolbar, u.status, nil, nil, body))
	u.win.Canvas().Focus(u.editor)
}

func boldLabel(text string) *widget.Label {
	return widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
}

// Shortcuts live in the main menu because a focused entry takes every other
// shortcut for itself. ShortcutDefault is ctrl, or cmd on macOS.
func shortcut(key fyne.KeyName, shift bool) fyne.Shortcut {
	mod := fyne.KeyModifierShortcutDefault
	if shift {
		mod |= fyne.KeyModifierShift
	}
	return &desktop.CustomShortcut{KeyName: key, Modifier: mod}
}

func menuItem(label string, action func(), sc fyne.Shortcut) *fyne.MenuItem {
	item := fyne.NewMenuItem(label, action)
	item.Shortcut = sc
	return item
}

func (u *UI) mainMenu() *fyne.MainMenu {
	file := fyne.NewMenu("File",
		menuItem("Open a saved query…", u.ShowOpenQuery, shortcut(fyne.KeyO, false)),
		menuItem("Save the query…", u.ShowSaveQuery, shortcut(fyne.KeyS, false)),
		fyne.NewMenuItemSeparator(),
		menuItem("Save the result…", u.ShowSaveResult, shortcut(fyne.KeyS, true)),
		fyne.NewMenuItemSeparator(),
		menuItem("Settings…", u.ShowSettings, shortcut(fyne.KeyComma, false)),
	)
	query := fyne.NewMenu("Query",
		menuItem("Run", u.RunQuery, shortcut(fyne.KeyReturn, false)),
		fyne.NewMenuItem("Stop", u.StopQuery),
		fyne.NewMenuItemSeparator(),
		menuItem("History…", u.ShowHistory, shortcut(fyne.KeyH, true)),
		menuItem("Reload the catalog", u.reload, shortcut(fyne.KeyR, false)),
	)
	help := fyne.NewMenu("Help", fyne.NewMenuItem("About athq", u.showAbout))
	return fyne.NewMainMenu(file, query, help)
}

func (u *UI) showAbout() {
	v := u.version
	if v == "" {
		v = "dev"
	}
	dialog.ShowInformation("About athq", "athq "+v+"\nA desktop client for Amazon Athena.", u.win)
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

// requireBackend says whether AWS is reachable, telling the user when not.
func (u *UI) requireBackend() bool {
	if u.backend == nil {
		u.setStatus("not connected: check File › Settings", true)
		return false
	}
	return true
}
