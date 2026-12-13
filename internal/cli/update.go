package cli

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"strings"

	"github.com/rodvieirasilva/phone-status/internal/build"
	"github.com/rodvieirasilva/phone-status/internal/output"
)

func (a *App) cmdUpdate(args []string) int {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var g globalOpts
	g.register(fs)
	checkOnly := fs.Bool("check", false, "only report whether an update is available")
	dryRun := fs.Bool("dry-run", false, "resolve the release asset without installing it")
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	force := fs.Bool("force", false, "reinstall even when the version is not newer")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	cfg, _, err := a.loadConfig(g)
	if err != nil {
		return a.fail("%v", err)
	}
	ctx := context.Background()
	u := a.newUpdater(cfg.Update.Source, cfg.Update.Repo, cfg.Update.Timeout.Value())

	if *checkOnly {
		res, err := u.Check(ctx, build.Version)
		if err != nil {
			return a.fail("%v", err)
		}
		if cfg.Output.Format == "json" {
			if err := output.JSON(a.Stdout, res); err != nil {
				return a.fail("%v", err)
			}
			return 0
		}
		if res.Available {
			a.printfStdout("update available: %s -> %s\n", res.Current, res.Latest)
		} else {
			a.printfStdout("phone-status %s is up to date (latest %s)\n", res.Current, res.Latest)
		}
		return 0
	}

	if !*yes && !*dryRun && a.IsTTY() {
		res, err := u.Check(ctx, build.Version)
		if err != nil {
			return a.fail("%v", err)
		}
		if !res.Available && !*force {
			a.printfStdout("phone-status %s is already up to date\n", res.Current)
			return 0
		}
		a.printfStdout("update phone-status %s -> %s? [y/N] ", res.Current, res.Latest)
		line, _ := bufio.NewReader(a.Stdin).ReadString('\n')
		if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "y") {
			a.printfStdout("aborted\n")
			return 1
		}
	}

	res, err := u.Update(ctx, build.Version, *dryRun, *force)
	if err != nil {
		return a.fail("%v", err)
	}
	if cfg.Output.Format == "json" {
		if err := output.JSON(a.Stdout, res); err != nil {
			return a.fail("%v", err)
		}
		return 0
	}
	switch {
	case res.Updated:
		a.printfStdout("updated phone-status %s -> %s (%s)\n", res.Current, res.Latest, res.Asset)
	case *dryRun && res.Asset != "":
		a.printfStdout("would install %s (%s -> %s)\n", res.Asset, res.Current, res.Latest)
	default:
		a.printfStdout("phone-status %s is up to date\n", res.Current)
	}
	return 0
}

func (a *App) printfStdout(format string, args ...any) {
	fmt.Fprintf(a.Stdout, format, args...)
}
