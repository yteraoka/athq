package gui

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"
	"github.com/yteraoka/athq/internal/core"
)

func TestTheCommandLineWinsOverTheSavedSettings(t *testing.T) {
	isolate(t)
	p := test.NewTempApp(t).Preferences()
	p.SetString(prefProfile, "saved")
	p.SetString(prefWorkGroup, "saved-wg")
	p.SetString(prefPricePerTB, "6.5")

	got := withPreferences(core.Config{Profile: "flag"}, p)
	if got.Profile != "flag" {
		t.Errorf("profile: got %q, want the flag", got.Profile)
	}
	if got.WorkGroup != "saved-wg" {
		t.Errorf("work group: got %q, want the saved one", got.WorkGroup)
	}
	if got.PricePerTB != 6.5 {
		t.Errorf("price: got %v, want 6.5", got.PricePerTB)
	}
}

func TestSavedSettingsRoundTrip(t *testing.T) {
	isolate(t)
	p := test.NewTempApp(t).Preferences()
	want := core.Config{Profile: "dev", Region: "ap-northeast-1", WorkGroup: "adhoc",
		OutputLocation: "s3://mine/", Catalog: "other", PricePerTB: 6.25}
	savePreferences(p, want)

	if got := withPreferences(core.Config{}, p); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestAStartupConnectionUsesTheSavedSettings(t *testing.T) {
	isolate(t)
	app := test.NewTempApp(t)
	app.Preferences().SetString(prefProfile, "saved")
	c := &connector{f: newFake()}
	u := New(app, Options{Connect: c.connect})
	u.goFn = func(f func()) { f() }
	t.Cleanup(u.Shutdown)
	u.Start()

	if len(c.configs) != 1 || c.configs[0].Profile != "saved" {
		t.Errorf("got connections %+v, want one with the saved profile", c.configs)
	}
	if !strings.Contains(u.win.Title(), "saved") {
		t.Errorf("title: got %q, want the profile in it", u.win.Title())
	}
}

func TestAFailedConnectionKeepsTheWindowUsable(t *testing.T) {
	u, _ := newTestUIWith(t, newFake(), "SELECT 1", errors.New("failed to get shared config profile, nope"))

	if u.backend != nil {
		t.Fatal("got a backend, want none after the failure")
	}
	if u.errorBox.Hidden || !strings.Contains(u.errorBox.Text, "Settings") {
		t.Errorf("got %q, want the error with a pointer to the settings", u.errorBox.Text)
	}
	u.RunQuery()
	if !strings.Contains(u.status.Text, "not connected") {
		t.Errorf("status: got %q, want it to say there is no connection", u.status.Text)
	}
}

func TestChangingTheProfileReconnects(t *testing.T) {
	u, c := newTestUIWith(t, newFake(), "", nil)
	next := u.cfg
	next.Profile = "prod"

	u.applySettings(next)

	if len(c.configs) != 2 || c.configs[1].Profile != "prod" {
		t.Fatalf("got connections %+v, want a second one with the new profile", c.configs)
	}
	if c.configs[1].Database != "analytics" {
		t.Errorf("got database %q, want the chosen database kept", c.configs[1].Database)
	}
	if got := u.prefs.String(prefProfile); got != "prod" {
		t.Errorf("saved profile: got %q, want prod", got)
	}
}

func TestChangingTheWorkGroupKeepsTheConnection(t *testing.T) {
	f := newFake()
	u, c := newTestUIWith(t, f, "SELECT 1", nil)
	next := u.cfg
	next.WorkGroup = "adhoc"

	u.applySettings(next)

	if len(c.configs) != 1 {
		t.Errorf("got %d connections, want the first one kept", len(c.configs))
	}
	if got := u.backend.Config().WorkGroup; got != "adhoc" {
		t.Errorf("work group: got %q, want adhoc", got)
	}
	if !strings.Contains(u.header.Text, "adhoc") {
		t.Errorf("header: got %q, want the new work group", u.header.Text)
	}
}

func TestChoosingADatabaseIsRemembered(t *testing.T) {
	u := newTestUI(t, newFake(), "")
	u.dbSelect.SetSelected("logs")

	if got := u.prefs.String(prefDatabase); got != "logs" {
		t.Errorf("got %q, want logs saved", got)
	}
}

func TestSettingsFormReadsBackWhatWasTyped(t *testing.T) {
	isolate(t)
	test.NewTempApp(t)
	f := newSettingsForm(core.Config{Profile: "dev", PricePerTB: 7})
	f.workGroup.SetText("  adhoc ")
	f.price.SetText("")

	got := f.config()
	want := core.Config{Profile: "dev", WorkGroup: "adhoc"}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if f.outputLocation.Validator("bucket/prefix") == nil {
		t.Error("got no error for a location without s3://, want one")
	}
	if f.price.Validator("-1") == nil {
		t.Error("got no error for a negative price, want one")
	}
}

func TestShowSettingsOpensADialog(t *testing.T) {
	u := newTestUI(t, newFake(), "")
	u.ShowSettings()

	if u.win.Canvas().Overlays().Top() == nil {
		t.Error("got no dialog, want the settings")
	}
}

func TestProfileSections(t *testing.T) {
	config := `[default]
region = us-east-1
[profile dev]
sso_session = corp
[sso-session corp]
sso_start_url = https://example.awsapps.com/start
[ profile  prod ]
`
	if got := profileSections(strings.NewReader(config), true); !reflect.DeepEqual(got, []string{"default", "dev", "prod"}) {
		t.Errorf("config: got %v", got)
	}
	credentials := "[default]\naws_access_key_id = x\n[ci]\n"
	if got := profileSections(strings.NewReader(credentials), false); !reflect.DeepEqual(got, []string{"default", "ci"}) {
		t.Errorf("credentials: got %v", got)
	}
}

func TestAWSProfilesMergesBothFiles(t *testing.T) {
	isolate(t)
	write := func(env, content string) {
		if err := os.WriteFile(os.Getenv(env), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("AWS_CONFIG_FILE", "[profile dev]\n[default]\n")
	write("AWS_SHARED_CREDENTIALS_FILE", "[default]\n[ci]\n")

	if got := awsProfiles(); !reflect.DeepEqual(got, []string{"ci", "default", "dev"}) {
		t.Errorf("got %v", got)
	}
}

func TestExplain(t *testing.T) {
	tests := []struct {
		err, profile, want string
	}{
		{"failed to refresh cached credentials, the SSO session has expired or is invalid", "dev", "aws sso login --profile dev"},
		{"operation error SSO: GetRoleCredentials, token expired", "", "aws sso login`"},
		{"failed to retrieve credentials: no EC2 IMDS role found", "", "No AWS credentials were found"},
		{"failed to get shared config profile, nope", "nope", "not in ~/.aws/config"},
	}
	for _, tt := range tests {
		if got := explain(errors.New(tt.err), tt.profile); !strings.Contains(got, tt.want) || !strings.HasPrefix(got, tt.err) {
			t.Errorf("%q: got %q, want it to keep the error and add %q", tt.err, got, tt.want)
		}
	}
	if got := explain(errors.New("SYNTAX_ERROR"), ""); got != "SYNTAX_ERROR" {
		t.Errorf("got %q, want an ordinary error left alone", got)
	}
}
