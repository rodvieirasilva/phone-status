package cli

import (
	"flag"

	"github.com/rodvieirasilva/phone-status/internal/build"
	"github.com/rodvieirasilva/phone-status/internal/output"
)

func (a *App) cmdVersion(args []string) int {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var g globalOpts
	g.register(fs)
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	info := build.Current()
	if g.json || g.format == "json" {
		if err := output.JSON(a.Stdout, info); err != nil {
			return a.fail("%v", err)
		}
		return 0
	}
	a.printfStdout("phone-status %s\ncommit %s\nbuilt %s\ngo %s %s\n%s\n",
		info.Version, info.Commit, info.Date, info.GoVersion, info.Platform, info.ReleaseURL)
	return 0
}
