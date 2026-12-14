package cli

import (
	"context"
	"flag"

	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/output"
	"github.com/rodvieirasilva/phone-status/internal/uback"
)

// ubackStatus reads the UBack app state (empty when disabled).
func (a *App) ubackStatus(cfg config.Config) uback.Status {
	if !cfg.Uback.Enabled {
		return uback.Status{}
	}
	reader := uback.New(cfg.Uback.StateDir, cfg.Uback.Package)
	reader.NotificationCommand = cfg.Uback.NotificationCommand
	reader.VersionCommand = cfg.Uback.VersionCommand
	reader.ServiceCommand = cfg.Uback.ServiceCommand
	reader.Now = a.Now
	return reader.Status()
}

// ubackApplyUpdate checks the latest UBack release and stores the result.
func (a *App) ubackApplyUpdate(ctx context.Context, cfg config.Config, st *uback.Status) {
	if !st.Installed || cfg.Uback.UpdateRepo == "" {
		return
	}
	rel, err := a.newUpdateClient(cfg.Update.Timeout.Value()).Latest(ctx, cfg.Uback.UpdateRepo)
	if err != nil {
		st.SetUpdate(uback.Update{State: "unknown", Text: "update check failed: " + err.Error(), Current: st.Version})
		return
	}
	u := uback.CompareVersion(st.Version, rel.Tag)
	u.URL = rel.URL
	st.SetUpdate(u)
}

func (a *App) cmdUback(args []string) int {
	fs := flag.NewFlagSet("uback", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var g globalOpts
	g.register(fs)
	noUpdate := fs.Bool("no-update", false, "skip the UBack release check")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	cfg, _, err := a.loadConfig(g)
	if err != nil {
		return a.fail("%v", err)
	}
	a.verbosef(g, "uback %s (%s)", cfg.Uback.Package, cfg.Uback.StateDir)
	st := a.ubackStatus(cfg)
	if !*noUpdate {
		ctx, cancel := context.WithTimeout(context.Background(), 2*cfg.Update.Timeout.Value())
		defer cancel()
		a.ubackApplyUpdate(ctx, cfg, &st)
	}
	if cfg.Output.Format == "json" {
		if err := output.JSON(a.Stdout, st); err != nil {
			return a.fail("%v", err)
		}
		return 0
	}
	if !st.Installed {
		a.printfStdout("UBack not installed (%s)\n", cfg.Uback.StateDir)
		return 0
	}
	a.printfStdout("UBack    %s\n", st.RunningText)
	if st.Title != "" {
		a.printfStdout("         %s\n", st.Title)
	}
	if st.ProgressText != "" {
		a.printfStdout("progress %s\n", st.ProgressText)
	}
	if st.DetailText != "" {
		a.printfStdout("         %s\n", st.DetailText)
	}
	a.printfStdout("last run %s\n", st.LastRunText)
	a.printfStdout("last success %s\n", st.LastSuccessText)
	a.printfStdout("version  %s · %s\n", orDash(st.Version), st.UpdateText)
	return 0
}
