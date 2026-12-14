package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultsValidate(t *testing.T) {
	if err := Defaults().Validate(); err != nil {
		t.Fatalf("default config must validate: %v", err)
	}
}

func TestLoadMissingFileKeepsDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil {
		t.Fatalf("missing file must not be an error: %v", err)
	}
	if cfg.Server.Addr != Defaults().Server.Addr {
		t.Fatalf("got %q, want default %q", cfg.Server.Addr, Defaults().Server.Addr)
	}
}

func TestLoadEmptyPath(t *testing.T) {
	cfg, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Output.Format != "text" {
		t.Fatalf("got %q", cfg.Output.Format)
	}
}

func TestLoadFileOverridesDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	content := `
[server]
addr = ":9999"

[output]
format = "json"

[update]
check_interval = "1m"
timeout = "2s"
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Addr != ":9999" {
		t.Fatalf("addr = %q", cfg.Server.Addr)
	}
	if cfg.Output.Format != "json" {
		t.Fatalf("format = %q", cfg.Output.Format)
	}
	if cfg.Update.CheckInterval.Value() != time.Minute {
		t.Fatalf("check_interval = %v", cfg.Update.CheckInterval.Value())
	}
	if cfg.Update.Timeout.Value() != 2*time.Second {
		t.Fatalf("timeout = %v", cfg.Update.Timeout.Value())
	}
	if cfg.Stats.ThermalGlob != Defaults().Stats.ThermalGlob {
		t.Fatal("unspecified fields must keep defaults")
	}
}

func TestLoadInvalidTOML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.toml")
	if err := os.WriteFile(path, []byte("not = [valid"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected a parse error")
	}
}

func TestApplyEnv(t *testing.T) {
	cfg := Defaults()
	env := map[string]string{
		"PHONE_STATUS_NAME":            "motog8power",
		"PHONE_STATUS_ADDR":            ":1234",
		"PHONE_STATUS_FORMAT":          "json",
		"PHONE_STATUS_COLOR":           "never",
		"PHONE_STATUS_UPDATE_REPO":     "o/r",
		"PHONE_STATUS_NO_UPDATE_CHECK": "1",
	}
	ApplyEnv(&cfg, func(k string) string { return env[k] })
	if cfg.Server.Addr != ":1234" || cfg.Server.Name != "motog8power" || cfg.Output.Format != "json" || cfg.Output.Color != "never" {
		t.Fatalf("env not applied: %+v", cfg)
	}
	if cfg.Update.Repo != "o/r" || cfg.Update.Enabled {
		t.Fatalf("update env not applied: %+v", cfg.Update)
	}

	cfg = Defaults()
	ApplyEnv(&cfg, func(k string) string {
		if k == "NO_COLOR" {
			return "1"
		}
		if k == "PHONE_STATUS_NO_UPDATE_CHECK" {
			return "yes"
		}
		return ""
	})
	if cfg.Output.Color != "never" || cfg.Update.Enabled {
		t.Fatal("NO_COLOR / truthy values not handled")
	}
}

func TestValidateErrors(t *testing.T) {
	cfg := Defaults()
	cfg.Server.Addr = ""
	cfg.Output.Format = "xml"
	cfg.Output.Color = "rainbow"
	cfg.Services = []Service{{Name: "", Port: 0}}
	cfg.Checks = []Check{{Name: "", Source: "", Repo: "", VersionFile: ""}}
	cfg.Update.Source = ""
	cfg.Update.Repo = ""
	cfg.Update.CheckInterval = 0
	cfg.Update.Timeout = 0
	cfg.Stats.ServiceTimeout = 0
	cfg.Server.UpdateUser = "u0"
	cfg.Server.UpdateCommand = []string{"bash", "/x.sh"}
	cfg.Waxum.Command = "status"
	cfg.Waxum.CommandMatch = "fuzzy"
	cfg.Waxum.Timeout = 0
	cfg.Alerts.Enabled = true
	cfg.Alerts.Interval = 0
	cfg.Alerts.BatteryLow = 101
	cfg.Alerts.Cooldown = -1
	cfg.Alerts.QuietStart = "25:99"
	err := cfg.Validate()
	if err == nil {
		t.Fatal("expected validation errors")
	}
}

func TestDefaultsCheckPhoneStatus(t *testing.T) {
	var found bool
	for _, c := range Defaults().Checks {
		if c.Name == "phone-status" {
			found = true
			if c.Repo != Repo || c.Source != SourceGitHub || len(c.Command) == 0 {
				t.Fatalf("phone-status check: %+v", c)
			}
		}
	}
	if !found {
		t.Fatal("phone-status must check itself like the other apps")
	}
}

func TestUpdateDefaultsAreDaily(t *testing.T) {
	cfg := Defaults()
	if cfg.Update.CheckInterval.Value() != 24*time.Hour {
		t.Fatalf("update.check_interval = %v", cfg.Update.CheckInterval.Value())
	}
	if cfg.Mail.UpdateCheckInterval.Value() != 24*time.Hour {
		t.Fatalf("mail.update_check_interval = %v", cfg.Mail.UpdateCheckInterval.Value())
	}
}

func TestWaxumAndAlertsDefaults(t *testing.T) {
	cfg := Defaults()
	if cfg.Waxum.URL != "http://127.0.0.1:3451" || cfg.Waxum.Command != "/status" {
		t.Fatalf("waxum defaults: %+v", cfg.Waxum)
	}
	if cfg.Alerts.Enabled || cfg.Alerts.BatteryLow != 20 || cfg.Alerts.Interval.Value() != 10*time.Minute {
		t.Fatalf("alerts defaults: %+v", cfg.Alerts)
	}
	if cfg.Alerts.QuietStart != "23:00" || cfg.Alerts.QuietEnd != "07:00" || cfg.Alerts.Cooldown.Value() != 6*time.Hour {
		t.Fatalf("quiet/cooldown defaults: %+v", cfg.Alerts)
	}
	if cfg.Alerts.Message == "" {
		t.Fatal("the default alert message must not be empty")
	}
}

func TestWaxumAlertsEnv(t *testing.T) {
	cfg := Defaults()
	env := map[string]string{
		"PHONE_STATUS_WAXUM_URL":     "http://waxum:1",
		"PHONE_STATUS_WAXUM_TOKEN":   "tok",
		"PHONE_STATUS_WAXUM_SESSION": "home",
		"PHONE_STATUS_WAXUM_GROUP":   "1@g.us",
		"PHONE_STATUS_ALERTS":        "on",
	}
	ApplyEnv(&cfg, func(k string) string { return env[k] })
	if cfg.Waxum.URL != "http://waxum:1" || cfg.Waxum.Token != "tok" || cfg.Waxum.Session != "home" || cfg.Waxum.Group != "1@g.us" {
		t.Fatalf("waxum env: %+v", cfg.Waxum)
	}
	if !cfg.Alerts.Enabled {
		t.Fatal("alerts must be enabled by the env")
	}
	ApplyEnv(&cfg, func(k string) string {
		if k == "PHONE_STATUS_ALERTS" {
			return "off"
		}
		return ""
	})
	if cfg.Alerts.Enabled {
		t.Fatal("alerts must be disabled by the env")
	}
}

func TestValidateAlertsChannels(t *testing.T) {
	cfg := Defaults()
	cfg.Alerts.Enabled = true
	if err := cfg.Validate(); err == nil {
		t.Fatal("alerts without a watcher must not validate")
	}
	cfg.Alerts.Channels = []Channel{{Type: ChannelWaxum}}
	if err := cfg.Validate(); err == nil {
		t.Fatal("a waxum watcher without details must not validate")
	}
	cfg.Alerts.Channels = []Channel{{
		Type:  ChannelWaxum,
		Waxum: WaxumTarget{URL: "http://127.0.0.1:3451", Session: "home", Chat: "1@g.us"},
	}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("configured waxum watcher must validate: %v", err)
	}
	cfg.Alerts.Channels = []Channel{{Type: ChannelHTTP, HTTP: HTTPTarget{URL: "http://hook", Method: "FETCH"}}}
	if err := cfg.Validate(); err == nil {
		t.Fatal("an unsupported HTTP method must not validate")
	}
	// A bare waxum channel inherits url/session/chat from [waxum].
	cfg.Alerts.Channels = []Channel{{Type: ChannelWaxum}}
	if err := cfg.Validate(); err == nil {
		t.Fatal("a waxum channel without a chat must not validate")
	}
	cfg.Waxum.URL = "http://127.0.0.1:3451"
	cfg.Waxum.Session = "home"
	cfg.Waxum.Group = "1@g.us"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("a waxum channel inheriting [waxum] must validate: %v", err)
	}
	got := (WaxumTarget{}).WithFallback(cfg.Waxum)
	if got.URL != cfg.Waxum.URL || got.Session != "home" || got.Chat != "1@g.us" {
		t.Fatalf("fallback: %+v", got)
	}
	if got.Prefix != Defaults().Waxum.Prefix {
		t.Fatalf("the sender prefix must be inherited: %+v", got)
	}
	if own := (WaxumTarget{Prefix: "@custom"}).WithFallback(cfg.Waxum); own.Prefix != "@custom" {
		t.Fatalf("an explicit prefix must win: %+v", own)
	}
	cfg.Alerts.Channels = []Channel{
		{Type: ChannelHTTP, HTTP: HTTPTarget{URL: "http://hook", Method: "POST"}},
		{Type: "carrier-pigeon"},
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("an unknown watcher type must not validate")
	}
	// A waxum watcher with no token inherits the [waxum] one, so that is fine.
	if err := (Defaults()).Validate(); err != nil {
		t.Fatalf("defaults: %v", err)
	}
}

func TestValidateCommandMatch(t *testing.T) {
	cfg := Defaults()
	if cfg.Waxum.CommandMatch != MatchExact {
		t.Fatalf("default mode: %q", cfg.Waxum.CommandMatch)
	}
	cfg.Waxum.CommandMatch = MatchRegex
	cfg.Waxum.Command = "(unclosed"
	if err := cfg.Validate(); err == nil {
		t.Fatal("an invalid regex must not validate")
	}
	cfg.Waxum.Command = `(?i)/status\b`
	if err := cfg.Validate(); err != nil {
		t.Fatalf("a valid regex must validate: %v", err)
	}
	for _, mode := range []string{"", MatchContains, MatchExact} {
		cfg.Waxum.CommandMatch = mode
		cfg.Waxum.Command = "/status"
		if err := cfg.Validate(); err != nil {
			t.Fatalf("mode %q: %v", mode, err)
		}
	}
}

func TestParseClock(t *testing.T) {
	cases := map[string]struct {
		min int
		ok  bool
	}{
		"00:00": {0, true},
		"07:05": {425, true},
		"23:59": {1439, true},
		"7:05":  {425, true},
		"24:00": {0, false},
		"12:60": {0, false},
		"noon":  {0, false},
		"12":    {0, false},
	}
	for in, want := range cases {
		got, ok := ParseClock(in)
		if ok != want.ok || (ok && got != want.min) {
			t.Errorf("ParseClock(%q) = %d, %v; want %d, %v", in, got, ok, want.min, want.ok)
		}
	}
}

func TestResolvePath(t *testing.T) {
	if got, _ := ResolvePath("/x/y.toml", func(string) string { return "/env.toml" }); got != "/x/y.toml" {
		t.Fatalf("flag must win, got %q", got)
	}
	if got, _ := ResolvePath("", func(k string) string {
		if k == "PHONE_STATUS_CONFIG" {
			return "/env.toml"
		}
		return ""
	}); got != "/env.toml" {
		t.Fatalf("env must win over default, got %q", got)
	}
	got, err := ResolvePath("", func(string) string { return "" })
	if err != nil || got == "" {
		t.Fatalf("default path: %q %v", got, err)
	}
}

func TestWriteExample(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.toml")
	if err := WriteExample(path, false); err != nil {
		t.Fatal(err)
	}
	if err := WriteExample(path, false); err == nil {
		t.Fatal("expected an already-exists error")
	}
	if err := WriteExample(path, true); err != nil {
		t.Fatalf("force overwrite: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Addr != Defaults().Server.Addr {
		t.Fatalf("round trip lost defaults: %q", cfg.Server.Addr)
	}
}
