package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2/widget"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/yteraoka/athq/internal/core"
)

// Saving and copying results, saved queries and the history.

func TestCopyTheSelectedCellAndRow(t *testing.T) {
	u := newTestUI(t, newFake(), "SELECT 1")
	u.RunQuery()
	if !u.copyCell.Disabled() {
		t.Error("got Copy cell enabled without a selection")
	}

	u.result.table.Select(widget.TableCellID{Row: 0, Col: 1})
	u.CopyCell()
	if got := u.app.Clipboard().Content(); got != "one" {
		t.Errorf("cell: got %q, want one", got)
	}

	u.result.table.Select(widget.TableCellID{Row: 1, Col: 1})
	u.CopyCell()
	if got := u.app.Clipboard().Content(); got != "" {
		t.Errorf("NULL cell: got %q, want nothing", got)
	}

	u.CopyRow()
	if got := u.app.Clipboard().Content(); got != "2\t" {
		t.Errorf("row: got %q, want the values separated by a tab", got)
	}
}

func TestCopyAllAsTSV(t *testing.T) {
	u := newTestUI(t, newFake(), "SELECT 1")
	u.RunQuery()
	u.CopyAll()

	want := "n\tname\n1\tone\n2\t\n"
	if got := u.app.Clipboard().Content(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSaveTheResult(t *testing.T) {
	f := newFake()
	u := newTestUI(t, f, "SELECT 1")
	if !u.saveResult.Disabled() {
		t.Error("got Save enabled before any result")
	}
	u.RunQuery()
	if u.saveResult.Disabled() {
		t.Fatal("got Save disabled with a result on show")
	}

	path := filepath.Join(t.TempDir(), "out.json")
	u.saveResultTo(path)

	if len(f.rec.saves) != 1 || f.rec.saves[0] != path {
		t.Errorf("got saves %v, want %s", f.rec.saves, path)
	}
	if !strings.Contains(u.status.Text, "json") {
		t.Errorf("status: got %q, want the format named", u.status.Text)
	}
}

func TestAFailedQueryLeavesNothingToSave(t *testing.T) {
	f := newFake()
	u := newTestUI(t, f, "SELECT 1")
	u.RunQuery()
	f.rec.runs = nil
	u.backend.(*fakeBackend).runErr = os.ErrInvalid

	u.RunQuery()

	if !u.saveResult.Disabled() || u.qe != nil {
		t.Error("got the earlier result still savable after a failure")
	}
}

func TestSaveAndOpenAQuery(t *testing.T) {
	u := newTestUI(t, newFake(), "SELECT * FROM events")
	u.saveQuery("  events ", " all of them ")

	queries, err := readSavedQueries()
	if err != nil {
		t.Fatal(err)
	}
	if len(queries) != 1 || queries[0].Name != "events" || queries[0].Description != "all of them" {
		t.Fatalf("got %+v, want one trimmed entry", queries)
	}

	u.editor.SetText("something else")
	u.openSavedQuery(queries[0])
	if u.editor.Text != "SELECT * FROM events" {
		t.Errorf("editor: got %q", u.editor.Text)
	}

	// Saving again suggests, and with the same name replaces, the entry.
	u.saveQuery(u.savedName, u.savedDesc)
	if !strings.HasPrefix(u.status.Text, "replaced") {
		t.Errorf("status: got %q, want the entry replaced", u.status.Text)
	}
}

func TestSaveAndOpenDialogs(t *testing.T) {
	u := newTestUI(t, newFake(), "SELECT 1")

	u.ShowOpenQuery()
	if u.win.Canvas().Overlays().Top() != nil {
		t.Error("got a dialog with no saved queries, want only the status")
	}

	u.ShowSaveQuery()
	if u.win.Canvas().Overlays().Top() == nil {
		t.Fatal("got no save dialog")
	}
	u.win.Canvas().Overlays().Top().Hide()
	u.win.Canvas().Overlays().Remove(u.win.Canvas().Overlays().Top())

	u.saveQuery("q", "")
	u.ShowOpenQuery()
	if u.win.Canvas().Overlays().Top() == nil {
		t.Error("got no open dialog with a saved query")
	}
}

func TestHistoryIsNewestFirst(t *testing.T) {
	isolate(t)
	path, _ := core.HistoryPath()
	for i, q := range []string{"SELECT 1", "SELECT 2"} {
		e := core.HistoryEntry{Time: time.Unix(int64(1000+i), 0), QueryExecutionID: q, State: "SUCCEEDED", Query: q}
		if err := core.AppendHistory(path, e); err != nil {
			t.Fatal(err)
		}
	}

	entries, err := readHistory()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Query != "SELECT 2" {
		t.Errorf("got %+v, want the latest first", entries)
	}
	if line := historyLine(entries[0]); !strings.Contains(line, "SUCCEEDED") || !strings.Contains(line, "SELECT 2") {
		t.Errorf("line: got %q", line)
	}
}

func TestShowHistoryOpensADialog(t *testing.T) {
	u := newTestUI(t, newFake(), "")
	u.ShowHistory()
	if u.win.Canvas().Overlays().Top() != nil {
		t.Error("got a dialog with no history, want only the status")
	}

	path, _ := core.HistoryPath()
	_ = core.AppendHistory(path, core.HistoryEntry{QueryExecutionID: "x", State: "SUCCEEDED", Query: "SELECT 1"})
	u.ShowHistory()
	if u.win.Canvas().Overlays().Top() == nil {
		t.Error("got no history dialog")
	}
}

func TestShowExecutionFetchesAnEarlierResult(t *testing.T) {
	f := newFake()
	u := newTestUI(t, f, "")

	u.ShowExecution("old-1")

	if rows, _ := u.result.size(); rows != 2 {
		t.Errorf("got %d rows, want the result fetched", rows)
	}
	if u.qe == nil || *u.qe.QueryExecutionId != "old-1" {
		t.Error("got the execution not kept, want it for saving")
	}
	if len(f.rec.runs) != 0 {
		t.Errorf("got %d queries run, want none: the result exists", len(f.rec.runs))
	}
}

func TestShowExecutionOfAFailedQuery(t *testing.T) {
	f := newFake()
	f.states = map[string]types.QueryExecutionState{"bad": types.QueryExecutionStateFailed}
	u := newTestUI(t, f, "")

	u.ShowExecution("bad")

	if u.errorBox.Hidden || !strings.Contains(u.errorBox.Text, "it broke") {
		t.Errorf("got %q, want the reason it failed", u.errorBox.Text)
	}
}
