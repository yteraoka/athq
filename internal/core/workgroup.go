package core

import (
	"context"
	"fmt"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
)

// ListWorkGroups returns every work group the credentials can see.
func (s *Service) ListWorkGroups(ctx context.Context) ([]types.WorkGroupSummary, error) {
	pager := athena.NewListWorkGroupsPaginator(s.athena, &athena.ListWorkGroupsInput{})
	var groups []types.WorkGroupSummary
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to list work groups: %w", err)
		}
		groups = append(groups, page.WorkGroups...)
	}
	return groups, nil
}

// GetWorkGroup reads one work group.
func (s *Service) GetWorkGroup(ctx context.Context, name string) (*types.WorkGroup, error) {
	out, err := s.athena.GetWorkGroup(ctx, &athena.GetWorkGroupInput{WorkGroup: aws.String(name)})
	if err != nil {
		return nil, fmt.Errorf("failed to get the work group %s: %w", name, err)
	}
	if out.WorkGroup == nil {
		return nil, fmt.Errorf("work group %s not found", name)
	}
	return out.WorkGroup, nil
}

// OutputSetting is where the results of a query will be written, and what
// decided it. Neither is obvious from the configuration alone: without an
// explicit location the work group's own setting is used, and a work group
// that enforces its configuration ignores the explicit one altogether.
type OutputSetting struct {
	Location string
	// Override says the location is the explicit one from the Config rather
	// than the work group's.
	Override bool
	// Ignored says an explicit location was given but the work group
	// enforces its own, which is the Location.
	Ignored bool
}

// OutputSetting reads the configured work group to tell where results go.
func (s *Service) OutputSetting(ctx context.Context) (OutputSetting, error) {
	wg, err := s.GetWorkGroup(ctx, s.cfg.WorkGroup)
	if err != nil {
		return OutputSetting{}, err
	}
	return ResolveOutputLocation(s.cfg.OutputLocation, wg.Configuration), nil
}

// ResolveOutputLocation works out which of the explicit location and the work
// group configuration wins.
func ResolveOutputLocation(override string, cfg *types.WorkGroupConfiguration) OutputSetting {
	var groupLocation string
	var enforced bool
	if cfg != nil {
		if cfg.ResultConfiguration != nil {
			groupLocation = aws.ToString(cfg.ResultConfiguration.OutputLocation)
		}
		enforced = aws.ToBool(cfg.EnforceWorkGroupConfiguration)
	}

	switch {
	case override != "" && enforced && groupLocation != "":
		return OutputSetting{Location: groupLocation, Ignored: true}
	case override != "":
		return OutputSetting{Location: override, Override: true}
	case groupLocation != "":
		return OutputSetting{Location: groupLocation}
	default:
		return OutputSetting{}
	}
}
