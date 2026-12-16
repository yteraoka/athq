package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
)

// ErrCanceled is wrapped by the error of a query that was stopped because its
// context was canceled.
var ErrCanceled = errors.New("interrupted")

// ProgressFunc is told the state of a running query each time it is polled.
type ProgressFunc func(state string, elapsed time.Duration)

// RunStatement starts a query, waits for it to finish and records it in the
// history. onProgress, when not nil, is called while the query is queued or
// running. Canceling ctx stops the query on the Athena side too.
func (s *Service) RunStatement(ctx context.Context, sql string, onProgress ProgressFunc) (*types.QueryExecution, error) {
	in := &athena.StartQueryExecutionInput{
		QueryString: aws.String(sql),
		WorkGroup:   aws.String(s.cfg.WorkGroup),
	}
	if db := s.cfg.Database; db != "" {
		in.QueryExecutionContext = &types.QueryExecutionContext{
			Database: aws.String(db),
			Catalog:  aws.String(s.cfg.Catalog),
		}
	}
	// Without an explicit location the work group setting is used.
	if loc := s.cfg.OutputLocation; loc != "" {
		in.ResultConfiguration = &types.ResultConfiguration{OutputLocation: aws.String(loc)}
	}

	out, err := s.athena.StartQueryExecution(ctx, in)
	if err != nil {
		return nil, fmt.Errorf("failed to start the query: %w", err)
	}
	id := aws.ToString(out.QueryExecutionId)

	qe, waitErr := s.waitForQuery(ctx, id, onProgress)

	entry := HistoryEntry{
		Time:             time.Now(),
		QueryExecutionID: id,
		WorkGroup:        s.cfg.WorkGroup,
		Database:         s.cfg.Database,
		State:            "UNKNOWN",
		Query:            sql,
	}
	if errors.Is(waitErr, ErrCanceled) {
		entry.State = string(types.QueryExecutionStateCancelled)
	}
	if qe != nil {
		if qe.Status != nil {
			entry.State = string(qe.Status.State)
		}
		if qe.Statistics != nil {
			entry.DataScannedInBytes = aws.ToInt64(qe.Statistics.DataScannedInBytes)
		}
	}
	s.recordHistory(entry)

	if waitErr != nil {
		return qe, waitErr
	}
	return qe, nil
}

