package cli

import (
	"flag"
	"fmt"
	"os"

	"github.com/rodvieirasilva/phone-status/internal/config"
)

type globalOpts struct {
	configPath    string
	name          string
	format        string
	json          bool
	quiet         bool
	verbose       bool
	debug         bool
	noColor       bool
	noUpdateCheck bool
}

func (g *globalOpts) register(fs *flag.FlagSet) {
	fs.StringVar(&g.configPath, "config", "", "config file (default: $XDG_CONFIG_HOME/phone-status/config.toml)")
	fs.StringVar(&g.name, "name", "", "device display name used in messages")
	fs.StringVar(&g.format, "format", "", "output format: text|json")
	fs.BoolVar(&g.json, "json", false, "shorthand for --format json")
	fs.BoolVar(&g.quiet, "q", false, "quiet output")
	fs.BoolVar(&g.quiet, "quiet", false, "quiet output")
	fs.BoolVar(&g.verbose, "v", false, "verbose output")
	fs.BoolVar(&g.verbose, "verbose", false, "verbose output")
	fs.BoolVar(&g.debug, "debug", false, "debug output")
	fs.BoolVar(&g.noColor, "no-color", false, "disable colors")
	fs.BoolVar(&g.noUpdateCheck, "no-update-check", false, "skip the startup update check")
}

// debugf prints diagnostics to stderr when --debug is set.
func (a *App) debugf(g globalOpts, format string, args ...any) {
	if g.debug {
		fmt.Fprintf(a.Stderr, "[debug] "+format+"\n", args...)
	}
}

// verbosef prints per-command details with --verbose or --debug.
func (a *App) verbosef(g globalOpts, format string, args ...any) {
	if g.verbose || g.debug {
		fmt.Fprintf(a.Stderr, "[verbose] "+format+"\n", args...)
	}
}

// isTerminal reports whether v is a character device (a TTY).
func isTerminal(v any) bool {
	f, ok := v.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// loadConfig resolves the config path and applies the precedence
// flags > environment > config file > defaults.
func (a *App) loadConfig(g globalOpts) (config.Config, string, error) {
	path, err := config.ResolvePath(g.configPath, a.Getenv)
	if err != nil {
		return config.Config{}, "", err
	}
	a.debugf(g, "config %s", path)
	cfg, err := config.Load(path)
	if err != nil {
		return cfg, path, err
	}
	config.ApplyEnv(&cfg, a.Getenv)
	if g.name != "" {
		cfg.Server.Name = g.name
	}
	if g.format != "" {
		cfg.Output.Format = g.format
	}
	if g.json {
		cfg.Output.Format = "json"
	}
	if g.noColor {
		cfg.Output.Color = "never"
	}
	if err := cfg.Validate(); err != nil {
		return cfg, path, err
	}
	a.debugf(g, "format=%s color=%s update=%v mail=%v uback=%v waxum=%s",
		cfg.Output.Format, cfg.Output.Color, cfg.Update.Enabled, cfg.Mail.Enabled,
		cfg.Uback.Enabled, cfg.Waxum.URL)
	return cfg, path, nil
}
