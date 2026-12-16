package athq

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/yteraoka/athq/internal/core"
)

var historyOpts struct {
	count int
	full  bool
}

var historyCmd = &cobra.Command{
	Use:     "history",
	Aliases: []string{"hist"},
	Short:   "Show recently run queries",
	Args:    cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		path, err := core.HistoryPath()
		if err != nil {
			return err
		}
		entries, err := core.ReadHistory(path, historyOpts.count)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "no query history yet")
			return nil
		}

		// --full prints each entry as a block so the query can be copied back
		// out unchanged; a table would have to fold it onto one line.
		if historyOpts.full {
			w := cmd.OutOrStdout()
			for i := len(entries) - 1; i >= 0; i-- {
				e := entries[i]
				_, _ = fmt.Fprintf(w, "%s  %s  %s  %s\n%s\n\n",
					e.Time.Local().Format("2006-01-02 15:04:05"),
					e.QueryExecutionID,
					e.State,
					core.HumanBytes(e.DataScannedInBytes),
					e.Query,
				)
			}
			return nil
		}

		headers := []string{"TIME", "EXECUTION ID", "STATE", "SCANNED", "QUERY"}
		rows := make([][]string, 0, len(entries))
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			rows = append(rows, []string{
				e.Time.Local().Format("2006-01-02 15:04:05"),
				e.QueryExecutionID,
				e.State,
				core.HumanBytes(e.DataScannedInBytes),
				core.SummarizeQuery(e.Query),
			})
		}
		return core.RenderTable(cmd.OutOrStdout(), headers, rows, []bool{false, false, false, true, false}, terminalWidth(os.Stdout))
	},
}

func init() {
	historyCmd.Flags().IntVarP(&historyOpts.count, "count", "n", 20, "number of entries to show (0 for all)")
	historyCmd.Flags().BoolVar(&historyOpts.full, "full", false, "print each entry as a block with the full query")
	rootCmd.AddCommand(historyCmd)
}
