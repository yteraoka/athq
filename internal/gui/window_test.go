package gui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/yteraoka/athq/internal/core"
)

// fakeBackend answers from memory. Its fields are read by the background
// work, so the tests set them before anything runs.
type fakeBackend struct {
	cfg       core.Config
	databases []string
	tables    map[string][]core.Table
	output    core.OutputSetting
	result    *core.ResultTable
	runErr    error
	// block makes RunStatement wait for its context, as a long query does;
	// started is closed once it is waiting.
	block   bool
	started chan struct{}

	// states answers GetQueryExecution: the state of each execution id,
	// SUCCEEDED for any other.
	states map[string]types.QueryExecutionState

	// rec is shared with the backends WithConfig makes.
	rec *recorder
}

type recorder struct {
	mu    sync.Mutex
	runs  []fakeRun
	saves []string // the paths SaveResult wrote
}

type fakeRun struct {
	sql      string
	database string
}

func (f *fakeBackend) Config() core.Config { return f.cfg }

func (f *fakeBackend) WithConfig(cfg core.Config) Backend {
	next := *f
	next.cfg = cfg
	return &next
}

func (f *fakeBackend) ListWorkGroups(context.Context) ([]types.WorkGroupSummary, error) {
	return []types.WorkGroupSummary{{Name: aws.String("primary")}, {Name: aws.String("adhoc")}}, nil
}

func (f *fakeBackend) DatabaseNames(context.Context) ([]string, error) { return f.databases, nil }

func (f *fakeBackend) Tables(_ context.Context, db string) ([]core.Table, error) {
	tables, ok := f.tables[db]
	if !ok {
		return nil, fmt.Errorf("no such database %s", db)
	}
	return tables, nil
}

func (f *fakeBackend) OutputSetting(context.Context) (core.OutputSetting, error) {
	return f.output, nil
}

func (f *fakeBackend) RunStatement(ctx context.Context, sql string, onProgress core.ProgressFunc) (*types.QueryExecution, error) {
	f.rec.mu.Lock()
	f.rec.runs = append(f.rec.runs, fakeRun{sql: sql, database: f.cfg.Database})
	f.rec.mu.Unlock()

	qe := &types.QueryExecution{QueryExecutionId: aws.String("exec-1")}
	if f.block {
		close(f.started)
		<-ctx.Done()
		return nil, fmt.Errorf("%w: stopped the query exec-1", core.ErrCanceled)
	}
	if onProgress != nil {
		onProgress("RUNNING", 0)
	}
	if f.runErr != nil {
		return qe, f.runErr
	}
	return qe, nil
}

func (f *fakeBackend) GetQueryExecution(_ context.Context, id string) (*types.QueryExecution, error) {
	state, ok := f.states[id]
	if !ok {
		state = types.QueryExecutionStateSucceeded
	}
	return &types.QueryExecution{
		QueryExecutionId: aws.String(id),
		Status:           &types.QueryExecutionStatus{State: state, StateChangeReason: aws.String("it broke")},
	}, nil
}

func (f *fakeBackend) SaveResult(_ context.Context, _ *types.QueryExecution, path string) error {
	f.rec.mu.Lock()
	defer f.rec.mu.Unlock()
	f.rec.saves = append(f.rec.saves, path)
	return nil
}

func (f *fakeBackend) FetchResult(context.Context, *types.QueryExecution, int) (*core.ResultTable, error) {
	return f.result, nil
}

func (f *fakeBackend) QueryStats(qe *types.QueryExecution) core.Stats {
	return core.StatsOf(qe, core.DefaultPricePerTB)
}

func (f *fakeBackend) lastRun(t *testing.T) fakeRun {
	t.Helper()
	f.rec.mu.Lock()
	defer f.rec.mu.Unlock()
	if len(f.rec.runs) == 0 {
		t.Fatal("got no query run, want one")
	}
	return f.rec.runs[len(f.rec.runs)-1]
}

