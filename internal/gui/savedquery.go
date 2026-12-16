package gui

import (
	"errors"
	"fmt"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"github.com/yteraoka/athq/internal/core"
)

// Saved queries live in the same file the TUI uses, so a query put aside in
// one is there in the other. The file is small and local, so it is read and
// written on the main goroutine.

// ShowSaveQuery asks for a name and saves the editor's query under it.
func (u *UI) ShowSaveQuery() {
	if strings.TrimSpace(u.editor.Text) == "" {
		u.setStatus("nothing to save", true)
		return
	}
	name := widget.NewEntry()
	name.SetText(u.savedName)
	name.SetPlaceHolder("daily active users")
	name.Validator = func(s string) error {
		if strings.TrimSpace(s) == "" {
			return errors.New("a name is needed")
		}
		return nil
	}
	desc := widget.NewEntry()
	desc.SetText(u.savedDesc)
	desc.SetPlaceHolder("what the query answers (optional)")

	items := []*widget.FormItem{
		{Text: "Name", Widget: name, HintText: "a query saved under the same name is replaced"},
		{Text: "Description", Widget: desc},
	}
	d := dialog.NewForm("Save the query", "Save", "Cancel", items, func(ok bool) {
		if ok {
			u.saveQuery(name.Text, desc.Text)
		}
	}, u.win)
	d.Resize(fyne.NewSize(560, 0))
	d.Show()
	u.win.Canvas().Focus(name)
}

func (u *UI) saveQuery(name, desc string) {
	path, err := core.SavedQueriesPath()
	if err != nil {
		u.setStatus(err.Error(), true)
		return
	}
	q := core.SavedQuery{Name: strings.TrimSpace(name), Description: strings.TrimSpace(desc), Query: u.editor.Text}
	replaced, err := core.PutSavedQuery(path, q)
	if err != nil {
		u.setStatus(err.Error(), true)
		return
	}
	u.savedName, u.savedDesc = q.Name, q.Description
	verb := "saved"
	if replaced {
		verb = "replaced"
	}
	u.setStatus(fmt.Sprintf("%s the query %q", verb, q.Name), false)
}

func readSavedQueries() ([]core.SavedQuery, error) {
	path, err := core.SavedQueriesPath()
	if err != nil {
		return nil, err
	}
	return core.ReadSavedQueries(path)
}

// ShowOpenQuery lists the saved queries to pick one for the editor.
func (u *UI) ShowOpenQuery() {
	queries, err := readSavedQueries()
	if err != nil {
		u.setStatus(err.Error(), true)
		return
	}
	if len(queries) == 0 {
		u.setStatus("no saved queries yet: save one with File › Save the query", false)
		return
	}

	preview := widget.NewLabel("")
	preview.Wrapping = fyne.TextWrapWord
	preview.TextStyle = fyne.TextStyle{Monospace: true}
	chosen := -1
	list := widget.NewList(
		func() int { return len(queries) },
		func() fyne.CanvasObject { return widget.NewLabel("") },
		func(i widget.ListItemID, o fyne.CanvasObject) { o.(*widget.Label).SetText(queries[i].Name) })
	list.OnSelected = func(i widget.ListItemID) {
		chosen = i
		preview.SetText(savedQueryPreview(queries[i]))
	}
	split := container.NewHSplit(list, container.NewVScroll(preview))
	split.Offset = 0.32

	d := dialog.NewCustomConfirm("Open a saved query", "Open", "Cancel", split, func(ok bool) {
		if ok && chosen >= 0 {
			u.openSavedQuery(queries[chosen])
		}
	}, u.win)
	d.Resize(fyne.NewSize(860, 520))
	list.Select(0)
	d.Show()
}

func savedQueryPreview(q core.SavedQuery) string {
	var sb strings.Builder
	if q.Description != "" {
		sb.WriteString(q.Description + "\n")
	}
	sb.WriteString("saved " + q.SavedAt.Local().Format("2006-01-02 15:04") + "\n\n")
	sb.WriteString(q.Query)
	return sb.String()
}

// openSavedQuery replaces the editor's text with q.
func (u *UI) openSavedQuery(q core.SavedQuery) {
	u.editor.SetText(q.Query)
	u.savedName, u.savedDesc = q.Name, q.Description
	u.setStatus(fmt.Sprintf("opened %q", q.Name), false)
	u.win.Canvas().Focus(u.editor)
}
