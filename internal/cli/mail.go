package cli

import (
	"context"
	"flag"

	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/mail"
	"github.com/rodvieirasilva/phone-status/internal/output"
)

// mailStatusLocal reads the mail backup state without touching the network.
func (a *App) mailStatusLocal(cfg config.Config) mail.Status {
	reader := mail.New(cfg.Mail.Path, cfg.Mail.StaleAfter.Value())
	reader.Interval = cfg.Mail.SyncInterval.Value()
	reader.MbsyncCommand = cfg.Mail.MbsyncCommand
	reader.Now = a.Now
	return reader.Status()
}

// mailApplyUpdate checks the mbsync source and stores the result in st.
func (a *App) mailApplyUpdate(ctx context.Context, cfg config.Config, st *mail.Status) {
	if !st.Found || cfg.Mail.UpdateRepo == "" {
		return
	}
	client := a.newUpdateClient(cfg.Update.Timeout.Value())
	head, err := client.HeadCommit(ctx, cfg.Mail.UpdateRepo, cfg.Mail.UpdateBranch)
	if err != nil {
		st.SetUpdate(mail.Update{State: "unknown", Text: "update check failed: " + err.Error(), Current: st.MbsyncVersion})
		return
	}
	u := mail.CompareBuild(st.MbsyncVersion, head, a.Now())
	u.URL = mail.CommitURL(cfg.Mail.UpdateRepo, head)
	st.SetUpdate(u)
}

// mailStatus reads the mail backup and, when configured, checks the mbsync
// source for a newer commit.
func (a *App) mailStatus(ctx context.Context, cfg config.Config, withUpdate bool) mail.Status {
	st := a.mailStatusLocal(cfg)
	if withUpdate {
		a.mailApplyUpdate(ctx, cfg, &st)
	}
	return st
}

func (a *App) cmdMail(args []string) int {
	fs := flag.NewFlagSet("mail", flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	var g globalOpts
	g.register(fs)
	noUpdate := fs.Bool("no-update", false, "skip the mbsync update check")
	if ok, code := parseFlags(fs, args); !ok {
		return code
	}
	cfg, _, err := a.loadConfig(g)
	if err != nil {
		return a.fail("%v", err)
	}
	a.verbosef(g, "mail backup %s (update %s/%s)", cfg.Mail.Path, cfg.Mail.UpdateRepo, cfg.Mail.UpdateBranch)
	ctx, cancel := context.WithTimeout(context.Background(), 2*cfg.Update.Timeout.Value())
	defer cancel()
	st := a.mailStatus(ctx, cfg, !*noUpdate)
	if cfg.Output.Format == "json" {
		if err := output.JSON(a.Stdout, st); err != nil {
			return a.fail("%v", err)
		}
		return 0
	}
	if !st.Found {
		a.printfStdout("no mail backup at %s\n", st.Path)
		return 0
	}
	a.printfStdout("mail backup  %s (%s)\n", st.Path, st.RunningText)
	a.printfStdout("status       %s\n", st.StatusText)
	a.printfStdout("last success %s\n", st.LastSuccessText)
	a.printfStdout("%s\n", st.NextRunText)
	for _, acc := range st.Accounts {
		last := acc.LastMessageAt
		if last == "" {
			last = "never"
		}
		a.printfStdout("account      %-30s %6d messages  last %s\n", acc.Name, acc.Messages, last)
	}
	built := st.MbsyncBuiltAt
	if built == "" {
		built = "unknown"
	}
	a.printfStdout("mbsync       %s built %s\n", orDash(st.MbsyncText), built)
	a.printfStdout("update       %s\n", st.Update.Text)
	return 0
}
