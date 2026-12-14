package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func (a *App) cmdServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var g globalOpts
	g.register(fs)
	addr := fs.String("addr", "", "listen address (default from config)")
	alertsFlag := fs.Bool("alerts", false, "send battery alerts to WhatsApp (overrides config)")
	waxumURL := fs.String("waxum-url", "", "waxum API base URL (overrides config)")
	waxumGroup := fs.String("waxum-group", "", "WhatsApp group JID for alerts and /status (overrides config)")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	cfg, _, err := a.loadConfig(g)
	if err != nil {
		return a.fail("%v", err)
	}
	if *addr != "" {
		cfg.Server.Addr = *addr
	}
	if wasSet(fs, "alerts") {
		cfg.Alerts.Enabled = *alertsFlag
	}
	if *waxumURL != "" {
		cfg.Waxum.URL = *waxumURL
	}
	if *waxumGroup != "" {
		cfg.Waxum.Group = *waxumGroup
	}
	a.warnUpdate(cfg, g)
	a.verbosef(g, "serving %s (mail %v, uback %v, alerts %v)",
		cfg.Server.Addr, cfg.Mail.Enabled, cfg.Uback.Enabled, cfg.Alerts.Enabled)

	srv := newServer(cfg, a)
	httpServer := &http.Server{
		Addr:              cfg.Server.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()
	go a.refreshUpdateCache(cfg)
	srv.startRefresh() // warm the release-check cache for /stats and /status
	if cfg.Mail.Enabled {
		srv.startMailRefresh() // warm the mail status (and its update check)
	}
	if cfg.Uback.Enabled {
		go srv.refreshUbackStatus() // warm the UBack status (dumpsys is slow)
	}
	if cfg.Waxum.RegisterWebhook {
		go a.registerWaxumWebhook(ctx, cfg)
	}
	if cfg.Alerts.Enabled {
		go a.runBatteryAlerts(ctx, cfg, srv.collector)
	}
	go srv.runStatusPoller(ctx)

	fmt.Fprintf(a.Stderr, "phone-status: listening on %s\n", cfg.Server.Addr)
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return a.fail("%v", err)
	}
	return 0
}

// wasSet reports whether a flag was given explicitly on the command line.
func wasSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}
