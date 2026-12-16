package core

import (
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
)

func TestQueryFailureUsesTheStateChangeReason(t *testing.T) {
	qe := &types.QueryExecution{Status: &types.QueryExecutionStatus{
		State:             types.QueryExecutionStateFailed,
		StateChangeReason: aws.String("SYNTAX_ERROR: line 1:8 mismatched input"),
	}}
	err := QueryFailure(qe)
	if err == nil {
		t.Fatal("got no error, want one")
	}
	if !strings.Contains(err.Error(), "SYNTAX_ERROR") {
		t.Errorf("got = %q, want it to carry the reason", err)
	}
}

func TestQueryFailureFallsBackToTheAthenaError(t *testing.T) {
	qe := &types.QueryExecution{Status: &types.QueryExecutionStatus{
		State:       types.QueryExecutionStateFailed,
		AthenaError: &types.AthenaError{ErrorMessage: aws.String("table not found")},
	}}
	if err := QueryFailure(qe); err == nil || !strings.Contains(err.Error(), "table not found") {
		t.Errorf("got = %v, want it to carry the Athena error message", err)
	}
}

func TestResultLocationOfAnEmptyExecution(t *testing.T) {
	if got := ResultLocation(nil); got != "" {
		t.Errorf("got = %q, want an empty string", got)
	}
	qe := &types.QueryExecution{ResultConfiguration: &types.ResultConfiguration{
		OutputLocation: aws.String("s3://bucket/key.csv"),
	}}
	if got := ResultLocation(qe); got != "s3://bucket/key.csv" {
		t.Errorf("got = %q, want the output location", got)
	}
}

func TestStatsOfAnExecution(t *testing.T) {
	qe := &types.QueryExecution{
		QueryExecutionId: aws.String("abc-123"),
		Status:           &types.QueryExecutionStatus{State: types.QueryExecutionStateSucceeded},
		Statistics: &types.QueryExecutionStatistics{
			DataScannedInBytes:         aws.Int64(1024 * 1024 * 1024 * 1024),
			TotalExecutionTimeInMillis: aws.Int64(2300),
		},
	}
	got := StatsOf(qe, 5.0)
	want := Stats{
		State:         "SUCCEEDED",
		Elapsed:       2300 * time.Millisecond,
		ScannedBytes:  1024 * 1024 * 1024 * 1024,
		EstimatedCost: 5.0,
		ExecutionID:   "abc-123",
	}
	if got != want {
		t.Errorf("got = %+v, want %+v", got, want)
	}
	if got := StatsOf(nil, 5.0); got != (Stats{}) {
		t.Errorf("nil: got = %+v, want zero Stats", got)
	}
}