func newFake() *fakeBackend {
	return &fakeBackend{
		cfg:       core.Config{WorkGroup: "primary", Database: "analytics"},
		rec:       &recorder{},
		databases: []string{"analytics", "logs"},
		tables: map[string][]core.Table{
			"analytics": {
				{Name: "events", Columns: []core.TableColumn{
					{Name: "event_id", Type: "varchar"},
					{Name: "dt", Type: "string", Partition: true, Projection: "date yyyy/MM/dd"},
				}},
				{Name: "sessions"},
			},
			"logs": {},
		},
		output: core.OutputSetting{Location: "s3://results/"},
		result: &core.ResultTable{
			Columns: []core.Column{{Name: "n", Type: "bigint"}, {Name: "name", Type: "varchar"}},
			Rows: [][]*string{
				{aws.String("1"), aws.String("one")},
				{aws.String("2"), nil},
			},
		},
	}
}

// isolate keeps the developer's environment and files out of a test.
func isolate(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, k := range []string{core.EnvWorkGroup, core.EnvDatabase, core.EnvOutputLocation, core.EnvCatalog, core.EnvPricePerTB, "AWS_PROFILE", "AWS_REGION"} {
		t.Setenv(k, "")
	}
	t.Setenv(core.EnvHistoryFile, filepath.Join(dir, "history.jsonl"))
	t.Setenv(core.EnvSavedQueriesFile, filepath.Join(dir, "queries.jsonl"))
	t.Setenv("AWS_CONFIG_FILE", filepath.Join(dir, "aws-config"))
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", filepath.Join(dir, "aws-credentials"))
}

// connector hands out f, counting the connections it was asked for.
type connector struct {
	f       *fakeBackend
	err     error
	configs []core.Config
}

func (c *connector) connect(_ context.Context, cfg core.Config, _ func(error)) (Backend, error) {
	c.configs = append(c.configs, cfg)
	if c.err != nil {
		return nil, c.err
	}
	return c.f.WithConfig(cfg), nil
}

// newTestUI builds a window whose background work runs synchronously, so
// every action has finished by the time it returns.
func newTestUI(t *testing.T, f *fakeBackend, sql string) *UI {
	t.Helper()
	u, _ := newTestUIWith(t, f, sql, nil)
	return u
}

func newTestUIWith(t *testing.T, f *fakeBackend, sql string, connErr error) (*UI, *connector) {
	t.Helper()
	isolate(t)
	app := test.NewTempApp(t)
	c := &connector{f: f, err: connErr}
	u := New(app, Options{Config: f.cfg, Connect: c.connect, InitialSQL: sql})
	u.goFn = func(f func()) { f() }
	u.tick = 0
	t.Cleanup(u.Shutdown)
	u.Start()
	return u, c
}

// mainLoop stands in for the Fyne main goroutine when background work really
// runs in the background: what it hands back is queued, and the test runs it
// on its own goroutine with drain.
type mainLoop chan func()

func runInBackground(u *UI) mainLoop {
	q := make(mainLoop, 100)
	u.goFn = func(f func()) { go f() }
	u.do = func(f func()) { q <- f }
	return q
}

func (q mainLoop) drain() {
	for {
		select {
		case f := <-q:
			f()
		default:
			return
		}
	}
}

func TestStartListsTheDatabasesAndOpensTheConfiguredOne(t *testing.T) {
	u := newTestUI(t, newFake(), "")

	if got := u.cat.children(""); len(got) != 2 {
		t.Fatalf("got %d databases in the tree, want 2", len(got))
	}
	if !u.tree.IsBranchOpen(databaseID("analytics")) {
		t.Error("got the configured database closed, want it opened")
	}
	if got := u.cat.children(databaseID("analytics")); len(got) != 2 {
		t.Errorf("got %d tables under analytics, want its 2 tables loaded", len(got))
	}
	if u.tree.IsBranchOpen(databaseID("logs")) {
		t.Error("got another database opened, want only the configured one")
	}
	if got := u.dbSelect.Options; strings.Join(got, ",") != "analytics,logs" {
		t.Errorf("database choices: got %v", got)
	}
	if u.dbSelect.Selected != "analytics" {
		t.Errorf("selected database: got %q, want analytics", u.dbSelect.Selected)
	}
	if got := u.header.Text; !strings.Contains(got, "primary") || !strings.Contains(got, "s3://results/") {
		t.Errorf("header: got %q, want the work group and the result location", got)
	}
}

