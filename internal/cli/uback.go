package cli

import (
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
	reader.Now = a.Now
	return reader.Status()
}

func (a *App) cmdUback(args []string) int {
	fs := flag.NewFlagSet("uback", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var g globalOpts
	g.register(fs)
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	cfg, _, err := a.loadConfig(g)
	if err != nil {
		return a.fail("%v", err)
	}
	st := a.ubackStatus(cfg)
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
	a.printfStdout("history  %s\n", st.LastRunText)
	return 0
}
