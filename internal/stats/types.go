package stats

// The JSON field names below are a stable contract: the Glance dashboard
// templates read them by path (for example battery.percent), so renaming a
// field is a breaking change.

// Battery is the battery state.
type Battery struct {
	Percent int    `json:"percent"`
	Status  string `json:"status"`
	Temp    string `json:"temp"`
	Current string `json:"current"`
	Voltage string `json:"voltage"`
	Health  string `json:"health"`
}

// CPU is the processor state.
type CPU struct {
	Percent int    `json:"percent"`
	Temp    string `json:"temp"`
	Cores   int    `json:"cores"`
}

// Uptime is the system uptime.
type Uptime struct {
	Seconds int    `json:"seconds"`
	Human   string `json:"human"`
}

// Load is the 1/5/15 minute load average.
type Load struct {
	Raw     string `json:"raw"`
	One     int    `json:"one"`
	Cores   int    `json:"cores"`
	Percent int    `json:"percent"`
}

// Memory is the RAM usage.
type Memory struct {
	TotalMB     int `json:"total_mb"`
	AvailableMB int `json:"available_mb"`
	UsedPercent int `json:"used_percent"`
}

// Disk is the storage usage.
type Disk struct {
	Free        string `json:"free"`
	UsedPercent int    `json:"used_percent"`
}

// Net is the Wi-Fi and network counters.
type Net struct {
	RX          string `json:"rx"`
	TX          string `json:"tx"`
	WifiQuality int    `json:"wifi_quality"`
	WifiDBM     int    `json:"wifi_dbm"`
}

// Health is the aggregated device health.
type Health struct {
	Level int    `json:"level"`
	Label string `json:"label"`
	Text  string `json:"text"`
}

// Service is one probed TCP service.
type Service struct {
	Name string `json:"name"`
	Port int    `json:"port"`
	Up   bool   `json:"up"`
}

// Snapshot is the complete stats payload.
type Snapshot struct {
	Time string `json:"time"`
	// Updates and Updater are filled by the HTTP server (release checks and
	// the /update run), not by the collector.
	Battery  Battery   `json:"battery"`
	CPU      CPU       `json:"cpu"`
	Uptime   Uptime    `json:"uptime"`
	Load     Load      `json:"load"`
	Memory   Memory    `json:"memory"`
	Disk     Disk      `json:"disk"`
	Net      Net       `json:"net"`
	Services []Service `json:"services"`
	Updates  any       `json:"updates,omitempty"`
	Updater  any       `json:"updater,omitempty"`
	Mail     any       `json:"mail,omitempty"`
	Uback    any       `json:"uback,omitempty"`
	Health   Health    `json:"health"`
}
