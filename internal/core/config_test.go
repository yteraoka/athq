package core

import "testing"

func TestResolveFillsTheDefaults(t *testing.T) {
	for _, k := range []string{EnvWorkGroup, EnvDatabase, EnvOutputLocation, EnvCatalog, EnvPricePerTB} {
		t.Setenv(k, "")
	}
	got := Config{}.Resolve()
	want := Config{WorkGroup: DefaultWorkGroup, Catalog: DefaultCatalog, PricePerTB: DefaultPricePerTB}
	if got != want {
		t.Errorf("got = %+v, want %+v", got, want)
	}
}

func TestResolvePrefersTheGivenValueOverTheEnvironment(t *testing.T) {
	t.Setenv(EnvWorkGroup, "from-env")
	t.Setenv(EnvDatabase, "logs")

	got := Config{WorkGroup: "given"}.Resolve()
	if got.WorkGroup != "given" {
		t.Errorf("work group: got = %q, want %q", got.WorkGroup, "given")
	}
	if got.Database != "logs" {
		t.Errorf("database: got = %q, want it from the environment", got.Database)
	}
}

func TestResolveIsIdempotent(t *testing.T) {
	t.Setenv(EnvWorkGroup, "analytics")
	once := Config{}.Resolve()
	t.Setenv(EnvWorkGroup, "changed")
	if twice := once.Resolve(); twice != once {
		t.Errorf("got = %+v, want %+v unchanged", twice, once)
	}
}

func TestPricePerTBReadsTheEnvironment(t *testing.T) {
	t.Setenv(EnvPricePerTB, "7.25")
	if got := (Config{}).Resolve().PricePerTB; got != 7.25 {
		t.Errorf("got = %v, want 7.25", got)
	}
	t.Setenv(EnvPricePerTB, "not a number")
	if got := (Config{}).Resolve().PricePerTB; got != DefaultPricePerTB {
		t.Errorf("invalid value: got = %v, want %v", got, DefaultPricePerTB)
	}
}
