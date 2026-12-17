// Package core is what athq does with Athena, S3 and its own files, kept
// apart from any user interface: the command line, the terminal browser and
// the desktop application are all built on it.
package core

import (
	"os"
	"strconv"
)

const (
	DefaultWorkGroup  = "primary"
	DefaultCatalog    = "AwsDataCatalog"
	DefaultPricePerTB = 5.0

	EnvWorkGroup      = "ATHQ_WORK_GROUP"
	EnvDatabase       = "ATHQ_DATABASE"
	EnvOutputLocation = "ATHQ_OUTPUT_LOCATION"
	EnvCatalog        = "ATHQ_CATALOG"
	EnvPricePerTB     = "ATHQ_PRICE_PER_TB"
)

// Config is what a Service needs to know besides the AWS credentials. An empty
// field means "not given here"; Resolve fills it in.
type Config struct {
	WorkGroup string
	Database  string
	// OutputLocation overrides the result location of the work group. Empty
	// leaves it to the work group.
	OutputLocation string
	Catalog        string

	// Region and Profile select the AWS configuration. Empty leaves them to
	// the usual AWS resolution (environment, ~/.aws/config, ...).
	Region  string
	Profile string

	// PricePerTB is the price used for the cost estimate. Zero means not
	// given.
	PricePerTB float64
}

// Resolve fills every field that is still empty from its environment variable
// and then from its default, so whatever the caller set (a flag, a saved
// preference) wins over the environment, which wins over the default.
func (c Config) Resolve() Config {
	c.WorkGroup = resolveString(c.WorkGroup, EnvWorkGroup, DefaultWorkGroup)
	c.Database = resolveString(c.Database, EnvDatabase, "")
	c.OutputLocation = resolveString(c.OutputLocation, EnvOutputLocation, "")
	c.Catalog = resolveString(c.Catalog, EnvCatalog, DefaultCatalog)
	if c.PricePerTB == 0 {
		c.PricePerTB = pricePerTBFromEnv()
	}
	return c
}

func resolveString(value, envKey, fallback string) string {
	if value != "" {
		return value
	}
	if v := os.Getenv(envKey); v != "" {
		return v
	}
	return fallback
}

// pricePerTBFromEnv reads the price for the cost estimate. It differs per
// region, which is why it can be set at all.
func pricePerTBFromEnv() float64 {
	if v := os.Getenv(EnvPricePerTB); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil && f >= 0 {
			return f
		}
	}
	return DefaultPricePerTB
}
