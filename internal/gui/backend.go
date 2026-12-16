// Package gui is the desktop application of athq, built with Fyne on top of
// internal/core.
package gui

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/service/athena/types"
	"github.com/yteraoka/athq/internal/core"
)

// Backend is the part of core.Service the window uses, so tests can stand in
// for Athena.
type Backend interface {
	Config() core.Config
	// WithConfig returns a Backend that runs with cfg instead, keeping the
	// connection.
	WithConfig(cfg core.Config) Backend

	ListWorkGroups(ctx context.Context) ([]types.WorkGroupSummary, error)
	DatabaseNames(ctx context.Context) ([]string, error)
	Tables(ctx context.Context, db string) ([]core.Table, error)
	OutputSetting(ctx context.Context) (core.OutputSetting, error)

	RunStatement(ctx context.Context, sql string, onProgress core.ProgressFunc) (*types.QueryExecution, error)
	GetQueryExecution(ctx context.Context, id string) (*types.QueryExecution, error)
	FetchResult(ctx context.Context, qe *types.QueryExecution, limit int) (*core.ResultTable, error)
	SaveResult(ctx context.Context, qe *types.QueryExecution, path string) error
	QueryStats(qe *types.QueryExecution) core.Stats
}

// Connector reaches AWS with cfg. warn receives problems that do not fail
// anything, from any goroutine.
type Connector func(ctx context.Context, cfg core.Config, warn func(error)) (Backend, error)

// ConnectAWS is the Connector of the application: a core.Service.
func ConnectAWS(ctx context.Context, cfg core.Config, warn func(error)) (Backend, error) {
	svc, err := core.New(ctx, cfg)
	if err != nil {
		return nil, err
	}
	svc.OnWarning = warn
	return NewBackend(svc), nil
}

// NewBackend adapts a core.Service.
func NewBackend(s *core.Service) Backend { return serviceBackend{s} }

type serviceBackend struct{ *core.Service }

func (b serviceBackend) WithConfig(cfg core.Config) Backend {
	return serviceBackend{b.Service.WithConfig(cfg)}
}
