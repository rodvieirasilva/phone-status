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
		"PHONE_STATUS_ADDR":            ":1234",
		"PHONE_STATUS_FORMAT":          "json",
		"PHONE_STATUS_COLOR":           "never",
		"PHONE_STATUS_UPDATE_REPO":     "o/r",
		"PHONE_STATUS_NO_UPDATE_CHECK": "1",
	}
	ApplyEnv(&cfg, func(k string) string { return env[k] })
	if cfg.Server.Addr != ":1234" || cfg.Output.Format != "json" || cfg.Output.Color != "never" {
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
	cfg.Checks = []Check{{Name: "", Repo: "", VersionFile: ""}}
	cfg.Update.Repo = ""
	cfg.Update.CheckInterval = 0
	cfg.Update.Timeout = 0
	cfg.Stats.ServiceTimeout = 0
	err := cfg.Validate()
	if err == nil {
		t.Fatal("expected validation errors")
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
