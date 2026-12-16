package gui

import (
	"fmt"
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/yteraoka/athq/internal/core"
)

const (
	nullText = "NULL"
	// Columns are sized to their content, measured on this many rows, within
	// these bounds; a wider cell is cut with an ellipsis.
	measuredRows   = 200
	minColumnWidth = 48
	maxColumnWidth = 420
)

// resultView is the table the rows of a query are shown in.
type resultView struct {
	table *widget.Table
	rt    *core.ResultTable
}

func newResultView() *resultView {
	v := &resultView{}
	v.table = widget.NewTableWithHeaders(v.size, newCellLabel, v.updateCell)
	v.table.CreateHeader = func() fyne.CanvasObject {
		l := newCellLabel()
		l.(*widget.Label).TextStyle = fyne.TextStyle{Bold: true}
		return l
	}
	v.table.UpdateHeader = v.updateHeader
	return v
}

func newCellLabel() fyne.CanvasObject {
	l := widget.NewLabel("")
	l.Truncation = fyne.TextTruncateEllipsis
	return l
}

func (v *resultView) size() (rows, cols int) {
	if v.rt == nil {
		return 0, 0
	}
	return len(v.rt.Rows), len(v.rt.Columns)
}

// value is the raw value of a cell, nil for SQL NULL or a cell that is not
// there.
func (v *resultView) value(row, col int) *string {
	if v.rt == nil || row < 0 || row >= len(v.rt.Rows) {
		return nil
	}
	return v.rt.Value(v.rt.Rows[row], col)
}

// cellText is what a cell shows, and whether it is SQL NULL.
func (v *resultView) cellText(row, col int) (string, bool) {
	if v.rt == nil || row < 0 || row >= len(v.rt.Rows) {
		return "", false
	}
	val := v.rt.Value(v.rt.Rows[row], col)
	if val == nil {
		return nullText, true
	}
	return core.SanitizeCell(*val), false
}

func (v *resultView) updateCell(id widget.TableCellID, o fyne.CanvasObject) {
	l := o.(*widget.Label)
	text, null := v.cellText(id.Row, id.Col)
	l.Importance = widget.MediumImportance
	if null {
		l.Importance = widget.LowImportance
	}
	l.Alignment = fyne.TextAlignLeading
	if id.Col < len(v.rt.Columns) && core.IsNumericType(v.rt.Columns[id.Col].Type) {
		l.Alignment = fyne.TextAlignTrailing
	}
	l.SetText(text)
}

func (v *resultView) updateHeader(id widget.TableCellID, o fyne.CanvasObject) {
	l := o.(*widget.Label)
	switch {
	case id.Row < 0 && v.rt != nil && id.Col >= 0 && id.Col < len(v.rt.Columns):
		l.Alignment = fyne.TextAlignLeading
		l.SetText(v.rt.Columns[id.Col].Name)
	case id.Col < 0:
		l.Alignment = fyne.TextAlignTrailing
		l.SetText(strconv.Itoa(id.Row + 1))
	default:
		l.SetText("")
	}
}

// show replaces the rows and fits the columns to them.
func (v *resultView) show(rt *core.ResultTable) {
	v.rt = rt
	if rt != nil {
		bold := fyne.TextStyle{Bold: true}
		for col, c := range rt.Columns {
			w := textWidth(c.Name, bold)
			for row := 0; row < len(rt.Rows) && row < measuredRows; row++ {
				text, _ := v.cellText(row, col)
				w = max(w, textWidth(text, fyne.TextStyle{}))
			}
			v.table.SetColumnWidth(col, min(max(w, minColumnWidth), maxColumnWidth))
		}
		// The row numbers on the left.
		v.table.SetColumnWidth(-1, textWidth(strconv.Itoa(max(len(rt.Rows), 1)), bold))
	}
	v.table.UnselectAll()
	v.table.ScrollToTop()
	v.table.ScrollToLeading()
	v.table.Refresh()
}

// textWidth is how wide a label must be to show text whole.
func textWidth(text string, style fyne.TextStyle) float32 {
	size := fyne.MeasureText(text, theme.TextSize(), style)
	return size.Width + 2*theme.InnerPadding() + 2
}

// statsLine summarizes a finished query for the status bar.
func statsLine(st core.Stats, rt *core.ResultTable) string {
	rows, more := 0, ""
	if rt != nil {
		rows = len(rt.Rows)
		if rt.Truncated {
			more = "+"
		}
	}
	return fmt.Sprintf("%d%s rows in %s, scanned %s (~$%.4f)",
		rows, more,
		core.FormatDuration(st.Elapsed),
		core.HumanBytes(st.ScannedBytes),
		st.EstimatedCost,
	)
}
