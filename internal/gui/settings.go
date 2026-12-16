package gui

import (
	"bufio"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/yteraoka/athq/internal/core"
)

// Preference keys. An empty value means "not set here".
const (
	prefProfile        = "profile"
	prefRegion         = "region"
	prefWorkGroup      = "workGroup"
	prefDatabase       = "database"
	prefOutputLocation = "outputLocation"
	prefCatalog        = "catalog"
	prefPricePerTB     = "pricePerTB"
)

// withPreferences fills the fields cfg leaves empty from the saved settings,
// so the command line wins over them and they win over the environment.
func withPreferences(cfg core.Config, p fyne.Preferences) core.Config {
	fill := func(v *string, key string) {
		if *v == "" {
			*v = p.String(key)
		}
	}
	fill(&cfg.Profile, prefProfile)
	fill(&cfg.Region, prefRegion)
	fill(&cfg.WorkGroup, prefWorkGroup)
	fill(&cfg.Database, prefDatabase)
	fill(&cfg.OutputLocation, prefOutputLocation)
	fill(&cfg.Catalog, prefCatalog)
	if cfg.PricePerTB == 0 {
		if f, err := strconv.ParseFloat(p.String(prefPricePerTB), 64); err == nil && f > 0 {
			cfg.PricePerTB = f
		}
	}
	return cfg
}

// savePreferences keeps what the settings dialog says for the next start.
// The database is kept on its own, whenever it is chosen.
func savePreferences(p fyne.Preferences, cfg core.Config) {
	p.SetString(prefProfile, cfg.Profile)
	p.SetString(prefRegion, cfg.Region)
	p.SetString(prefWorkGroup, cfg.WorkGroup)
	p.SetString(prefOutputLocation, cfg.OutputLocation)
	p.SetString(prefCatalog, cfg.Catalog)
	price := ""
	if cfg.PricePerTB > 0 {
		price = strconv.FormatFloat(cfg.PricePerTB, 'f', -1, 64)
	}
	p.SetString(prefPricePerTB, price)
}

// athenaRegions are offered in the settings; any other can be typed.
var athenaRegions = []string{
	"af-south-1", "ap-east-1", "ap-northeast-1", "ap-northeast-2", "ap-northeast-3",
	"ap-south-1", "ap-southeast-1", "ap-southeast-2", "ca-central-1",
	"eu-central-1", "eu-north-1", "eu-south-1", "eu-west-1", "eu-west-2", "eu-west-3",
	"me-south-1", "sa-east-1", "us-east-1", "us-east-2", "us-west-1", "us-west-2",
}

// settingsForm is the settings dialog's fields.
type settingsForm struct {
	profile, region, workGroup *widget.SelectEntry
	outputLocation, catalog    *widget.Entry
	price                      *widget.Entry
}

func newSettingsForm(cfg core.Config) *settingsForm {
	// What an empty field falls back to, so it can be shown.
	fallback := core.Config{}.Resolve()

	f := &settingsForm{
		profile:        widget.NewSelectEntry(awsProfiles()),
		region:         widget.NewSelectEntry(athenaRegions),
		workGroup:      widget.NewSelectEntry(nil),
		outputLocation: widget.NewEntry(),
		catalog:        widget.NewEntry(),
		price:          widget.NewEntry(),
	}
	f.profile.SetText(cfg.Profile)
	f.profile.SetPlaceHolder("default: " + orDefault(os.Getenv("AWS_PROFILE"), "default"))
	f.region.SetText(cfg.Region)
	f.region.SetPlaceHolder("default: " + orDefault(os.Getenv("AWS_REGION"), "the profile's region"))
	f.workGroup.SetText(cfg.WorkGroup)
	f.workGroup.SetPlaceHolder("default: " + fallback.WorkGroup)
	f.outputLocation.SetText(cfg.OutputLocation)
	f.outputLocation.SetPlaceHolder("default: " + orDefault(fallback.OutputLocation, "the work group's setting"))
	f.outputLocation.Validator = func(s string) error {
		if s != "" && !strings.HasPrefix(s, "s3://") {
			return errors.New("must start with s3://")
		}
		return nil
	}
	f.catalog.SetText(cfg.Catalog)
	f.catalog.SetPlaceHolder("default: " + fallback.Catalog)
	if cfg.PricePerTB > 0 {
		f.price.SetText(strconv.FormatFloat(cfg.PricePerTB, 'f', -1, 64))
	}
	f.price.SetPlaceHolder("default: " + strconv.FormatFloat(fallback.PricePerTB, 'f', -1, 64))
	f.price.Validator = func(s string) error {
		if s == "" {
			return nil
		}
		if v, err := strconv.ParseFloat(s, 64); err != nil || v < 0 {
			return errors.New("must be a number, 0 or more")
		}
		return nil
	}
	return f
}

