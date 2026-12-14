package config

// SourceGitHub reads the latest version from GitHub releases. It is the only
// source for now; more (HTTP/JSON, git tags, ...) can be added as values.
const SourceGitHub = "github"

// Channel types for alert delivery.
const (
	ChannelWaxum = "waxum"
	ChannelHTTP  = "http"
)

// How [waxum].command is matched against incoming messages.
const (
	MatchContains = "contains" // "/status" anywhere in the text
	MatchExact    = "exact"    // default: the whole message is the command
	MatchRegex    = "regex"    // command is a regular expression
)

// defaultAlertMessage is the battery alert text. It supports the placeholders
// {battery}, {status}, {health}, {host} and {time}.
const defaultAlertMessage = "🔋 Battery low: {battery}% ({status})\n{health}\n{host} · {time}"

// Server configures the HTTP server.
type Server struct {
	Name          string   `toml:"name"`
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
	Source      string   `toml:"source"`
	Repo        string   `toml:"repo"`
	VersionFile string   `toml:"version_file"`
	Command     []string `toml:"command"`
}

// Update configures release checks and self updates.
type Update struct {
	Enabled       bool     `toml:"enabled"`
	Source        string   `toml:"source"`
	Repo          string   `toml:"repo"`
	CheckInterval Duration `toml:"check_interval"`
	Timeout       Duration `toml:"timeout"`
}

// Waxum configures the WhatsApp gateway that answers the /status command.
// Token and group JID are secrets/private values: prefer the
// PHONE_STATUS_WAXUM_TOKEN environment variable over a token in this file.
type Waxum struct {
	URL             string   `toml:"url"`
	Token           string   `toml:"token"`
	Session         string   `toml:"session"`
	Group           string   `toml:"group"`
	Command         string   `toml:"command"`
	CommandMatch    string   `toml:"command_match"`
	Prefix          string   `toml:"prefix"`
	PollInterval    Duration `toml:"poll_interval"`
	Timeout         Duration `toml:"timeout"`
	WebhookSecret   string   `toml:"webhook_secret"`
	WebhookURL      string   `toml:"webhook_url"`
	RegisterWebhook bool     `toml:"register_webhook"`
}

// Alerts configures the battery monitor and where its messages go.
type Alerts struct {
	Enabled      bool      `toml:"enabled"`
	Interval     Duration  `toml:"interval"`
	BatteryLow   int       `toml:"battery_low"`
	QuietStart   string    `toml:"quiet_start"`
	QuietEnd     string    `toml:"quiet_end"`
	Cooldown     Duration  `toml:"cooldown"`
	Message      string    `toml:"message"`
	NotifyUpdate string    `toml:"notify_update"`
	Channels     []Channel `toml:"channels"`
}

// When the /update run reports its result through the alert channels.
const (
	NotifyNever   = "never"
	NotifyFailure = "failure"
	NotifyAlways  = "always"
)

// Channel delivers alert messages. Type "waxum" sends through [waxum]
// (its details may be omitted and inherited from it); type "http" posts the
// body template to any URL.
type Channel struct {
	Type  string      `toml:"type"`
	Waxum WaxumTarget `toml:"waxum"`
	HTTP  HTTPTarget  `toml:"http"`
}

// WaxumTarget sends an alert through a waxum session into a chat.
type WaxumTarget struct {
	URL     string   `toml:"url"`
	Token   string   `toml:"token"`
	Session string   `toml:"session"`
	Chat    string   `toml:"chat"`
	Prefix  string   `toml:"prefix"` // sender tag, inherited from [waxum]
	Timeout Duration `toml:"timeout"`
}

// WithFallback fills the empty waxum channel details from the [waxum]
// watcher config, so one connection serves the /status command and the
// alert channels: chat falls back to group.
func (t WaxumTarget) WithFallback(w Waxum) WaxumTarget {
	if t.URL == "" {
		t.URL = w.URL
	}
	if t.Token == "" {
		t.Token = w.Token
	}
	if t.Session == "" {
		t.Session = w.Session
	}
	if t.Chat == "" {
		t.Chat = w.Group
	}
	if t.Prefix == "" {
		t.Prefix = w.Prefix
	}
	if t.Timeout <= 0 {
		t.Timeout = w.Timeout
	}
	return t
}

// HTTPTarget posts an alert to any HTTP endpoint. Body is a template where
// {message} is the rendered alert text; headers are sent verbatim.
type HTTPTarget struct {
	URL         string            `toml:"url"`
	Method      string            `toml:"method"`
	ContentType string            `toml:"content_type"`
	Body        string            `toml:"body"`
	Headers     map[string]string `toml:"headers"`
	Timeout     Duration          `toml:"timeout"`
}

// Mail configures the mail backup (mbsync + cron on the phone): where it
// lives, how long a success stays fresh, and how to sync on demand.
type Mail struct {
	Enabled             bool     `toml:"enabled"`
	Path                string   `toml:"path"`
	StaleAfter          Duration `toml:"stale_after"`
	RefreshInterval     Duration `toml:"refresh_interval"`
	SyncInterval        Duration `toml:"sync_interval"`
	SyncCommand         []string `toml:"sync_command"`
	SyncTimeout         Duration `toml:"sync_timeout"`
	MbsyncCommand       []string `toml:"mbsync_command"`
	UpdateSource        string   `toml:"update_source"`
	UpdateRepo          string   `toml:"update_repo"`
	UpdateBranch        string   `toml:"update_branch"`
	UpdateCheckInterval Duration `toml:"update_check_interval"`
}

// Uback configures the UBack backup app status (live progress from its
// notification, history from its preferences).
type Uback struct {
	Enabled             bool     `toml:"enabled"`
	Package             string   `toml:"package"`
	StateDir            string   `toml:"state_dir"`
	NotificationCommand []string `toml:"notification_command"`
	VersionCommand      []string `toml:"version_command"`
	ServiceCommand      []string `toml:"service_command"`
	RefreshInterval     Duration `toml:"refresh_interval"`
	UpdateSource        string   `toml:"update_source"`
	UpdateRepo          string   `toml:"update_repo"`
	UpdateCheckInterval Duration `toml:"update_check_interval"`
}

// Output configures rendering.
type Output struct {
	Format string `toml:"format"`
	Color  string `toml:"color"`
}
