package config

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Validate reports every invalid setting at once.
func (c Config) Validate() error {
	var errs []string
	if strings.TrimSpace(c.Server.Addr) == "" {
		errs = append(errs, "server.addr must not be empty")
	}
	switch c.Output.Format {
	case "text", "json":
	default:
		errs = append(errs, `output.format must be "text" or "json"`)
	}
	switch c.Output.Color {
	case "auto", "always", "never":
	default:
		errs = append(errs, `output.color must be "auto", "always" or "never"`)
	}
	for i, s := range c.Services {
		if strings.TrimSpace(s.Name) == "" {
			errs = append(errs, fmt.Sprintf("services[%d].name must not be empty", i))
		}
		if s.Port < 1 || s.Port > 65535 {
			errs = append(errs, fmt.Sprintf("services[%d].port must be 1-65535", i))
		}
	}
	for i, ch := range c.Checks {
		if strings.TrimSpace(ch.Name) == "" {
			errs = append(errs, fmt.Sprintf("checks[%d].name must not be empty", i))
		}
		if strings.TrimSpace(ch.Source) == "" {
			errs = append(errs, fmt.Sprintf("checks[%d].source must not be empty", i))
		}
		if strings.TrimSpace(ch.Repo) == "" {
			errs = append(errs, fmt.Sprintf("checks[%d].repo must not be empty", i))
		}
		if ch.VersionFile == "" && len(ch.Command) == 0 {
			errs = append(errs, fmt.Sprintf("checks[%d] needs version_file or command", i))
		}
	}
	if c.Update.Enabled {
		if strings.TrimSpace(c.Update.Source) == "" {
			errs = append(errs, "update.source must not be empty when update checking is enabled")
		}
		if strings.TrimSpace(c.Update.Repo) == "" {
			errs = append(errs, "update.repo must not be empty when update checking is enabled")
		}
	}
	if c.Update.CheckInterval <= 0 {
		errs = append(errs, "update.check_interval must be positive")
	}
	if c.Update.Timeout <= 0 {
		errs = append(errs, "update.timeout must be positive")
	}
	if c.Stats.ServiceTimeout <= 0 {
		errs = append(errs, "stats.service_timeout must be positive")
	}
	if c.Server.UpdateUser != "" && len(c.Server.UpdateCommand) > 1 {
		// Android's su runs exactly one command argument; extra ones are
		// mangled (the updater then fails with a bash syntax error).
		errs = append(errs, "server.update_command must be a single executable when update_user is set")
	}
	if c.Alerts.Interval <= 0 {
		errs = append(errs, "alerts.interval must be positive")
	}
	if c.Alerts.BatteryLow < 0 || c.Alerts.BatteryLow > 100 {
		errs = append(errs, "alerts.battery_low must be 0-100")
	}
	if c.Alerts.Cooldown < 0 {
		errs = append(errs, "alerts.cooldown must not be negative")
	}
	switch c.Alerts.NotifyUpdate {
	case "", NotifyNever, NotifyFailure, NotifyAlways:
	default:
		errs = append(errs, fmt.Sprintf(`alerts.notify_update must be %q, %q or %q`, NotifyNever, NotifyFailure, NotifyAlways))
	}
	for name, v := range map[string]string{"alerts.quiet_start": c.Alerts.QuietStart, "alerts.quiet_end": c.Alerts.QuietEnd} {
		if v == "" {
			continue
		}
		if _, ok := ParseClock(v); !ok {
			errs = append(errs, name+` must look like "HH:MM"`)
		}
	}
	if c.Waxum.Command != "" && c.Waxum.CommandMatch != MatchRegex && !strings.HasPrefix(c.Waxum.Command, "/") {
		errs = append(errs, `waxum.command must start with "/"`)
	}
	switch c.Waxum.CommandMatch {
	case "", MatchContains, MatchExact:
	case MatchRegex:
		if _, err := regexp.Compile(c.Waxum.Command); err != nil {
			errs = append(errs, fmt.Sprintf("waxum.command is not a valid regex: %v", err))
		}
	default:
		errs = append(errs, fmt.Sprintf(`waxum.command_match must be %q, %q or %q`, MatchContains, MatchExact, MatchRegex))
	}
	if c.Waxum.Timeout <= 0 {
		errs = append(errs, "waxum.timeout must be positive")
	}
	if c.Waxum.PollInterval < 0 {
		errs = append(errs, "waxum.poll_interval must not be negative")
	}
	for i, ch := range c.Alerts.Channels {
		switch ch.Type {
		case ChannelWaxum:
			t := ch.Waxum.WithFallback(c.Waxum)
			if strings.TrimSpace(t.URL) == "" {
				errs = append(errs, fmt.Sprintf("alerts.channels[%d].waxum.url must not be empty", i))
			}
			if strings.TrimSpace(t.Session) == "" {
				errs = append(errs, fmt.Sprintf("alerts.channels[%d].waxum.session must not be empty", i))
			}
			if strings.TrimSpace(t.Chat) == "" {
				errs = append(errs, fmt.Sprintf("alerts.channels[%d].waxum.chat must not be empty", i))
			}
			if t.Timeout < 0 {
				errs = append(errs, fmt.Sprintf("alerts.channels[%d].waxum.timeout must not be negative", i))
			}
		case ChannelHTTP:
			if strings.TrimSpace(ch.HTTP.URL) == "" {
				errs = append(errs, fmt.Sprintf("alerts.channels[%d].http.url must not be empty", i))
			}
			switch strings.ToUpper(ch.HTTP.Method) {
			case "", "POST", "PUT", "PATCH", "GET", "DELETE":
			default:
				errs = append(errs, fmt.Sprintf("alerts.channels[%d].http.method %q is not supported", i, ch.HTTP.Method))
			}
			if ch.HTTP.Timeout < 0 {
				errs = append(errs, fmt.Sprintf("alerts.channels[%d].http.timeout must not be negative", i))
			}
		default:
			errs = append(errs, fmt.Sprintf(`alerts.channels[%d].type must be "waxum" or "http"`, i))
		}
	}
	if c.Alerts.Enabled && len(c.Alerts.Channels) == 0 {
		errs = append(errs, "alerts.channels must not be empty when alerts are enabled")
	}
	if c.Mail.Enabled {
		if strings.TrimSpace(c.Mail.Path) == "" {
			errs = append(errs, "mail.path must not be empty when mail is enabled")
		}
		if c.Mail.RefreshInterval <= 0 {
			errs = append(errs, "mail.refresh_interval must be positive")
		}
		if c.Mail.StaleAfter < 0 {
			errs = append(errs, "mail.stale_after must not be negative")
		}
		if c.Mail.SyncInterval < 0 {
			errs = append(errs, "mail.sync_interval must not be negative")
		}
		if c.Mail.UpdateCheckInterval <= 0 {
			errs = append(errs, "mail.update_check_interval must be positive")
		}
		if c.Mail.SyncTimeout <= 0 {
			errs = append(errs, "mail.sync_timeout must be positive")
		}
		if len(c.Mail.SyncCommand) > 0 && strings.TrimSpace(c.Mail.SyncCommand[0]) == "" {
			errs = append(errs, "mail.sync_command[0] must not be empty")
		}
		if c.Mail.UpdateRepo != "" && strings.TrimSpace(c.Mail.UpdateSource) == "" {
			errs = append(errs, "mail.update_source must not be empty when update_repo is set")
		}
	}
	if c.Uback.Enabled {
		if strings.TrimSpace(c.Uback.Package) == "" {
			errs = append(errs, "uback.package must not be empty when uback is enabled")
		}
		if c.Uback.RefreshInterval <= 0 {
			errs = append(errs, "uback.refresh_interval must be positive")
		}
		if len(c.Uback.NotificationCommand) > 0 && strings.TrimSpace(c.Uback.NotificationCommand[0]) == "" {
			errs = append(errs, "uback.notification_command[0] must not be empty")
		}
		if len(c.Uback.VersionCommand) > 0 && strings.TrimSpace(c.Uback.VersionCommand[0]) == "" {
			errs = append(errs, "uback.version_command[0] must not be empty")
		}
		if len(c.Uback.ServiceCommand) > 0 && strings.TrimSpace(c.Uback.ServiceCommand[0]) == "" {
			errs = append(errs, "uback.service_command[0] must not be empty")
		}
		if c.Uback.UpdateCheckInterval <= 0 {
			errs = append(errs, "uback.update_check_interval must be positive")
		}
		if c.Uback.UpdateRepo != "" && strings.TrimSpace(c.Uback.UpdateSource) == "" {
			errs = append(errs, "uback.update_source must not be empty when update_repo is set")
		}
	}
	if c.Waxum.RegisterWebhook {
		if strings.TrimSpace(c.Waxum.URL) == "" {
			errs = append(errs, "waxum.url must not be empty when register_webhook is enabled")
		}
		if strings.TrimSpace(c.Waxum.Session) == "" {
			errs = append(errs, "waxum.session must not be empty when register_webhook is enabled")
		}
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}
