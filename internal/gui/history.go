package gui

import (
	"fmt"
	"slices"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"github.com/yteraoka/athq/internal/core"
)

// historyLimit is how many of the latest executions the history lists.
const historyLimit = 500

// readHistory returns the latest executions, newest first.
func readHistory() ([]core.HistoryEntry, error) {
	path, err := core.HistoryPath()
	if err != nil {
		return nil, err
	}
	entries, err := core.ReadHistory(path, historyLimit)
	if err != nil {
		return nil, err
	}
	slices.Reverse(entries)
	return entries, nil
}

func historyLine(e core.HistoryEntry) string {
	return fmt.Sprintf("%s  %-9s  %10s  %s",
		e.Time.Local().Format("01-02 15:04"),
		e.State,
		core.HumanBytes(e.DataScannedInBytes),
		core.SummarizeQuery(e.Query))
}

func historyPreview(e core.HistoryEntry) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s  %s\n", e.Time.Local().Format("2006-01-02 15:04:05"), e.State)
	fmt.Fprintf(&sb, "execution id %s\n", e.QueryExecutionID)
	if e.WorkGroup != "" || e.Database != "" {
		fmt.Fprintf(&sb, "work group %s, database %s\n", orDefault(e.WorkGroup, "-"), orDefault(e.Database, "-"))
	}
	fmt.Fprintf(&sb, "scanned %s\n\n%s", core.HumanBytes(e.DataScannedInBytes), e.Query)
	return sb.String()
}

// ShowHistory lists the queries run lately, by this window, the TUI or the
// command line, to open one again or fetch its result.
func (u *UI) ShowHistory() {
	entries, err := readHistory()
	if err != nil {
		u.setStatus(err.Error(), true)
		return
	}
	if len(entries) == 0 {
		u.setStatus("no query history yet", false)
		return
	}

	preview := widget.NewLabel("")
	preview.Wrapping = fyne.TextWrapWord
	preview.TextStyle = fyne.TextStyle{Monospace: true}

	var d *dialog.CustomDialog
	chosen := -1
	open := widget.NewButton("Open in the editor", func() {
		d.Hide()
		u.openHistoryEntry(entries[chosen])
	})
	result := widget.NewButton("Show the result", func() {
		d.Hide()
		u.ShowExecution(entries[chosen].QueryExecutionID)
	})
	result.Importance = widget.HighImportance
	closeButton := widget.NewButton("Close", func() { d.Hide() })

	list := widget.NewList(
		func() int { return len(entries) },
		func() fyne.CanvasObject {
			l := widget.NewLabel("")
			l.TextStyle = fyne.TextStyle{Monospace: true}
			l.Truncation = fyne.TextTruncateEllipsis
			return l
		},
		func(i widget.ListItemID, o fyne.CanvasObject) { o.(*widget.Label).SetText(historyLine(entries[i])) })
	list.OnSelected = func(i widget.ListItemID) {
		chosen = i
		preview.SetText(historyPreview(entries[i]))
		// Only a successful execution has a result to fetch, and only
		// while connected.
		if entries[i].State == "SUCCEEDED" && u.backend != nil && !u.running {
			result.Enable()
		} else {
			result.Disable()
		}
	}

	split := container.NewVSplit(list, container.NewVScroll(preview))
	split.Offset = 0.55
	buttons := container.NewHBox(layout.NewSpacer(), closeButton, open, result)
	d = dialog.NewCustomWithoutButtons("History", container.NewBorder(nil, buttons, nil, nil, split), u.win)
	d.Resize(fyne.NewSize(960, 640))
	list.Select(0)
	d.Show()
}

func (u *UI) openHistoryEntry(e core.HistoryEntry) {
	u.editor.SetText(e.Query)
	u.setStatus("opened the query of "+e.QueryExecutionID, false)
	u.win.Canvas().Focus(u.editor)
}
