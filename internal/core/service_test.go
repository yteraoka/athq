package core

import "testing"

func TestWithConfigKeepsTheConnection(t *testing.T) {
	t.Setenv(EnvWorkGroup, "")
	t.Setenv(EnvDatabase, "")

	s := &Service{cfg: Config{Region: "ap-northeast-1", Profile: "dev", WorkGroup: "primary"}.Resolve(), region: "ap-northeast-1"}
	next := s.WithConfig(Config{Database: "logs", Region: "us-east-1", Profile: "other"})

	got := next.Config()
	if got.Database != "logs" {
		t.Errorf("database: got = %q, want %q", got.Database, "logs")
	}
	if got.WorkGroup != DefaultWorkGroup {
		t.Errorf("work group: got = %q, want it resolved to %q", got.WorkGroup, DefaultWorkGroup)
	}
	if got.Region != "ap-northeast-1" || got.Profile != "dev" {
		t.Errorf("got region %q profile %q, want the ones of the clients", got.Region, got.Profile)
	}
	if next.Region() != "ap-northeast-1" {
		t.Errorf("Region(): got = %q, want %q", next.Region(), "ap-northeast-1")
	}
	if s.Config().Database != "" {
		t.Error("the original Service changed, want it left alone")
	}
}
