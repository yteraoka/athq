package athq

import (
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/spf13/cobra"
	"github.com/yteraoka/athq/internal/core"
)

var databaseCmd = &cobra.Command{
	Use:     "database",
	Aliases: []string{"db"},
	Short:   "Show databases in the data catalog",
}

var databaseListCmd = &cobra.Command{
	Use:   "list",
	Short: "List databases",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		ctx, stop := signalContext()
		defer stop()

		svc, err := newService(ctx)
		if err != nil {
			return err
		}

		databases, err := svc.ListDatabases(ctx)
		if err != nil {
			return err
		}
		rows := make([][]string, 0, len(databases))
		for _, db := range databases {
			rows = append(rows, []string{
				aws.ToString(db.Name),
				aws.ToString(db.Description),
			})
		}
		return core.RenderTable(cmd.OutOrStdout(), []string{"NAME", "DESCRIPTION"}, rows, nil, terminalWidth(os.Stdout))
	},
}

func init() {
	databaseCmd.AddCommand(databaseListCmd)
	rootCmd.AddCommand(databaseCmd)
}
