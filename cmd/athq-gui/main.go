// Command athq-gui is the desktop application of athq.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"fyne.io/fyne/v2/app"
	"github.com/spf13/pflag"
	"github.com/yteraoka/athq/internal/core"
	"github.com/yteraoka/athq/internal/gui"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// appID identifies the application to the desktop: where its preferences are
// kept, and how macOS and Linux desktops tell its windows apart.
const appID = "io.github.yteraoka.athq"

func main() {
	var (
		cfg         core.Config
		file        string
		maxRows     int
		showVersion bool
	)
	fs := pflag.NewFlagSet("athq-gui", pflag.ContinueOnError)
	fs.StringVar(&cfg.WorkGroup, "workgroup", "", "Athena work group (alias --wg, env "+core.EnvWorkGroup+", default "+core.DefaultWorkGroup+")")
	fs.StringVar(&cfg.Database, "database", "", "default database (alias --db, env "+core.EnvDatabase+")")
	fs.StringVar(&cfg.OutputLocation, "output-location", "", "s3:// location for query results (env "+core.EnvOutputLocation+", default: the work group setting)")
	fs.StringVar(&cfg.Catalog, "catalog", "", "data catalog name (env "+core.EnvCatalog+", default "+core.DefaultCatalog+")")
	fs.StringVar(&cfg.Region, "region", "", "AWS region (default: the usual AWS resolution)")
	fs.StringVar(&cfg.Profile, "profile", "", "AWS shared config profile")
	fs.StringVarP(&file, "file", "f", "", "open the editor with the query in this file")
	fs.IntVar(&maxRows, "max-rows", gui.DefaultMaxRows, "rows of a result to show")
	fs.BoolVarP(&showVersion, "version", "v", false, "print the version and exit")
	fs.SetNormalizeFunc(func(_ *pflag.FlagSet, name string) pflag.NormalizedName {
		switch name {
		case "wg":
			name = "workgroup"
		case "db":
			name = "database"
		}
		return pflag.NormalizedName(name)
	})
	// Launched from a file manager, the arguments are not ours to choose:
	// older macOS releases add a -psn_ process serial number, for one.
	fs.ParseErrorsAllowlist.UnknownFlagsHandling = pflag.IgnoreUnknownFlag
	if err := fs.Parse(os.Args[1:]); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, "athq-gui:", err)
		os.Exit(2)
	}
	if showVersion {
		fmt.Printf("athq-gui version %s (commit %s, built at %s)\n", version, commit, date)
		return
	}

	a := app.NewWithID(appID)

	initialSQL := ""
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			gui.ShowFatal(a, "athq", err)
			return
		}
		initialSQL = string(b)
	}

	svc, err := core.New(context.Background(), cfg)
	if err != nil {
		gui.ShowFatal(a, "athq", err)
		return
	}

	ui := gui.New(a, gui.NewBackend(svc), gui.Options{InitialSQL: initialSQL, MaxRows: maxRows})
	svc.OnWarning = ui.Warn
	ui.Start()
	ui.Window().ShowAndRun()
	ui.Shutdown()
}
