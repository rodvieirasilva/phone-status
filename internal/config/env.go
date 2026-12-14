package config

import (
	"strconv"
	"strings"
)

// ApplyEnv overlays environment variables on top of the config file.
func ApplyEnv(cfg *Config, getenv func(string) string) {
	if v := getenv("PHONE_STATUS_ADDR"); v != "" {
		cfg.Server.Addr = v
	}
	if v := getenv("PHONE_STATUS_NAME"); v != "" {
		cfg.Server.Name = v
	}
	if v := getenv("PHONE_STATUS_FORMAT"); v != "" {
		cfg.Output.Format = v
	}
	if v := getenv("PHONE_STATUS_COLOR"); v != "" {
		cfg.Output.Color = v
	}
	if v := getenv("PHONE_STATUS_UPDATE_REPO"); v != "" {
		cfg.Update.Repo = v
	}
	if truthy(getenv("PHONE_STATUS_NO_UPDATE_CHECK")) {
		cfg.Update.Enabled = false
	}
	if v := getenv("PHONE_STATUS_WAXUM_URL"); v != "" {
		cfg.Waxum.URL = v
	}
	if v := getenv("PHONE_STATUS_WAXUM_TOKEN"); v != "" {
		cfg.Waxum.Token = v
	}
	if v := getenv("PHONE_STATUS_WAXUM_SESSION"); v != "" {
		cfg.Waxum.Session = v
	}
	if v := getenv("PHONE_STATUS_WAXUM_GROUP"); v != "" {
		cfg.Waxum.Group = v
	}
	if v := getenv("PHONE_STATUS_ALERTS"); v != "" {
		cfg.Alerts.Enabled = truthy(v)
	}
	if v := getenv("PHONE_STATUS_MAIL_PATH"); v != "" {
		cfg.Mail.Path = v
	}
	if v := getenv("PHONE_STATUS_MAIL"); v != "" {
		cfg.Mail.Enabled = truthy(v)
	}
	if getenv("NO_COLOR") != "" {
		cfg.Output.Color = "never"
	}
}

func truthy(v string) bool {
	if v == "" {
		return false
	}
	if b, err := strconv.ParseBool(v); err == nil {
		return b
	}
	switch strings.ToLower(v) {
	case "yes", "on", "y":
		return true
	}
	return false
}
