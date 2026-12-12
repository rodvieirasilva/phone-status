package cli

import (
	_ "embed"
	"flag"
	"fmt"
)

//go:embed completions/bash.sh
var bashCompletion string

//go:embed completions/zsh.sh
var zshCompletion string

//go:embed completions/fish.fish
var fishCompletion string

func (a *App) cmdCompletion(args []string) int {
	fs := flag.NewFlagSet("completion", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var g globalOpts
	g.register(fs)
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	switch fs.Arg(0) {
	case "bash":
		fmt.Fprint(a.Stdout, bashCompletion)
	case "zsh":
		fmt.Fprint(a.Stdout, zshCompletion)
	case "fish":
		fmt.Fprint(a.Stdout, fishCompletion)
	case "":
		fmt.Fprintln(a.Stderr, "phone-status: completion needs a shell: bash|zsh|fish")
		return 2
	default:
		fmt.Fprintf(a.Stderr, "phone-status: unsupported shell %q\n", fs.Arg(0))
		return 2
	}
	return 0
}
