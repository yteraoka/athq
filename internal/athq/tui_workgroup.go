package athq

import (
	"context"

	tea "charm.land/bubbletea/v2"
	"github.com/yteraoka/athq/internal/core"
)

// outputSetting is where the results of a query will be written, and what
// decided it. Neither is obvious from the command line: without
// --output-location the work group's own setting is used, and a work group
// that enforces its configuration ignores the flag altogether.
type outputSetting struct {
	location string
	source   string
}

type msgTUIWorkGroup struct {
	output outputSetting
	err    error
}

func loadWorkGroupCmd(ctx context.Context, svc *core.Service) tea.Cmd {
	return func() tea.Msg {
		out, err := svc.OutputSetting(ctx)
		if err != nil {
			return msgTUIWorkGroup{err: err}
		}
		return msgTUIWorkGroup{output: outputSettingOf(out)}
	}
}

// outputSettingOf labels the location with whatever set it. The work group's
// own location needs no explanation, since the header names the work group
// next to it; the other two cases do.
func outputSettingOf(s core.OutputSetting) outputSetting {
	switch {
	case s.Ignored:
		return outputSetting{location: s.Location, source: outputLocationSource() + " ignored"}
	case s.Override:
		return outputSetting{location: s.Location, source: outputLocationSource()}
	default:
		return outputSetting{location: s.Location}
	}
}

// outputLocationSource names whichever of the two ways set the location, so
// the header can say where the value came from.
func outputLocationSource() string {
	if opts.outputLocation != "" {
		return "--output-location"
	}
	return core.EnvOutputLocation
}
