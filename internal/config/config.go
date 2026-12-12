// Package config loads phone-status configuration with the precedence
// flags > environment > config file > defaults.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// AppName is the directory and binary name used for config paths.
const AppName = "phone-status"

// Repo is the default GitHub repository used for self updates.
const Repo = "rodvieirasilva/phone-status"

// Duration is a time.Duration that (un)marshals as a TOML string ("30m").
type Duration time.Duration

// Value returns the underlying time.Duration.
func (d Duration) Value() time.Duration { return time.Duration(d) }

// String implements fmt.Stringer.
func (d Duration) String() string { return time.Duration(d).String() }

// UnmarshalText implements encoding.TextUnmarshaler for TOML.
func (d *Duration) UnmarshalText(text []byte) error {
	v, err := time.ParseDuration(strings.TrimSpace(string(text)))
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// MarshalText implements encoding.TextMarshaler for TOML.
func (d Duration) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// Config is the root configuration.
type Config struct {
	Server   Server    `toml:"server"`
	Stats    Stats     `toml:"stats"`
	Health   Health    `toml:"health"`
	Services []Service `toml:"services"`
	Checks   []Check   `toml:"checks"`
	Update   Update    `toml:"update"`
	Output   Output    `toml:"output"`
}

// Server configures the HTTP server.
type Server struct {
	Addr          string   `toml:"addr"`
	UpdateCommand []string `toml:"update_command"`
	UpdateUser    string   `toml:"update_user"`
	UpdateLog     string   `toml:"update_log"`
}

// Stats configures where system data is read from.
type Stats struct {
	BatteryPath    string   `toml:"battery_path"`
	DiskPath       string   `toml:"disk_path"`
	WifiInterface  string   `toml:"wifi_interface"`
	ThermalGlob    string   `toml:"thermal_glob"`
	ServiceTimeout Duration `toml:"service_timeout"`
}

// Health configures the thresholds used by the health summary.
type Health struct {
	CPUWarn     float64 `toml:"cpu_warn"`
	CPUHot      float64 `toml:"cpu_hot"`
	BatteryWarn float64 `toml:"battery_warn"`
	BatteryHot  float64 `toml:"battery_hot"`
	LoadWarn    int     `toml:"load_warn"`
	LoadHot     int     `toml:"load_hot"`
	MemoryWarn  int     `toml:"memory_warn"`
	MemoryHot   int     `toml:"memory_hot"`
	DiskWarn    int     `toml:"disk_warn"`
	DiskHot     int     `toml:"disk_hot"`
}

// Service is one TCP port to probe.
type Service struct {
	Name string `toml:"name"`
	Host string `toml:"host"`
	Port int    `toml:"port"`
}

// Check is one external application whose latest release is checked.
type Check struct {
	Name        string   `toml:"name"`
	Repo        string   `toml:"repo"`
	VersionFile string   `toml:"version_file"`
	Command     []string `toml:"command"`
}

// Update configures release checks and self updates.
type Update struct {
	Enabled       bool     `toml:"enabled"`
	Repo          string   `toml:"repo"`
	CheckInterval Duration `toml:"check_interval"`
	Timeout       Duration `toml:"timeout"`
}

// Output configures rendering.
type Output struct {
	Format string `toml:"format"`
	Color  string `toml:"color"`
}

// Defaults returns the built-in configuration.
func Defaults() Config {
	return Config{
		Server: Server{
			Addr:      "127.0.0.1:8089",
			UpdateLog: "/data/adb/glance/update.log",
		},
		Stats: Stats{
			BatteryPath:    "/sys/class/power_supply/battery",
			DiskPath:       "/data",
			WifiInterface:  "wlan0",
			ThermalGlob:    "/sys/class/thermal/thermal_zone*",
			ServiceTimeout: Duration(300 * time.Millisecond),
		},
		Health: Health{
			CPUWarn: 70, CPUHot: 80,
			BatteryWarn: 40, BatteryHot: 45,
			LoadWarn: 100, LoadHot: 150,
			MemoryWarn: 85, MemoryHot: 95,
			DiskWarn: 85, DiskHot: 95,
		},
		Services: []Service{
			{Name: "SSH", Host: "127.0.0.1", Port: 22},
			{Name: "Termux SSH", Host: "127.0.0.1", Port: 8022},
			{Name: "DNS", Host: "127.0.0.1", Port: 53},
			{Name: "Caddy HTTP", Host: "127.0.0.1", Port: 80},
			{Name: "Caddy HTTPS", Host: "127.0.0.1", Port: 443},
			{Name: "AdGuard UI", Host: "127.0.0.1", Port: 3000},
			{Name: "waxum", Host: "127.0.0.1", Port: 3451},
			{Name: "telegram-mcp", Host: "127.0.0.1", Port: 8765},
			{Name: "Glance", Host: "127.0.0.1", Port: 8085},
		},
		Checks: []Check{
			{Name: "AdGuard Home", Repo: "AdguardTeam/AdGuardHome", Command: []string{"/data/adb/adguardhome/AdGuardHome", "--version"}},
			{Name: "Caddy", Repo: "caddyserver/caddy", Command: []string{"/data/adb/caddy/caddy", "version"}},
			{Name: "Glance", Repo: "glanceapp/glance", VersionFile: "/data/adb/glance/VERSION"},
			{Name: "waxum", Repo: "imtaqin/waxum", VersionFile: "/data/adb/waxum/VERSION"},
			{Name: "telegram-mcp", Repo: "chigwell/telegram-mcp", VersionFile: "/data/data/com.termux/files/home/telegram-mcp/pyproject.toml"},
			{Name: "Magisk", Repo: "topjohnwu/Magisk", Command: []string{"/system/xbin/magisk", "-v"}},
		},
		Update: Update{
			Enabled:       true,
			Repo:          Repo,
			CheckInterval: Duration(30 * time.Minute),
			Timeout:       Duration(8 * time.Second),
		},
		Output: Output{Format: "text", Color: "auto"},
	}
}

// DefaultPath returns the per-user config path following XDG conventions.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, AppName, "config.toml"), nil
}

