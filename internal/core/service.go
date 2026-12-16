package core

import (
	"context"
	"fmt"
	"os"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/athena"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Service runs queries and reads the catalog for one resolved Config. It is
// safe for concurrent use, as the AWS clients it holds are.
type Service struct {
	cfg    Config
	athena *athena.Client
	s3     *s3.Client
	region string

	// OnWarning receives problems that do not fail the operation at hand,
	// such as a history file that cannot be written. Nil prints them on
	// stderr.
	OnWarning func(error)
}

// New loads the AWS configuration and returns a Service for cfg, resolved
// against the environment and the defaults.
func New(ctx context.Context, cfg Config) (*Service, error) {
	cfg = cfg.Resolve()

	var optFns []func(*config.LoadOptions) error
	if cfg.Region != "" {
		optFns = append(optFns, config.WithRegion(cfg.Region))
	}
	if cfg.Profile != "" {
		optFns = append(optFns, config.WithSharedConfigProfile(cfg.Profile))
	}
	awsCfg, err := config.LoadDefaultConfig(ctx, optFns...)
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS config: %w", err)
	}
	return &Service{
		cfg:    cfg,
		athena: athena.NewFromConfig(awsCfg),
		s3:     s3.NewFromConfig(awsCfg),
		region: awsCfg.Region,
	}, nil
}

// Config is the resolved configuration the Service runs with.
func (s *Service) Config() Config { return s.cfg }

// WithConfig returns a Service that shares this one's AWS clients but runs
// with cfg, resolved like New does: switching the work group or the database
// needs no new connection. Region and Profile are taken from this Service,
// since they are fixed by the clients; changing either needs New.
func (s *Service) WithConfig(cfg Config) *Service {
	cfg.Region, cfg.Profile = s.cfg.Region, s.cfg.Profile
	return &Service{
		cfg:       cfg.Resolve(),
		athena:    s.athena,
		s3:        s.s3,
		region:    s.region,
		OnWarning: s.OnWarning,
	}
}

// Region is the AWS region the clients talk to.
func (s *Service) Region() string { return s.region }

func (s *Service) warn(err error) {
	if s.OnWarning != nil {
		s.OnWarning(err)
		return
	}
	fmt.Fprintln(os.Stderr, "athq: warning:", err)
}
