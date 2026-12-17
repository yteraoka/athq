package core

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/athena/types"
)

func TestResolveOutputLocation(t *testing.T) {
	group := func(location string, enforced bool) *types.WorkGroupConfiguration {
		cfg := &types.WorkGroupConfiguration{EnforceWorkGroupConfiguration: aws.Bool(enforced)}
		if location != "" {
			cfg.ResultConfiguration = &types.ResultConfiguration{OutputLocation: aws.String(location)}
		}
		return cfg
	}
	tests := []struct {
		name     string
		override string
		cfg      *types.WorkGroupConfiguration
		want     OutputSetting
	}{
		{"the work group setting", "", group("s3://wg/", false), OutputSetting{Location: "s3://wg/"}},
		{"an override wins", "s3://mine/", group("s3://wg/", false), OutputSetting{Location: "s3://mine/", Override: true}},
		{"an enforcing work group ignores the override", "s3://mine/", group("s3://wg/", true), OutputSetting{Location: "s3://wg/", Ignored: true}},
		{"enforcing without a location keeps the override", "s3://mine/", group("", true), OutputSetting{Location: "s3://mine/", Override: true}},
		{"nothing anywhere", "", group("", false), OutputSetting{}},
		{"no configuration", "", nil, OutputSetting{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ResolveOutputLocation(tt.override, tt.cfg); got != tt.want {
				t.Errorf("got = %+v, want %+v", got, tt.want)
			}
		})
	}
}
