package cli

import (
	"context"
	"flag"

	"github.com/rodvieirasilva/phone-status/internal/build"
	"github.com/rodvieirasilva/phone-status/internal/output"
	"github.com/rodvieirasilva/phone-status/internal/selfupdate"
	"github.com/rodvieirasilva/phone-status/internal/updates"
)

type updatesReport struct {
	Apps []updates.App      `json:"apps"`
	Self *selfupdate.Result `json:"self,omitempty"`
}

func (a *App) cmdUpdates(args []string) int {
	fs := flag.NewFlagSet("updates", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var g globalOpts
	g.register(fs)
	timeout := fs.Duration("timeout", 0, "GitHub API timeout (default from config)")
	checkSelf := fs.Bool("self", true, "also check phone-status itself")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	cfg, _, err := a.loadConfig(g)
	if err != nil {
		return a.fail("%v", err)
	}
	t := cfg.Update.Timeout.Value()
	if *timeout > 0 {
		t = *timeout
	}
	ctx := context.Background()
	client := a.newUpdateClient(t)
	apps := updates.Check(ctx, client, cfg.Checks, updates.DefaultResolver())

	var self *selfupdate.Result
	if *checkSelf && cfg.Update.Enabled {
		u := a.newUpdater(cfg.Update.Source, cfg.Update.Repo, t)
		if res, err := u.Check(ctx, build.Version); err == nil {
			self = &res
		}
	}
	a.refreshUpdateCache(cfg)

	if cfg.Output.Format == "json" {
		if err := output.JSON(a.Stdout, updatesReport{Apps: apps, Self: self}); err != nil {
			return a.fail("%v", err)
		}
		return 0
	}
	rows := make([][]string, 0, len(apps))
	for _, app := range apps {
		rows = append(rows, []string{app.Name, orDash(app.Current), orDash(app.Latest), app.State})
	}
	output.Table(a.Stdout, []string{"APP", "CURRENT", "LATEST", "STATE"}, rows)
	if self != nil {
		a.printSelfResult(*self)
	}
	return 0
}

func (a *App) printSelfResult(res selfupdate.Result) {
	switch {
	case res.Available:
		a.printfStdout("phone-status %s -> %s available (run 'phone-status update')\n", res.Current, res.Latest)
	case res.Updated:
		a.printfStdout("phone-status updated to %s\n", res.Latest)
	default:
		a.printfStdout("phone-status %s is up to date\n", res.Current)
	}
}
