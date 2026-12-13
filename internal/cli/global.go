package cli

import (
	"flag"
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
	return cfg, path, nil
}
