package athq

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/yteraoka/athq/internal/core"
)

// newService connects to AWS with the configuration from the flags and the
// environment.
func newService(ctx context.Context) (*core.Service, error) {
	return core.New(ctx, coreConfig())
}

// signalContext returns a context that is canceled on SIGINT/SIGTERM so a
// running query can be stopped on the Athena side as well.
func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}