// ResolvePath picks the config path: flag > PHONE_STATUS_CONFIG > XDG default.
func ResolvePath(flagPath string, getenv func(string) string) (string, error) {
	if flagPath != "" {
		return flagPath, nil
	}
	if p := getenv("PHONE_STATUS_CONFIG"); p != "" {
		return p, nil
	}
	return DefaultPath()
}

// Load decodes a config file over the defaults. A missing file is not an error.
func Load(path string) (Config, error) {
	cfg := Defaults()
	if path == "" {
		return cfg, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := toml.Unmarshal(b, &cfg); err != nil {
		return cfg, fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg, nil
}

// ApplyEnv overlays environment variables on top of the config file.
func ApplyEnv(cfg *Config, getenv func(string) string) {
	if v := getenv("PHONE_STATUS_ADDR"); v != "" {
		cfg.Server.Addr = v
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
		if strings.TrimSpace(ch.Repo) == "" {
			errs = append(errs, fmt.Sprintf("checks[%d].repo must not be empty", i))
		}
		if ch.VersionFile == "" && len(ch.Command) == 0 {
			errs = append(errs, fmt.Sprintf("checks[%d] needs version_file or command", i))
		}
	}
	if c.Update.Enabled && strings.TrimSpace(c.Update.Repo) == "" {
		errs = append(errs, "update.repo must not be empty when update checking is enabled")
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
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// Encode writes the config as TOML.
func Encode(cfg Config) ([]byte, error) {
	var b strings.Builder
	if err := toml.NewEncoder(&b).Encode(cfg); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

// WriteExample writes the default config to path atomically.
func WriteExample(path string, force bool) error {
	if !force {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("%s already exists (use --force to overwrite)", path)
		}
	}
	data, err := Encode(Defaults())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.toml")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		return err
	}
	return os.Rename(name, path)
}
