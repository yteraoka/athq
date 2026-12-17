package core

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
)

// The catalog is read through the API, so none of this runs a query or is
// billed.

// ListDatabases returns the databases of the configured catalog.
func (s *Service) ListDatabases(ctx context.Context) ([]types.Database, error) {
	pager := athena.NewListDatabasesPaginator(s.athena, &athena.ListDatabasesInput{
		CatalogName: aws.String(s.cfg.Catalog),
		WorkGroup:   aws.String(s.cfg.WorkGroup),
	})
	var databases []types.Database
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to list databases: %w", err)
		}
		databases = append(databases, page.DatabaseList...)
	}
	return databases, nil
}

// DatabaseNames returns the names of the databases, sorted.
func (s *Service) DatabaseNames(ctx context.Context) ([]string, error) {
	databases, err := s.ListDatabases(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(databases))
	for _, db := range databases {
		names = append(names, aws.ToString(db.Name))
	}
	sort.Strings(names)
	return names, nil
}

// ListTables reads the table metadata of a database. expression filters the
// whole table name with * as the wildcard (see TablePattern); empty lists
// every table. The result carries the columns and partition keys as well, so
// one call is enough to describe every table in the database.
func (s *Service) ListTables(ctx context.Context, db, expression string) ([]types.TableMetadata, error) {
	in := &athena.ListTableMetadataInput{
		CatalogName:  aws.String(s.cfg.Catalog),
		DatabaseName: aws.String(db),
		WorkGroup:    aws.String(s.cfg.WorkGroup),
	}
	if expression != "" {
		in.Expression = aws.String(expression)
	}

	pager := athena.NewListTableMetadataPaginator(s.athena, in)
	var tables []types.TableMetadata
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to list tables in %s: %w", db, err)
		}
		tables = append(tables, page.TableMetadataList...)
	}
	return tables, nil
}

// GetTableMetadata reads the metadata of one table.
func (s *Service) GetTableMetadata(ctx context.Context, db, table string) (*types.TableMetadata, error) {
	out, err := s.athena.GetTableMetadata(ctx, &athena.GetTableMetadataInput{
		CatalogName:  aws.String(s.cfg.Catalog),
		DatabaseName: aws.String(db),
		TableName:    aws.String(table),
		WorkGroup:    aws.String(s.cfg.WorkGroup),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get the metadata of %s.%s: %w", db, table, err)
	}
	if out.TableMetadata == nil {
		return nil, fmt.Errorf("table %s.%s not found", db, table)
	}
	return out.TableMetadata, nil
}

// Table is a table with the columns to show beside the query editor.
type Table struct {
	Name    string
	Columns []TableColumn
}

// TableColumn is one column of a Table.
type TableColumn struct {
	Name      string
	Type      string
	Comment   string
	Partition bool
	// Projection summarizes the partition's projection configuration, e.g.
	// "date yyyy/MM/dd" or "enum a, b, c". Empty when projection is not
	// enabled for the column, which is the common case for a plain
	// Hive-partitioned table with no format to show.
	Projection string
}

// Tables returns every table of a database with its columns, sorted by name.
func (s *Service) Tables(ctx context.Context, db string) ([]Table, error) {
	metadata, err := s.ListTables(ctx, db, "")
	if err != nil {
		return nil, err
	}
	tables := make([]Table, 0, len(metadata))
	for _, m := range metadata {
		tables = append(tables, Table{
			Name:    aws.ToString(m.Name),
			Columns: TableColumns(m),
		})
	}
	sort.Slice(tables, func(i, j int) bool { return tables[i].Name < tables[j].Name })
	return tables, nil
}

// TableColumns puts the partition keys after the ordinary columns, marked, the
// way SHOW CREATE TABLE presents them.
func TableColumns(m types.TableMetadata) []TableColumn {
	columns := make([]TableColumn, 0, len(m.Columns)+len(m.PartitionKeys))
	for _, c := range m.Columns {
		columns = append(columns, TableColumn{
			Name:    aws.ToString(c.Name),
			Type:    aws.ToString(c.Type),
			Comment: aws.ToString(c.Comment),
		})
	}
	for _, c := range m.PartitionKeys {
		name := aws.ToString(c.Name)
		columns = append(columns, TableColumn{
			Name:       name,
			Type:       aws.ToString(c.Type),
			Comment:    aws.ToString(c.Comment),
			Partition:  true,
			Projection: PartitionProjection(m.Parameters, name),
		})
	}
	return columns
}

// PartitionProjection reads a partition column's projection configuration
// (https://docs.aws.amazon.com/athena/latest/ug/partition-projection-supported-types.html)
// out of the table's parameters and summarizes it, e.g. "date yyyy/MM/dd".
// Most tables do not use projection, in which case this is empty and the
// partition's actual format can only be told from its real values.
func PartitionProjection(params map[string]string, column string) string {
	if params["projection.enabled"] != "true" {
		return ""
	}
	prefix := "projection." + column + "."
	typ := params[prefix+"type"]
	if typ == "" {
		return ""
	}
	switch typ {
	case "date":
		if format := params[prefix+"format"]; format != "" {
			return "date " + format
		}
	case "integer":
		if r := params[prefix+"range"]; r != "" {
			return "integer " + strings.Replace(r, ",", "–", 1)
		}
	case "enum":
		if values := params[prefix+"values"]; values != "" {
			return "enum " + strings.ReplaceAll(values, ",", ", ")
		}
	}
	return typ
}

// TablePattern prepares the filter for ListTables, which matches the whole
// table name with * as the wildcard. A pattern without a wildcard would
// therefore find nothing unless it happened to be the entire name, so it is
// taken as a substring instead.
func TablePattern(s string) string {
	if s == "" || strings.Contains(s, "*") {
		return s
	}
	return "*" + s + "*"
}

// FormatTimestamp renders a catalog timestamp, treating the Unix epoch as
// "never": Glue reports it that way for a table that has not been accessed.
func FormatTimestamp(t *time.Time) string {
	if t == nil || t.Unix() <= 0 {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

var plainIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// QuoteIdentifier leaves ordinary names alone and double quotes anything else,
// which is how Athena's SQL accepts unusual identifiers.
func QuoteIdentifier(s string) string {
	if plainIdentifier.MatchString(s) {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