func TestAnEmptyDatabaseSaysSo(t *testing.T) {
	u := newTestUI(t, newFake(), "")
	u.tree.OpenBranch(databaseID("logs"))

	children := u.cat.children(databaseID("logs"))
	if len(children) != 1 || u.cat.label(children[0]) != "(no tables)" {
		t.Errorf("got %v, want a single (no tables) line", children)
	}
}

func TestATableThatCannotBeListedShowsTheError(t *testing.T) {
	f := newFake()
	f.databases = append(f.databases, "secret")
	u := newTestUI(t, f, "")
	u.tree.OpenBranch(databaseID("secret"))

	children := u.cat.children(databaseID("secret"))
	if len(children) != 1 || !strings.Contains(u.cat.label(children[0]), "no such database") {
		t.Errorf("got %v, want the error under the database", children)
	}
	if u.status.Text == "" || !strings.Contains(u.status.Text, "no such database") {
		t.Errorf("status: got %q, want the error", u.status.Text)
	}
}

func TestSelectingATableShowsItsColumns(t *testing.T) {
	u := newTestUI(t, newFake(), "")
	u.tree.Select(tableID("analytics", "events"))

	if len(u.columns) != 2 {
		t.Fatalf("got %d columns, want 2", len(u.columns))
	}
	if got := columnText(u.columns[1]); got != "dt  string  (partition: date yyyy/MM/dd)" {
		t.Errorf("partition column: got %q", got)
	}
	if u.insertTable.Disabled() {
		t.Error("got the insert button disabled, want it enabled for a table")
	}
}

func TestSelectingADatabaseTogglesIt(t *testing.T) {
	u := newTestUI(t, newFake(), "")
	u.tree.Select(databaseID("logs"))

	if !u.tree.IsBranchOpen(databaseID("logs")) {
		t.Error("got the database closed, want selecting it to open it")
	}
	if u.insertTable.Disabled() == false {
		t.Error("got the insert button enabled, want it disabled without a table")
	}
}

func TestClickingAColumnInsertsItsName(t *testing.T) {
	u := newTestUI(t, newFake(), "SELECT  FROM t")
	u.editor.CursorRow, u.editor.CursorColumn = 0, 7
	u.tree.Select(tableID("analytics", "events"))

	u.columnList.Select(0)

	if got := u.editor.Text; got != "SELECT event_id FROM t" {
		t.Errorf("got %q, want the column name at the cursor", got)
	}
}

func TestInsertTableQuotesUnusualNames(t *testing.T) {
	f := newFake()
	f.tables["analytics"] = append(f.tables["analytics"], core.Table{Name: "my-table"})
	u := newTestUI(t, f, "")
	u.tree.Select(tableID("analytics", "my-table"))

	test.Tap(u.insertTable)

	if got := u.editor.Text; got != `analytics."my-table"` {
		t.Errorf("got %q, want the qualified, quoted name", got)
	}
}

func TestRunQueryShowsTheRows(t *testing.T) {
	f := newFake()
	u := newTestUI(t, f, "SELECT 1")

	test.Tap(u.runButton)

	if got := f.lastRun(t); got.sql != "SELECT 1" || got.database != "analytics" {
		t.Errorf("got run %+v, want SELECT 1 against analytics", got)
	}
	if rows, cols := u.result.size(); rows != 2 || cols != 2 {
		t.Errorf("got %dx%d, want 2 rows of 2 columns", rows, cols)
	}
	if text, null := u.result.cellText(1, 1); text != "NULL" || !null {
		t.Errorf("got %q (null=%v), want NULL marked as such", text, null)
	}
	if !strings.HasPrefix(u.status.Text, "2 rows in") {
		t.Errorf("status: got %q, want the row count and the statistics", u.status.Text)
	}
	if u.running || u.runButton.Disabled() || !u.stopButton.Disabled() {
		t.Error("got the query still marked running, want it finished")
	}
	if !u.errorBox.Hidden || u.result.table.Hidden {
		t.Error("got the error shown, want the result table")
	}
}