func orDefault(v, fallback string) string {
	if v != "" {
		return v
	}
	return fallback
}

func (f *settingsForm) items() []*widget.FormItem {
	item := func(label string, w fyne.CanvasObject, hint string) *widget.FormItem {
		it := widget.NewFormItem(label, w)
		it.HintText = hint
		return it
	}
	return []*widget.FormItem{
		item("AWS profile", f.profile, "from ~/.aws/config and ~/.aws/credentials"),
		item("Region", f.region, ""),
		item("Work group", f.workGroup, ""),
		item("Result location", f.outputLocation, "overrides the work group's, unless it enforces its own"),
		item("Data catalog", f.catalog, ""),
		item("Price per TB (USD)", f.price, "for the cost estimate"),
	}
}

// config is what the form says. Fields left empty fall back to the
// environment and the defaults.
func (f *settingsForm) config() core.Config {
	cfg := core.Config{
		Profile:        strings.TrimSpace(f.profile.Text),
		Region:         strings.TrimSpace(f.region.Text),
		WorkGroup:      strings.TrimSpace(f.workGroup.Text),
		OutputLocation: strings.TrimSpace(f.outputLocation.Text),
		Catalog:        strings.TrimSpace(f.catalog.Text),
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(f.price.Text), 64); err == nil && v > 0 {
		cfg.PricePerTB = v
	}
	return cfg
}

// ShowSettings opens the settings dialog.
func (u *UI) ShowSettings() {
	if u.running {
		u.setStatus("stop the running query before changing the settings", true)
		return
	}
	f := newSettingsForm(u.cfg)
	if b := u.backend; b != nil {
		u.background(func() {
			groups, err := b.ListWorkGroups(u.ctx)
			if err != nil {
				return // the name can still be typed
			}
			names := make([]string, 0, len(groups))
			for _, g := range groups {
				names = append(names, aws.ToString(g.Name))
			}
			sort.Strings(names)
			u.do(func() { f.workGroup.SetOptions(names) })
		})
	}
	d := dialog.NewForm("Settings", "Save", "Cancel", f.items(), func(ok bool) {
		if ok {
			u.applySettings(f.config())
		}
	}, u.win)
	d.Resize(fyne.NewSize(640, 0))
	d.Show()
}

// applySettings saves next and runs with it: a new connection when the
// profile or the region changed, the same one otherwise.
func (u *UI) applySettings(next core.Config) {
	next.Database = u.cfg.Database
	savePreferences(u.prefs, next)
	if u.backend == nil || next.Profile != u.cfg.Profile || next.Region != u.cfg.Region {
		u.connectWith(next)
		return
	}
	u.cfg = next
	u.backend = u.backend.WithConfig(next)
	u.updateTitle()
	u.loadDatabases()
	u.loadOutputSetting()
}

// awsProfiles lists the profiles of the shared AWS configuration files.
func awsProfiles() []string {
	home, _ := os.UserHomeDir()
	configFile := orDefault(os.Getenv("AWS_CONFIG_FILE"), filepath.Join(home, ".aws", "config"))
	credentialsFile := orDefault(os.Getenv("AWS_SHARED_CREDENTIALS_FILE"), filepath.Join(home, ".aws", "credentials"))

	seen := map[string]bool{}
	for _, file := range []struct {
		path     string
		isConfig bool
	}{{configFile, true}, {credentialsFile, false}} {
		f, err := os.Open(file.path)
		if err != nil {
			continue
		}
		for _, name := range profileSections(f, file.isConfig) {
			seen[name] = true
		}
		_ = f.Close()
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// profileSections reads the profile names out of an AWS configuration file.
// In the config file a profile is "[profile name]", or "[default]"; other
// sections such as "[sso-session name]" are not profiles. In the credentials
// file every section is one.
func profileSections(r io.Reader, isConfig bool) []string {
	var names []string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "[") || !strings.HasSuffix(line, "]") {
			continue
		}
		name := strings.TrimSpace(line[1 : len(line)-1])
		if isConfig && name != "default" {
			rest, ok := strings.CutPrefix(name, "profile ")
			if !ok {
				continue
			}
			name = strings.TrimSpace(rest)
		}
		if name != "" {
			names = append(names, name)
		}
	}
	return names
}
