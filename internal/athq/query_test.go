package athq

import (
	"bytes"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/yteraoka/athq/internal/core"
)

func TestResolveOutputFormatPrefersTheFlag(t *testing.T) {
	got, err := resolveOutputFormat("out.csv", "json")
	if err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	if got != core.FormatJSON {
		t.Errorf("got = %v, want %v", got, core.FormatJSON)
	}
}

func TestResolveOutputFormatFollowsTheExtension(t *testing.T) {
	got, err := resolveOutputFormat("out.tsv", "")
	if err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	if got != core.FormatTSV {
		t.Errorf("got = %v, want %v", got, core.FormatTSV)
	}
}

func TestResolveOutputFormatDefaultsToTheTable(t *testing.T) {
	got, err := resolveOutputFormat("", "")
	if err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	if got != core.FormatTable {
		t.Errorf("got = %v, want %v", got, core.FormatTable)
	}
}

func TestResolveOutputFormatRejectsAnUnknownName(t *testing.T) {
	if _, err := resolveOutputFormat("", "parquet"); err == nil {
		t.Error("got no error for an unknown format, want one")
	}
}

func TestPrintStatsShowsTheScannedBytesAndCost(t *testing.T) {
	qe := &types.QueryExecution{
		QueryExecutionId: aws.String("abc-123"),
		Status:           &types.QueryExecutionStatus{State: types.QueryExecutionStateSucceeded},
		Statistics: &types.QueryExecutionStatistics{
			DataScannedInBytes:         aws.Int64(2 * 1024 * 1024 * 1024),
			TotalExecutionTimeInMillis: aws.Int64(2300),
		},
	}
	var buf bytes.Buffer
	printStats(&buf, core.StatsOf(qe, core.DefaultPricePerTB))

	got := buf.String()
	for _, want := range []string{"SUCCEEDED", "2.3s", "2.00 GiB", "abc-123"} {
		if !strings.Contains(got, want) {
			t.Errorf("got = %q, want it to contain %q", got, want)
		}
	}
}