// GetQueryExecution reads the state of an execution, finished or not.
func (s *Service) GetQueryExecution(ctx context.Context, id string) (*types.QueryExecution, error) {
	out, err := s.athena.GetQueryExecution(ctx, &athena.GetQueryExecutionInput{
		QueryExecutionId: aws.String(id),
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get the query execution %s: %w", id, err)
	}
	if out.QueryExecution == nil {
		return nil, fmt.Errorf("query execution %s not found", id)
	}
	return out.QueryExecution, nil
}

// waitForQuery polls until the query settles. Canceling ctx stops the query on
// the Athena side too.
func (s *Service) waitForQuery(ctx context.Context, id string, onProgress ProgressFunc) (*types.QueryExecution, error) {
	const maxDelay = 2 * time.Second

	start := time.Now()
	delay := 200 * time.Millisecond
	for {
		qe, err := s.GetQueryExecution(ctx, id)
		if err != nil {
			if ctx.Err() != nil {
				return nil, s.stopQuery(id)
			}
			return nil, err
		}
		state := types.QueryExecutionStateQueued
		if qe.Status != nil {
			state = qe.Status.State
		}
		switch state {
		case types.QueryExecutionStateSucceeded:
			return qe, nil
		case types.QueryExecutionStateFailed, types.QueryExecutionStateCancelled:
			return qe, QueryFailure(qe)
		}

		if onProgress != nil {
			onProgress(string(state), time.Since(start))
		}
		select {
		case <-ctx.Done():
			return nil, s.stopQuery(id)
		case <-time.After(delay):
		}
		if delay < maxDelay {
			delay = min(delay*2, maxDelay)
		}
	}
}

// stopQuery cancels the execution on the Athena side. It runs on a fresh
// context because the original one is already canceled.
func (s *Service) stopQuery(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := s.athena.StopQueryExecution(ctx, &athena.StopQueryExecutionInput{
		QueryExecutionId: aws.String(id),
	}); err != nil {
		return fmt.Errorf("%w: failed to stop the query %s: %w", ErrCanceled, id, err)
	}
	return fmt.Errorf("%w: stopped the query %s", ErrCanceled, id)
}

// QueryFailure explains why an execution did not succeed.
func QueryFailure(qe *types.QueryExecution) error {
	if qe == nil || qe.Status == nil {
		return errors.New("the query did not succeed")
	}
	state := strings.ToLower(string(qe.Status.State))
	reason := aws.ToString(qe.Status.StateChangeReason)
	if reason == "" && qe.Status.AthenaError != nil {
		reason = aws.ToString(qe.Status.AthenaError.ErrorMessage)
	}
	if reason == "" {
		return fmt.Errorf("the query %s", state)
	}
	return fmt.Errorf("the query %s: %s", state, reason)
}

// Stats is what an execution cost, for showing next to its result.
type Stats struct {
	State         string
	Elapsed       time.Duration
	ScannedBytes  int64
	EstimatedCost float64
	ExecutionID   string
}

// QueryStats summarizes qe, pricing the scanned bytes at the configured price.
func (s *Service) QueryStats(qe *types.QueryExecution) Stats {
	return StatsOf(qe, s.cfg.PricePerTB)
}

// StatsOf summarizes qe at the given price per TB. A nil qe gives zero Stats.
func StatsOf(qe *types.QueryExecution, pricePerTB float64) Stats {
	if qe == nil {
		return Stats{}
	}
	var st Stats
	if qe.Statistics != nil {
		st.ScannedBytes = aws.ToInt64(qe.Statistics.DataScannedInBytes)
		st.Elapsed = time.Duration(aws.ToInt64(qe.Statistics.TotalExecutionTimeInMillis)) * time.Millisecond
	}
	if qe.Status != nil {
		st.State = string(qe.Status.State)
	}
	st.EstimatedCost = EstimateCost(st.ScannedBytes, pricePerTB)
	st.ExecutionID = aws.ToString(qe.QueryExecutionId)
	return st
}

// ResultLocation is the S3 object Athena wrote the result to, or empty.
func ResultLocation(qe *types.QueryExecution) string {
	if qe == nil || qe.ResultConfiguration == nil {
		return ""
	}
	return aws.ToString(qe.ResultConfiguration.OutputLocation)
}

// FetchResult reads the rows of a finished execution through the API. When
// limit is greater than zero it stops after that many rows.
func (s *Service) FetchResult(ctx context.Context, qe *types.QueryExecution, limit int) (*ResultTable, error) {
	return FetchResults(ctx, s.athena, aws.ToString(qe.QueryExecutionId), qe.StatementType, limit)
}

// WriteResult writes the result of a finished execution to w in format. CSV
// and raw output is the file Athena already wrote to S3, handed over untouched
// so quoting is kept and large results need not be paged through the API;
// limit and width apply to the other formats only (zero for no limit). It
// reports whether rows were left out because of limit.
func (s *Service) WriteResult(ctx context.Context, qe *types.QueryExecution, w io.Writer, format OutputFormat, limit, width int) (truncated bool, err error) {
	if format == FormatCSV || format == FormatRaw {
		if loc := ResultLocation(qe); loc != "" {
			_, err := s.copyS3Object(ctx, loc, w)
			return false, err
		}
	}

	rt, err := s.FetchResult(ctx, qe, limit)
	if err != nil {
		return false, err
	}
	if err := WriteResult(w, rt, format, width); err != nil {
		return false, err
	}
	return rt.Truncated, nil
}

// SaveResult writes every row of a finished execution to path, in the format
// its extension calls for, creating missing parent directories.
func (s *Service) SaveResult(ctx context.Context, qe *types.QueryExecution, path string) error {
	return WithFile(path, func(w io.Writer) error {
		_, err := s.WriteResult(ctx, qe, w, FormatFromPath(path), 0, 0)
		return err
	})
}

// WithFile creates path and runs fn against it, reporting a failure to write
// the file as well as one of fn.
func WithFile(path string, fn func(io.Writer) error) error {
	f, err := CreateFile(path)
	if err != nil {
		return err
	}
	if err := fn(f); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("failed to write %s: %w", path, err)
	}
	return nil
}
