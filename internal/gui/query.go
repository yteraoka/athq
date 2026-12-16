package gui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/yteraoka/athq/internal/core"
)

// RunQuery runs the selected text of the editor, or all of it.
func (u *UI) RunQuery() {
	if u.running || !u.requireBackend() {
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
	u.startWork(func(ctx context.Context, b Backend, progress core.ProgressFunc) (*types.QueryExecution, error) {
		return b.RunStatement(ctx, sql, progress)
	})
}

// ShowExecution fetches the result of an earlier execution, as
// `athq query --id` does.
func (u *UI) ShowExecution(id string) {
	if u.running || !u.requireBackend() {
		return
	}
	u.startWork(func(ctx context.Context, b Backend, _ core.ProgressFunc) (*types.QueryExecution, error) {
		qe, err := b.GetQueryExecution(ctx, id)
		if err != nil {
			return nil, err
		}
		if qe.Status == nil || qe.Status.State != types.QueryExecutionStateSucceeded {
			return qe, core.QueryFailure(qe)
		}
		return qe, nil
	})
}

// startWork runs exec in the background as the running query, then fetches
// the rows of the execution it returns and shows them.
func (u *UI) startWork(exec func(context.Context, Backend, core.ProgressFunc) (*types.QueryExecution, error)) {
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
		qe, err := exec(ctx, b, func(state string, _ time.Duration) {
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
	u.qe = qe
	u.hasCell = false
	u.errorBox.Hide()
	u.result.table.Show()
	u.result.show(rt)
	u.updateResultButtons()
	u.setStatus(statsLine(st, rt), false)
}

// showError puts an error where the result would be, with the execution it
// belongs to.
func (u *UI) showError(err error, qe *types.QueryExecution) {
	text := explain(err, u.cfg.Profile)
	if qe != nil {
		if id := aws.ToString(qe.QueryExecutionId); id != "" {
			text += "\n\nexecution id " + id
		}
	}
	u.qe = nil
	u.hasCell = false
	u.result.show(nil)
	u.result.table.Hide()
	u.errorBox.SetText(text)
	u.errorBox.Show()
	u.updateResultButtons()
}

// showProblem is showError for what goes wrong outside a query, such as
// connecting or reading the catalog.
func (u *UI) showProblem(err error) {
	u.showError(err, nil)
	u.setStatus(firstLine(err.Error()), true)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// The result toolbar.

func (u *UI) updateResultButtons() {
	rows, _ := u.result.size()
	setEnabled(u.hasCell, u.copyCell, u.copyRow)
	setEnabled(rows > 0, u.copyAll)
	setEnabled(u.qe != nil, u.saveResult)
}

func setEnabled(on bool, ws ...fyne.Disableable) {
	for _, w := range ws {
		if on {
			w.Enable()
		} else {
			w.Disable()
		}
	}
}

// CopyCell copies the value of the selected cell; NULL copies as nothing.
func (u *UI) CopyCell() {
	if !u.hasCell {
		return
	}
	v := u.result.value(u.selected.Row, u.selected.Col)
	u.copy(aws.ToString(v), "the cell")
}

// CopyRow copies the selected row, its values separated by tabs.
func (u *UI) CopyRow() {
	if !u.hasCell || u.result.rt == nil {
		return
	}
	cells := make([]string, len(u.result.rt.Columns))
	for i := range cells {
		cells[i] = aws.ToString(u.result.value(u.selected.Row, i))
	}
	u.copy(strings.Join(cells, "\t"), "the row")
}

// CopyAll copies the rows on show as TSV with a header line, ready to paste
// into a spreadsheet.
func (u *UI) CopyAll() {
	if u.result.rt == nil {
		return
	}
	var sb strings.Builder
	if err := core.WriteResult(&sb, u.result.rt, core.FormatTSV, 0); err != nil {
		u.setStatus(err.Error(), true)
		return
	}
	u.copy(sb.String(), fmt.Sprintf("%d rows", len(u.result.rt.Rows)))
}

func (u *UI) copy(text, what string) {
	u.app.Clipboard().SetContent(text)
	u.setStatus("copied "+what, false)
}

// ShowSaveResult asks where to save the whole result. The format follows the
// extension of the name given, as with `athq query -o`.
func (u *UI) ShowSaveResult() {
	if u.qe == nil {
		u.setStatus("no result to save", true)
		return
	}
	d := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
		if err != nil {
			u.setStatus(err.Error(), true)
			return
		}
		if w == nil {
			return // canceled
		}
		path := w.URI().Path()
		// The dialog creates the file; SaveResult writes it anew.
		_ = w.Close()
		u.saveResultTo(path)
	}, u.win)
	d.SetFileName("result.csv")
	d.Resize(fyne.NewSize(820, 560))
	d.Show()
}

// saveResultTo writes every row of the result on show to path, not just the
// ones in the table.
func (u *UI) saveResultTo(path string) {
	if u.qe == nil || !u.requireBackend() {
		return
	}
	b, qe := u.backend, u.qe
	u.setStatus("saving the result…", false)
	u.background(func() {
		err := b.SaveResult(u.ctx, qe, path)
		u.do(func() {
			if err != nil {
				u.setStatus(err.Error(), true)
				return
			}
			u.setStatus(fmt.Sprintf("saved the result to %s (%s)", path, core.FormatFromPath(path)), false)
		})
	})
}
