package athq

import (
	"testing"

	"github.com/yteraoka/athq/internal/core"
)

func TestSplitTableNameWithDatabase(t *testing.T) {
	db, table, err := splitTableName("analytics.events")
	if err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	if db != "analytics" || table != "events" {
		t.Errorf("got = %q,%q, want analytics,events", db, table)
	}
}

func TestSplitTableNameUsesTheConfiguredDatabase(t *testing.T) {
	t.Setenv(core.EnvDatabase, "logs")
	opts.database = ""

	db, table, err := splitTableName("events")
	if err != nil {
		t.Fatalf("got error %v, want none", err)
	}
	if db != "logs" || table != "events" {
		t.Errorf("got = %q,%q, want logs,events", db, table)
	}
}

func TestSplitTableNameWithoutAnyDatabase(t *testing.T) {
	t.Setenv(core.EnvDatabase, "")
	opts.database = ""

	if _, _, err := splitTableName("events"); err == nil {
		t.Error("got no error without a database, want one")
	}
}

func TestSplitTableNameRejectsAnEmptyPart(t *testing.T) {
	if _, _, err := splitTableName("db."); err == nil {
		t.Error("got no error for a missing table name, want one")
	}
}
