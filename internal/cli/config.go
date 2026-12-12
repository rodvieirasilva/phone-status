package cli

import (
	"flag"
	"fmt"

	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/output"
)

func (a *App) cmdConfig(args []string) int {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var g globalOpts
	g.register(fs)
	initFile := fs.Bool("init", false, "write the default config file")
	force := fs.Bool("force", false, "overwrite an existing config file")
	pathOnly := fs.Bool("path", false, "print the config path")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}

	path, err := config.ResolvePath(g.configPath, a.Getenv)
	if err != nil {
		return a.fail("%v", err)
	}
	if *pathOnly {
		fmt.Fprintln(a.Stdout, path)
		return 0
	}
	if *initFile {
		if err := config.WriteExample(path, *force); err != nil {
			return a.fail("%v", err)
		}
		fmt.Fprintf(a.Stdout, "wrote %s\n", path)
		return 0
	}

	cfg, _, err := a.loadConfig(g)
	if err != nil {
		return a.fail("%v", err)
	}
	if cfg.Output.Format == "json" {
		if err := output.JSON(a.Stdout, cfg); err != nil {
			return a.fail("%v", err)
		}
		return 0
	}
	data, err := config.Encode(cfg)
	if err != nil {
		return a.fail("%v", err)
	}
	if _, err := a.Stdout.Write(data); err != nil {
		return a.fail("%v", err)
	}
	return 0
}
