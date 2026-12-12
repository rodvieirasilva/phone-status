package stats

import (
	"os"
	"testing"

	"github.com/rodvieirasilva/phone-status/internal/config"
)

type fakeFS struct {
	files  map[string]string
	globs  map[string][]string
	statfs map[string][2]uint64
	exists map[string]bool
}

func (f fakeFS) ReadFile(name string) ([]byte, error) {
	v, ok := f.files[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	return []byte(v), nil
}

func (f fakeFS) Glob(pattern string) ([]string, error) { return f.globs[pattern], nil }

func (f fakeFS) Statfs(path string) (uint64, uint64, error) {
	v, ok := f.statfs[path]
	if !ok {
		return 0, 0, os.ErrNotExist
	}
	return v[0], v[1], nil
}

func (f fakeFS) Stat(name string) (bool, error) { return f.exists[name], nil }

func androidFS() fakeFS {
	return fakeFS{
		files: map[string]string{
			"/sys/class/power_supply/battery/capacity":    "84",
			"/sys/class/power_supply/battery/status":      "Charging",
			"/sys/class/power_supply/battery/temp":        "301",
			"/sys/class/power_supply/battery/current_now": "-500000",
			"/sys/class/power_supply/battery/voltage_now": "4000000",
			"/sys/class/power_supply/battery/health":      "Good",
			"/proc/stat":                                  "cpu  100 0 100 800 0 0 0 0 0 0\n",
			"/proc/loadavg":                               "1.00 0.50 0.25 2/100 1234\n",
			"/proc/uptime":                                "90061.5 100.0\n",
			"/proc/meminfo":                               "MemTotal:        4000000 kB\nMemAvailable:    1000000 kB\n",
			"/proc/net/wireless":                          "Inter-| sta-|   Quality        |   Discarded packets\n wlan0: 0000   58.  -51.  0 0 0 0 0 0 0\n",
			"/sys/class/net/wlan0/statistics/rx_bytes":    "1500000",
			"/sys/class/net/wlan0/statistics/tx_bytes":    "500000",
			"/sys/class/thermal/thermal_zone0/type":       "cpu-thermal",
			"/sys/class/thermal/thermal_zone0/temp":       "45000",
			"/sys/class/thermal/thermal_zone1/type":       "soc-thermal",
			"/sys/class/thermal/thermal_zone1/temp":       "38000",
			"/sys/class/thermal/thermal_zone2/type":       "battery",
			"/sys/class/thermal/thermal_zone2/temp":       "99000",
		},
		globs: map[string][]string{
			"/sys/class/thermal/thermal_zone*": {
				"/sys/class/thermal/thermal_zone0",
				"/sys/class/thermal/thermal_zone1",
				"/sys/class/thermal/thermal_zone2",
			},
		},
		statfs: map[string][2]uint64{"/data": {64_000_000_000, 16_000_000_000}},
		exists: map[string]bool{"/data": true},
	}
}

func newCollector(fs FS) *Collector {
	return New(fs, config.Defaults().Stats, config.Defaults().Health)
}

func TestBattery(t *testing.T) {
	b := newCollector(androidFS()).Battery()
	if b.Percent != 84 || b.Status != "Charging" || b.Health != "Good" {
		t.Fatalf("unexpected battery: %+v", b)
	}
	if b.Temp != "30.1" || b.Current != "500" || b.Voltage != "4.00" {
		t.Fatalf("unexpected conversions: %+v", b)
	}
}

func TestBatteryMissing(t *testing.T) {
	b := newCollector(fakeFS{}).Battery()
	if b.Percent != -1 || b.Status != "" {
		t.Fatalf("missing battery must degrade: %+v", b)
	}
}

func TestCPUPercent(t *testing.T) {
	fs := androidFS()
	c := newCollector(fs)
	fs.files["/proc/stat"] = "cpu  300 0 300 1400 0 0 0 0 0 0\n"
	if got := c.CPUPercent(); got != 40 {
		t.Fatalf("cpu = %d, want 40", got)
	}
	// Same sample again: no delta, stays unknown instead of dividing by zero.
	if got := c.CPUPercent(); got != -1 {
		t.Fatalf("cpu = %d, want -1", got)
	}
}

func TestCPUTemp(t *testing.T) {
	if got := newCollector(androidFS()).CPUTemp(); got != "45.0" {
		t.Fatalf("temp = %q, want 45.0 (hottest cpu/soc zone)", got)
	}
}

func TestLoadUptime(t *testing.T) {
	c := newCollector(androidFS())
	l := c.Load()
	if l.Raw != "1.00 0.50 0.25" || l.One != 100 {
		t.Fatalf("load: %+v", l)
	}
	u := c.Uptime()
	if u.Seconds != 90061 || u.Human != "1d 1h 1m" {
		t.Fatalf("uptime: %+v", u)
	}
}

func TestMemoryDiskNet(t *testing.T) {
	c := newCollector(androidFS())
	m := c.Memory()
	if m.TotalMB != 3906 || m.AvailableMB != 976 || m.UsedPercent != 75 {
		t.Fatalf("memory: %+v", m)
	}
	d := c.Disk()
	if d.UsedPercent != 75 || d.Free != "16.0" {
		t.Fatalf("disk: %+v", d)
	}
	n := c.Network()
	if n.RX != "2" || n.TX != "0" || n.WifiQuality != 58 || n.WifiDBM != -51 {
		t.Fatalf("net: %+v", n)
	}
}

func TestDiskFallsBackToRoot(t *testing.T) {
	fs := fakeFS{
		statfs: map[string][2]uint64{"/": {1000, 500}},
		exists: map[string]bool{},
	}
	d := newCollector(fs).Disk()
	if d.UsedPercent != 50 {
		t.Fatalf("disk fallback: %+v", d)
	}
}

func TestDiskError(t *testing.T) {
	d := newCollector(fakeFS{}).Disk()
	if d != (Disk{}) {
		t.Fatalf("disk error must return empty struct: %+v", d)
	}
}

func TestHealth(t *testing.T) {
	fs := androidFS()
	fs.files["/proc/stat"] = "cpu  300 0 300 1400 0 0 0 0 0 0\n"
	fs.files["/sys/class/thermal/thermal_zone0/temp"] = "85000"
	fs.files["/proc/meminfo"] = "MemTotal: 1000 kB\nMemAvailable: 50 kB\n"
	fs.statfs["/data"] = [2]uint64{1000, 50}
	h := newCollector(fs).Snapshot().Health
	if h.Level != 2 || h.Label != "hot" {
		t.Fatalf("health: %+v", h)
	}
}

func TestHealthWarnings(t *testing.T) {
	fs := androidFS()
	fs.files["/sys/class/thermal/thermal_zone0/temp"] = "72000"
	h := newCollector(fs).Snapshot().Health
	if h.Level != 1 || h.Label != "warn" {
		t.Fatalf("health: %+v", h)
	}
}

func TestSnapshotShape(t *testing.T) {
	s := newCollector(androidFS()).Snapshot()
	if s.Time == "" || s.CPU.Cores == 0 || s.Health.Text == "" {
		t.Fatalf("incomplete snapshot: %+v", s)
	}
	if s.Services == nil {
		t.Fatal("services must be an empty slice, not nil")
	}
}