func TestRunQueryRunsOnlyTheSelection(t *testing.T) {
	f := newFake()
	u := newTestUI(t, f, "SELECT 1;\nSELECT 2")
	// Select the second line the way the keyboard would: shift+end.
	u.editor.CursorRow, u.editor.CursorColumn = 1, 0
	u.editor.KeyDown(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	u.editor.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnd})
	u.editor.KeyUp(&fyne.KeyEvent{Name: desktop.KeyShiftLeft})
	if got := u.editor.SelectedText(); got != "SELECT 2" {
		t.Fatalf("selected %q, want the second line", got)
	}
	u.RunQuery()

	if got := f.lastRun(t).sql; got != "SELECT 2" {
		t.Errorf("got %q, want only the selected statement", got)
	}
}

func TestRunQueryWithNothingToRun(t *testing.T) {
	f := newFake()
	u := newTestUI(t, f, "  \n ")
	u.RunQuery()

	if len(f.rec.runs) != 0 {
		t.Errorf("got %d runs, want none", len(f.rec.runs))
	}
	if u.status.Text != "nothing to run" {
		t.Errorf("status: got %q", u.status.Text)
	}
}

func TestAFailedQueryShowsTheReason(t *testing.T) {
	f := newFake()
	f.runErr = errors.New("the query failed: SYNTAX_ERROR: line 1:8")
	u := newTestUI(t, f, "SELEC 1")
	u.RunQuery()

	if u.errorBox.Hidden || !strings.Contains(u.errorBox.Text, "SYNTAX_ERROR") {
		t.Errorf("got error box %q (hidden=%v), want the reason shown", u.errorBox.Text, u.errorBox.Hidden)
	}
	if !strings.Contains(u.errorBox.Text, "exec-1") {
		t.Errorf("got %q, want the execution id", u.errorBox.Text)
	}
	if !u.result.table.Hidden {
		t.Error("got the result table shown, want it replaced by the error")
	}
}

func TestStopQueryCancelsTheRunningQuery(t *testing.T) {
	f := newFake()
	f.block = true
	f.started = make(chan struct{})
	u := newTestUI(t, f, "SELECT 1")
	loop := runInBackground(u)

	u.RunQuery()
	<-f.started
	if !u.running || u.stopButton.Disabled() {
		t.Fatal("got the query not running, want it running")
	}
	u.StopQuery()
	u.wg.Wait()
	loop.drain()

	if u.running {
		t.Error("got the query still running, want it stopped")
	}
	if u.status.Text != "stopped" {
		t.Errorf("status: got %q, want stopped", u.status.Text)
	}
}

func TestShutdownStopsARunningQuery(t *testing.T) {
	f := newFake()
	f.block = true
	f.started = make(chan struct{})
	u := newTestUI(t, f, "SELECT 1")
	loop := runInBackground(u)

	u.RunQuery()
	<-f.started
	u.Shutdown() // returns only once the query has given up
	loop.drain()

	if u.running {
		t.Error("got the query still running after shutdown")
	}
}

func TestChoosingADatabaseRunsQueriesAgainstIt(t *testing.T) {
	f := newFake()
	u := newTestUI(t, f, "SELECT 1")

	u.dbSelect.SetSelected("logs")
	u.RunQuery()

	if got := f.lastRun(t).database; got != "logs" {
		t.Errorf("got the query run against %q, want logs", got)
	}
}

func TestAConfiguredDatabaseMissingFromTheCatalogStaysSelectable(t *testing.T) {
	f := newFake()
	f.cfg.Database = "elsewhere"
	u := newTestUI(t, f, "")

	if got := strings.Join(u.dbSelect.Options, ","); got != "elsewhere,analytics,logs" {
		t.Errorf("got %q, want the configured database kept first", got)
	}
}

func TestStatsLineMarksATruncatedResult(t *testing.T) {
	rt := &core.ResultTable{Rows: make([][]*string, 3), Truncated: true}
	got := statsLine(core.Stats{ScannedBytes: 2048}, rt)
	if !strings.HasPrefix(got, "3+ rows in") || !strings.Contains(got, "2.00 KiB") {
		t.Errorf("got %q", got)
	}
}
