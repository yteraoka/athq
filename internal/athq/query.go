package athq

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/spf13/cobra"
	"github.com/yteraoka/athq/internal/core"
)

// defaultMaxRows is how many result rows are shown when --max-rows is not
// given, both on stdout and in the TUI result pane.
const defaultMaxRows = 100

var queryOpts struct {
	output  string
	file    string
	editor  bool
	format  string
	maxRows int
	id      string
	last    bool
	quiet   bool
	tui     bool
}

var queryCmd = &cobra.Command{
	Use:     "query [SQL]",
	Aliases: []string{"q"},
	Short:   "Run a query and print or save the result",
	Long: `Run a query and print or save the result.

The SQL can be given as an argument, read from a file with --file, written in
$EDITOR with --editor, or piped on stdin. Without --output the result is shown
as a table on stdout; with --output the format follows the file extension
(.csv, .tsv, .json, .jsonl, .txt) unless --format says otherwise.`,
	Example: `  athq q "SELECT * FROM logs LIMIT 10"
  athq q -f query.sql -o result.csv
  athq q -e --db mydb
  echo "SELECT 1" | athq q
  athq q --last -o result.json
  athq q --tui`,
	RunE: runQuery,
}

func init() {
	f := queryCmd.Flags()
	f.StringVarP(&queryOpts.output, "output", "o", "", "write the result to this file instead of stdout")
	f.StringVarP(&queryOpts.file, "file", "f", "", "read the query from this file (- for stdin)")
	f.BoolVarP(&queryOpts.editor, "editor", "e", false, "write the query in $EDITOR")
	f.StringVar(&queryOpts.format, "format", "", "output format: table, csv, tsv, json, jsonl or raw (raw copies the file Athena wrote)")
	f.IntVar(&queryOpts.maxRows, "max-rows", defaultMaxRows, "rows to show on stdout (0 for all)")
	f.StringVar(&queryOpts.id, "id", "", "fetch the result of an existing query execution instead of running one")
	f.BoolVar(&queryOpts.last, "last", false, "fetch the result of the last successful query")
	f.BoolVar(&queryOpts.quiet, "quiet", false, "do not print the execution statistics")
	f.BoolVarP(&queryOpts.tui, "tui", "t", false, "open the interactive browser: table definitions beside the query editor")
	rootCmd.AddCommand(queryCmd)
}

func runQuery(cmd *cobra.Command, args []string) error {
	if queryOpts.id != "" && queryOpts.last {
		return errors.New("--id and --last cannot be used together")
	}
	// Fail on a bad format before anything is sent to AWS.
	format, err := resolveOutputFormat(queryOpts.output, queryOpts.format)
	if err != nil {
		return err
	}

	ctx, stop := signalContext()
	defer stop()

	svc, err := newService(ctx)
	if err != nil {
		return err
	}

	if queryOpts.tui {
		if queryOpts.id != "" || queryOpts.last {
			return errors.New("--tui cannot be combined with --id or --last")
		}
		initial, err := initialTUIQuery(args, queryOpts.file, queryOpts.editor, os.Stdin)
		if err != nil {
			return err
		}
		return runTUI(ctx, svc, initial, queryOpts.maxRows)
	}

	executionID := queryOpts.id
	if queryOpts.last {
		path, err := core.HistoryPath()
		if err != nil {
			return err
		}
		entries, err := core.ReadHistory(path, 0)
		if err != nil {
			return err
		}
		e, ok := core.LastSucceeded(entries)
		if !ok {
			return errors.New("no successful query in the history")
		}
		executionID = e.QueryExecutionID
	}

	var qe *types.QueryExecution
	if executionID != "" {
		if len(args) > 0 || queryOpts.file != "" || queryOpts.editor {
			return errors.New("--id and --last take no query")
		}
		qe, err = svc.GetQueryExecution(ctx, executionID)
		if err != nil {
			return err
		}
		if qe.Status == nil || qe.Status.State != types.QueryExecutionStateSucceeded {
			return core.QueryFailure(qe)
		}
		if !queryOpts.quiet {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "athq: result of execution %s\n", executionID)
		}
	} else {
		sql, err := resolveQuery(args, queryOpts.file, queryOpts.editor, os.Stdin)
		if err != nil {
			return err
		}
		qe, err = runWithProgress(ctx, svc, sql)
		if err != nil {
			return err
		}
		if !queryOpts.quiet {
			printStats(cmd.ErrOrStderr(), svc.QueryStats(qe))
		}
	}

	return emitResults(ctx, svc, cmd.ErrOrStderr(), qe, queryOpts.output, format, queryOpts.maxRows)
}

// resolveOutputFormat picks the format from --format, then from the extension
// of the destination, and finally falls back to the stdout table.
func resolveOutputFormat(dest, formatFlag string) (core.OutputFormat, error) {
	switch {
	case formatFlag != "":
		return core.ParseFormat(formatFlag)
	case dest != "":
		return core.FormatFromPath(dest), nil
	default:
		return core.FormatTable, nil
	}
}

func printStats(w io.Writer, st core.Stats) {
	_, _ = fmt.Fprintf(w, "athq: %s in %s, scanned %s (~$%.4f), execution id %s\n",
		st.State,
		core.FormatDuration(st.Elapsed),
		core.HumanBytes(st.ScannedBytes),
		st.EstimatedCost,
		st.ExecutionID,
	)
}

// runWithProgress runs sql while drawing its state on stderr.
func runWithProgress(ctx context.Context, svc *core.Service, sql string) (*types.QueryExecution, error) {
	p := newStderrProgress()
	defer p.clear()
	return svc.RunStatement(ctx, sql, p.update)
}

// emitResults writes the query result to dest, or to stdout when dest is
// empty, in the requested format.
func emitResults(ctx context.Context, svc *core.Service, notices io.Writer, qe *types.QueryExecution, dest string, format core.OutputFormat, maxRows int) error {
	limit, width := 0, 0
	if format == core.FormatTable && dest == "" {
		limit, width = maxRows, terminalWidth(os.Stdout)
	}
	var truncated bool
	if err := withOutput(dest, func(w io.Writer) error {
		var err error
		truncated, err = svc.WriteResult(ctx, qe, w, format, limit, width)
		return err
	}); err != nil {
		return err
	}
	if truncated {
		_, _ = fmt.Fprintf(notices, "athq: showing the first %d rows (--max-rows 0 for all)\n", limit)
	}
	return nil
}

// withOutput runs fn against dest, or against stdout when dest is empty.
func withOutput(dest string, fn func(io.Writer) error) error {
	if dest == "" {
		return fn(os.Stdout)
	}
	return core.WithFile(dest, fn)
}
