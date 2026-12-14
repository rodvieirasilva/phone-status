package config

import "time"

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
			// phone-status itself: the version comes from the binary, the
			// latest from its own releases (self-update has its own path).
			{Name: "phone-status", Source: SourceGitHub, Repo: Repo, Command: []string{"/data/adb/glance/phone-status", "version"}},
			{Name: "AdGuard Home", Source: SourceGitHub, Repo: "AdguardTeam/AdGuardHome", Command: []string{"/data/adb/adguardhome/AdGuardHome", "--version"}},
			{Name: "Caddy", Source: SourceGitHub, Repo: "caddyserver/caddy", Command: []string{"/data/adb/caddy/caddy", "version"}},
			{Name: "Glance", Source: SourceGitHub, Repo: "glanceapp/glance", VersionFile: "/data/adb/glance/VERSION"},
			{Name: "waxum", Source: SourceGitHub, Repo: "imtaqin/waxum", VersionFile: "/data/adb/waxum/VERSION"},
			{Name: "telegram-mcp", Source: SourceGitHub, Repo: "chigwell/telegram-mcp", VersionFile: "/data/data/com.termux/files/home/telegram-mcp/pyproject.toml"},
			{Name: "Magisk", Source: SourceGitHub, Repo: "topjohnwu/Magisk", Command: []string{"/system/xbin/magisk", "-v"}},
		},
		Update: Update{
			Enabled: true,
			Source:  SourceGitHub,
			Repo:    Repo,
			// Releases rarely change; a daily check keeps the GitHub
			// rate limit comfortable.
			CheckInterval: Duration(24 * time.Hour),
			Timeout:       Duration(8 * time.Second),
		},
		Waxum: Waxum{
			URL:          "http://127.0.0.1:3451",
			Command:      "/status",
			CommandMatch: MatchExact,
			// Several services share the waxum session: sign the messages.
			Prefix:  "@phone-status",
			Timeout: Duration(8 * time.Second),
		},
		Alerts: Alerts{
			Enabled:    false,
			Interval:   Duration(10 * time.Minute),
			BatteryLow: 20,
			QuietStart: "23:00",
			QuietEnd:   "07:00",
			Cooldown:   Duration(6 * time.Hour),
			Message:    defaultAlertMessage,
		},
		Mail: Mail{
			Enabled:         true,
			Path:            "/data/data/com.termux/files/home/mailbackup",
			StaleAfter:      Duration(6 * time.Hour),
			RefreshInterval: Duration(time.Minute),
			SyncInterval:    Duration(15 * time.Minute), // the cron cadence
			SyncTimeout:     Duration(55 * time.Minute),
			// Fallback for the mbsync version when state/build-id is absent.
			MbsyncCommand: []string{"/data/data/com.termux/files/home/.local/bin/mbsync", "--version"},
			UpdateSource:  SourceGitHub,
			UpdateRepo:    "rodvieirasilva/isync",
			UpdateBranch:  "android",
			// The branch head rarely moves; a daily check keeps the
			// unauthenticated GitHub rate limit (60/h) comfortable.
			UpdateCheckInterval: Duration(24 * time.Hour),
		},
		Uback: Uback{
			Enabled:             true,
			Package:             "uback.rodvieirasilva.github.io",
			StateDir:            "/data/data/uback.rodvieirasilva.github.io",
			NotificationCommand: []string{"dumpsys", "notification", "--noredact"},
			VersionCommand:      []string{"dumpsys", "package"},
			ServiceCommand:      []string{"dumpsys", "activity", "services"},
			RefreshInterval:     Duration(15 * time.Second),
			UpdateSource:        SourceGitHub,
			UpdateRepo:          "rodvieirasilva/uback",
			UpdateCheckInterval: Duration(24 * time.Hour),
		},
		Output: Output{Format: "text", Color: "auto"},
	}
}
