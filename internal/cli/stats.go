package cli

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/output"
	"github.com/rodvieirasilva/phone-status/internal/services"
	"github.com/rodvieirasilva/phone-status/internal/stats"
	"github.com/rodvieirasilva/phone-status/internal/updates"
)

func (a *App) cmdStats(args []string) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var g globalOpts
	g.register(fs)
	watch := fs.Duration("watch", 0, "refresh interval (e.g. 2s)")
	withUpdates := fs.Bool("with-updates", false, "include the update check")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	cfg, _, err := a.loadConfig(g)
	if err != nil {
		return a.fail("%v", err)
	}
	a.warnUpdate(cfg, g)

	collector := stats.New(stats.OSFS{}, cfg.Stats, cfg.Health)
	checker := services.New(cfg.Stats.ServiceTimeout.Value())
	targets := toTargets(cfg.Services)

	render := func() int {
		snap := collector.Snapshot()
		snap.Services = checker.Check(targets)
		if *withUpdates {
			apps := a.checkUpdates(context.Background(), cfg)
			snap.Updates = makeUpdateView(apps, a.Now())
		}
		if cfg.Output.Format == "json" {
			if err := output.JSON(a.Stdout, snap); err != nil {
				return a.fail("%v", err)
			}
			return 0
		}
		a.printSnapshot(snap, cfg.Output)
		return 0
	}

	if *watch <= 0 {
		return render()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ticker := time.NewTicker(*watch)
	defer ticker.Stop()
	for {
		if code := render(); code != 0 {
			return code
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return 0
		}
	}
}

// checkUpdates runs the configured release checks with a fresh client.
func (a *App) checkUpdates(ctx context.Context, cfg config.Config) []updates.App {
	client := a.newUpdateClient(cfg.Update.Timeout.Value())
	return updates.Check(ctx, client, cfg.Checks, updates.DefaultResolver())
}
