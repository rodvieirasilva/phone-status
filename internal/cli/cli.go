// Package cli implements the phone-status command line.
package cli

import (
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/selfupdate"
	"github.com/rodvieirasilva/phone-status/internal/updates"
)

//go:embed help.txt
var helpText string

// App holds the process dependencies so tests can run the CLI in-process.
type App struct {
	Stdout io.Writer
	Stderr io.Writer
	Stdin  io.Reader
	Getenv func(string) string
	IsTTY  func() bool
	Now    func() time.Time
	// GitHubAPIBase overrides the GitHub API endpoint (used by tests).
	GitHubAPIBase string
	// ExePath overrides the binary path used by self updates (used by tests).
	ExePath string
}

func (a *App) newUpdateClient(timeout time.Duration) updates.Client {
	c := updates.NewClient(timeout)
	if a.GitHubAPIBase != "" {
		c.BaseURL = a.GitHubAPIBase
	}
	c.Token = a.Getenv("GITHUB_TOKEN")
	return c
}

func (a *App) newUpdater(source, repo string, timeout time.Duration) selfupdate.Updater {
	u := selfupdate.New(repo, timeout)
	u.Source = source
	if a.GitHubAPIBase != "" {
		u.BaseURL = a.GitHubAPIBase
	}
	u.Token = a.Getenv("GITHUB_TOKEN")
	u.Exe = a.ExePath
	return u
}

// Run executes the CLI and returns its exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	app := &App{
		Stdout: stdout,
		Stderr: stderr,
		Stdin:  os.Stdin,
		Getenv: os.Getenv,
		Now:    time.Now,
	}
	app.IsTTY = func() bool { return isTerminal(stdout) }
	return app.Run(args)
}

// Run dispatches to a subcommand.
func (a *App) Run(args []string) int {
	if len(args) == 0 {
		return a.cmdStats(nil)
	}
	switch args[0] {
	case "stats", "status", "s":
		return a.cmdStats(args[1:])
	case "services":
		return a.cmdServices(args[1:])
	case "updates":
		return a.cmdUpdates(args[1:])
	case "mail":
		return a.cmdMail(args[1:])
	case "uback":
		return a.cmdUback(args[1:])
	case "update":
		return a.cmdUpdate(args[1:])
	case "serve":
		return a.cmdServe(args[1:])
	case "config":
		return a.cmdConfig(args[1:])
	case "version":
		return a.cmdVersion(args[1:])
	case "completion":
		return a.cmdCompletion(args[1:])
	case "help", "-h", "--help":
		a.printUsage()
		return 0
	case "-V", "--version":
		return a.cmdVersion(nil)
	default:
		fmt.Fprintf(a.Stderr, "phone-status: unknown command %q\n\n", args[0])
		a.printUsage()
		return 2
	}
}

func (a *App) printUsage() {
	fmt.Fprint(a.Stdout, helpText)
}

// parseFlags maps flag errors to exit codes: -h is success, anything else is
// a usage error.
func parseFlags(fs *flag.FlagSet, args []string) (bool, int) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return false, 0
		}
		return false, 2
	}
	return true, 0
}

func (a *App) fail(format string, args ...any) int {
	fmt.Fprintf(a.Stderr, "phone-status: "+format+"\n", args...)
	return 1
}
