package athq

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/spf13/cobra"
	"github.com/yteraoka/athq/internal/core"
)

var tableCmd = &cobra.Command{
	Use:     "table",
	Aliases: []string{"tbl"},
	Short:   "Show tables and their definitions",
}

var tableListCmd = &cobra.Command{
	Use:   "list [PATTERN]",
	Short: "List tables in the database",
	Long: `List tables in the database.

PATTERN is matched against the whole table name with * as the wildcard, so
"log*" finds the tables whose name starts with log. A pattern without a
wildcard is looked for anywhere in the name.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, err := requireDatabase()
		if err != nil {
			return err
		}

		ctx, stop := signalContext()
		defer stop()

		svc, err := newService(ctx)
		if err != nil {
			return err
		}

		expression := ""
		if len(args) == 1 {
			expression = core.TablePattern(args[0])
		}
		tables, err := svc.ListTables(ctx, db, expression)
		if err != nil {
			return err
		}

		rows := make([][]string, 0, len(tables))
		for _, t := range tables {
			created := core.FormatTimestamp(t.CreateTime)
			rows = append(rows, []string{
				aws.ToString(t.Name),
				aws.ToString(t.TableType),
				fmt.Sprintf("%d", len(t.Columns)),
				fmt.Sprintf("%d", len(t.PartitionKeys)),
				created,
			})
		}
		return core.RenderTable(cmd.OutOrStdout(),
			[]string{"NAME", "TYPE", "COLUMNS", "PARTITIONS", "CREATED"},
			rows,
			[]bool{false, false, true, true, false},
			terminalWidth(os.Stdout))
	},
}

var tableDescOpts struct {
	metadata bool
}

var tableDescCmd = &cobra.Command{
	Use:     "describe [DATABASE.]TABLE",
	Aliases: []string{"desc"},
	Short:   "Show the DDL of a table",
	Long: `Show the DDL of a table.

By default SHOW CREATE TABLE is run so that Athena's own DDL is printed. With
--metadata the catalog metadata is read through the API instead, which runs no
query.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		db, table, err := splitTableName(args[0])
		if err != nil {
			return err
		}

		ctx, stop := signalContext()
		defer stop()

		svc, err := newService(ctx)
		if err != nil {
			return err
		}

		if tableDescOpts.metadata {
			return describeTableMetadata(ctx, svc, cmd.OutOrStdout(), db, table)
		}

		sql := fmt.Sprintf("SHOW CREATE TABLE %s.%s", core.QuoteIdentifier(db), core.QuoteIdentifier(table))
		qe, err := svc.RunStatement(ctx, sql, nil)
		if err != nil {
			return err
		}
		rt, err := svc.FetchResult(ctx, qe, 0)
		if err != nil {
			return err
		}
		return core.WriteResult(cmd.OutOrStdout(), rt, core.FormatRaw, 0)
	},
}

func describeTableMetadata(ctx context.Context, svc *core.Service, w io.Writer, db, table string) error {
	t, err := svc.GetTableMetadata(ctx, db, table)
	if err != nil {
		return err
	}

	printField(w, "Name", aws.ToString(t.Name))
	printField(w, "Database", db)
	printField(w, "TableType", aws.ToString(t.TableType))
	printField(w, "CreateTime", core.FormatTimestamp(t.CreateTime))
	printField(w, "LastAccessTime", core.FormatTimestamp(t.LastAccessTime))

	width := terminalWidth(os.Stdout)
	if len(t.Columns) > 0 {
		_, _ = fmt.Fprintln(w, "\nColumns:")
		if err := core.RenderTable(w, []string{"NAME", "TYPE", "COMMENT"}, columnRows(t.Columns), nil, width); err != nil {
			return err
		}
	}
	if len(t.PartitionKeys) > 0 {
		_, _ = fmt.Fprintln(w, "\nPartition keys:")
		if err := core.RenderTable(w, []string{"NAME", "TYPE", "COMMENT"}, columnRows(t.PartitionKeys), nil, width); err != nil {
			return err
		}
	}
	if len(t.Parameters) > 0 {
		_, _ = fmt.Fprintln(w, "\nParameters:")
		keys := make([]string, 0, len(t.Parameters))
		for k := range t.Parameters {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		rows := make([][]string, 0, len(keys))
		for _, k := range keys {
			rows = append(rows, []string{k, t.Parameters[k]})
		}
		if err := core.RenderTable(w, []string{"KEY", "VALUE"}, rows, nil, width); err != nil {
			return err
		}
	}
	return nil
}

func columnRows(cols []types.Column) [][]string {
	rows := make([][]string, 0, len(cols))
	for _, c := range cols {
		rows = append(rows, []string{
			aws.ToString(c.Name),
			aws.ToString(c.Type),
			aws.ToString(c.Comment),
		})
	}
	return rows
}

// splitTableName accepts "table" or "database.table" and falls back to the
// configured database.
func splitTableName(arg string) (db, table string, err error) {
	if i := strings.Index(arg, "."); i >= 0 {
		db, table = arg[:i], arg[i+1:]
		if db == "" || table == "" {
			return "", "", fmt.Errorf("invalid table name %q: want [database.]table", arg)
		}
		return db, table, nil
	}
	db, err = requireDatabase()
	if err != nil {
		return "", "", err
	}
	return db, arg, nil
}

func init() {
	tableDescCmd.Flags().BoolVar(&tableDescOpts.metadata, "metadata", false, "read the catalog metadata through the API instead of running SHOW CREATE TABLE")
	tableCmd.AddCommand(tableListCmd, tableDescCmd)
	rootCmd.AddCommand(tableCmd)
}
