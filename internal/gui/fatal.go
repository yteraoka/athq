package gui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// ShowFatal tells why athq cannot start and quits once it is read. A desktop
// application has no terminal to print to, so this is the only place the
// reason can go.
func ShowFatal(app fyne.App, title string, err error) {
	w := app.NewWindow(title)
	msg := widget.NewLabel(err.Error())
	msg.Wrapping = fyne.TextWrapWord
	quit := widget.NewButton("Quit", app.Quit)
	quit.Importance = widget.HighImportance
	w.SetContent(container.NewBorder(
		widget.NewLabelWithStyle("athq cannot start", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.NewHBox(quit),
		nil, nil,
		container.NewVScroll(msg)))
	w.Resize(fyne.NewSize(520, 240))
	w.ShowAndRun()
}
