package cli

import (
	"flag"

	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/output"
	"github.com/rodvieirasilva/phone-status/internal/services"
)

func toTargets(list []config.Service) []services.Target {
	out := make([]services.Target, 0, len(list))
	for _, s := range list {
		out = append(out, services.Target{Name: s.Name, Host: s.Host, Port: s.Port})
	}
	return out
}

func (a *App) cmdServices(args []string) int {
	fs := flag.NewFlagSet("services", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var g globalOpts
	g.register(fs)
	timeout := fs.Duration("timeout", 0, "TCP probe timeout (default from config)")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	cfg, _, err := a.loadConfig(g)
	if err != nil {
		return a.fail("%v", err)
	}
	t := cfg.Stats.ServiceTimeout.Value()
	if *timeout > 0 {
		t = *timeout
	}
	checker := services.New(t)
	result := checker.Check(toTargets(cfg.Services))
	if cfg.Output.Format == "json" {
		if err := output.JSON(a.Stdout, result); err != nil {
			return a.fail("%v", err)
		}
		return 0
	}
	output.Table(a.Stdout, []string{"SERVICE", "PORT", "STATE"}, serviceRows(result))
	return 0
}
