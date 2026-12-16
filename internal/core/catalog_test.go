package core

import (
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
)

func TestPartitionProjectionIsEmptyWhenNotEnabled(t *testing.T) {
	params := map[string]string{
		"projection.dt.type":   "date",
		"projection.dt.format": "yyyy/MM/dd",
	}
	if got := PartitionProjection(params, "dt"); got != "" {
		t.Errorf("got = %q, want empty without projection.enabled=true", got)
	}
}

func TestPartitionProjectionIsEmptyWithoutAColumnType(t *testing.T) {
	params := map[string]string{"projection.enabled": "true"}
	if got := PartitionProjection(params, "dt"); got != "" {
		t.Errorf("got = %q, want empty without a projection type for the column", got)
	}
}

func TestPartitionProjectionDate(t *testing.T) {
	params := map[string]string{
		"projection.enabled":   "true",
		"projection.dt.type":   "date",
		"projection.dt.format": "yyyy/MM/dd",
		"projection.dt.range":  "2020/01/01,NOW",
	}
	if got := PartitionProjection(params, "dt"); got != "date yyyy/MM/dd" {
		t.Errorf("got = %q, want %q", got, "date yyyy/MM/dd")
	}
}

func TestPartitionProjectionDateWithoutAFormatFallsBackToTheType(t *testing.T) {
	params := map[string]string{
		"projection.enabled": "true",
		"projection.dt.type": "date",
	}
	if got := PartitionProjection(params, "dt"); got != "date" {
		t.Errorf("got = %q, want %q", got, "date")
	}
}

func TestPartitionProjectionInteger(t *testing.T) {
	params := map[string]string{
		"projection.enabled":       "true",
		"projection.year.type":     "integer",
		"projection.year.range":    "2020,2030",
		"projection.year.interval": "1",
	}
	if got := PartitionProjection(params, "year"); got != "integer 2020–2030" {
		t.Errorf("got = %q, want %q", got, "integer 2020–2030")
	}
}

func TestPartitionProjectionEnum(t *testing.T) {
	params := map[string]string{
		"projection.enabled":      "true",
		"projection.stage.type":   "enum",
		"projection.stage.values": "dev,staging,prod",
	}
	if got := PartitionProjection(params, "stage"); got != "enum dev, staging, prod" {
		t.Errorf("got = %q, want %q", got, "enum dev, staging, prod")
	}
}

func TestPartitionProjectionInjected(t *testing.T) {
	params := map[string]string{
		"projection.enabled":     "true",
		"projection.custom.type": "injected",
	}
	if got := PartitionProjection(params, "custom"); got != "injected" {
		t.Errorf("got = %q, want %q", got, "injected")
	}
}

func TestPartitionProjectionIsPerColumn(t *testing.T) {
	params := map[string]string{
		"projection.enabled":   "true",
		"projection.dt.type":   "date",
		"projection.dt.format": "yyyy/MM/dd",
	}
	if got := PartitionProjection(params, "other"); got != "" {
		t.Errorf("got = %q, want empty for a column with no projection of its own", got)
	}
}

func TestTableColumnsCarriesTheProjectionOnPartitionKeysOnly(t *testing.T) {
	m := types.TableMetadata{
		Columns: []types.Column{
			{Name: aws.String("event_id"), Type: aws.String("varchar")},
		},
		PartitionKeys: []types.Column{
			{Name: aws.String("dt"), Type: aws.String("string")},
		},
		Parameters: map[string]string{
			"projection.enabled":   "true",
			"projection.dt.type":   "date",
			"projection.dt.format": "yyyy/MM/dd",
		},
	}

	cols := TableColumns(m)
	if len(cols) != 2 {
		t.Fatalf("got %d columns, want 2", len(cols))
	}
	if cols[0].Projection != "" {
		t.Errorf("ordinary column: got projection = %q, want empty", cols[0].Projection)
	}
	if !cols[1].Partition || cols[1].Projection != "date yyyy/MM/dd" {
		t.Errorf("partition column: got partition=%v projection=%q, want true and %q",
			cols[1].Partition, cols[1].Projection, "date yyyy/MM/dd")
	}
}

func TestTableColumnsLeavesTheProjectionEmptyForAPlainHivePartition(t *testing.T) {
	m := types.TableMetadata{
		PartitionKeys: []types.Column{
			{Name: aws.String("dt"), Type: aws.String("string")},
		},
	}

	cols := TableColumns(m)
	if len(cols) != 1 || cols[0].Projection != "" {
		t.Errorf("got = %+v, want a partition column with no projection", cols)
	}
}

func TestQuoteIdentifierLeavesPlainNamesAlone(t *testing.T) {
	if got := QuoteIdentifier("my_table1"); got != "my_table1" {
		t.Errorf("got = %q, want it unquoted", got)
	}
}

func TestQuoteIdentifierQuotesUnusualNames(t *testing.T) {
	if got := QuoteIdentifier("my-table"); got != `"my-table"` {
		t.Errorf("got = %q, want it quoted", got)
	}
	if got := QuoteIdentifier(`we"ird`); got != `"we""ird"` {
		t.Errorf("got = %q, want the inner quote doubled", got)
	}
}

func TestFormatTimestampTreatsTheEpochAsNever(t *testing.T) {
	epoch := time.Unix(0, 0)
	if got := FormatTimestamp(&epoch); got != "" {
		t.Errorf("got = %q, want an empty string", got)
	}
	if got := FormatTimestamp(nil); got != "" {
		t.Errorf("nil: got = %q, want an empty string", got)
	}
	when := time.Date(2026, 8, 22, 10, 30, 0, 0, time.Local)
	if got := FormatTimestamp(&when); got != "2026-08-22 10:30:00" {
		t.Errorf("got = %q, want %q", got, "2026-08-22 10:30:00")
	}
}

func TestTablePatternWrapsAPlainWord(t *testing.T) {
	if got := TablePattern("cloudtrail"); got != "*cloudtrail*" {
		t.Errorf("got = %q, want %q", got, "*cloudtrail*")
	}
	if got := TablePattern("log*"); got != "log*" {
		t.Errorf("a pattern with a wildcard: got = %q, want it unchanged", got)
	}
	if got := TablePattern(""); got != "" {
		t.Errorf("empty: got = %q, want it unchanged", got)
	}
}
