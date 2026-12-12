package stats

import (
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/config"
)

// Collector reads system statistics through an FS.
type Collector struct {
	fs     FS
	cfg    config.Stats
	health config.Health

	cpuMu       sync.Mutex
	cpuLastTotl uint64
	cpuLastIdle uint64
}

// New creates a Collector and primes the CPU sample.
func New(fs FS, cfg config.Stats, health config.Health) *Collector {
	c := &Collector{fs: fs, cfg: cfg, health: health}
	c.CPUPercent()
	return c
}

func (c *Collector) readFile(path string) string {
	b, err := c.fs.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func (c *Collector) readInt(path string) int {
	n, err := strconv.Atoi(c.readFile(path))
	if err != nil {
		return -1
	}
	return n
}

func (c *Collector) readInt64(path string) int64 {
	n, err := strconv.ParseInt(c.readFile(path), 10, 64)
	if err != nil {
		return -1
	}
	return n
}

// Battery reads the battery state.
func (c *Collector) Battery() Battery {
	base := strings.TrimRight(c.cfg.BatteryPath, "/") + "/"
	temp := float64(c.readInt(base+"temp")) / 10.0
	current := float64(c.readInt(base+"current_now")) / 1000.0 // mA
	voltage := float64(c.readInt(base+"voltage_now")) / 1e6    // V
	return Battery{
		Percent: c.readInt(base + "capacity"),
		Status:  c.readFile(base + "status"),
		Temp:    fmt.Sprintf("%.1f", temp),
		Current: fmt.Sprintf("%.0f", math.Abs(current)),
		Voltage: fmt.Sprintf("%.2f", voltage),
		Health:  c.readFile(base + "health"),
	}
}

func (c *Collector) cpuSample() (total, idle uint64) {
	line := strings.SplitN(c.readFile("/proc/stat"), "\n", 2)[0]
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0
	}
	for i, f := range fields[1:] {
		n, _ := strconv.ParseUint(f, 10, 64)
		total += n
		if i == 3 || i == 4 { // idle + iowait
			idle += n
		}
	}
	return total, idle
}

// CPUPercent returns the CPU usage since the previous call, or -1 when it
// cannot be computed yet.
func (c *Collector) CPUPercent() int {
	c.cpuMu.Lock()
	defer c.cpuMu.Unlock()
	total, idle := c.cpuSample()
	if total == 0 {
		return -1
	}
	pct := -1
	if c.cpuLastTotl != 0 && total > c.cpuLastTotl && idle >= c.cpuLastIdle {
		dTotal := float64(total - c.cpuLastTotl)
		dIdle := float64(idle - c.cpuLastIdle)
		if dTotal > 0 && dIdle <= dTotal {
			v := math.Round((1 - dIdle/dTotal) * 100)
			if v >= 0 && v <= 100 {
				pct = int(v)
			}
		}
	}
	c.cpuLastTotl, c.cpuLastIdle = total, idle
	return pct
}

// CPUTemp returns the hottest SoC/CPU thermal zone in Celsius.
func (c *Collector) CPUTemp() string {
	zones, _ := c.fs.Glob(c.cfg.ThermalGlob)
	best := 0.0
	for _, z := range zones {
		kind := strings.ToLower(c.readFile(filepath.Join(z, "type")))
		if !strings.Contains(kind, "cpu") && !strings.Contains(kind, "soc") &&
			!strings.Contains(kind, "ap") && !strings.Contains(kind, "gpu") {
			continue
		}
		if t := float64(c.readInt(filepath.Join(z, "temp"))) / 1000.0; t > best {
			best = t
		}
	}
	return fmt.Sprintf("%.1f", best)
}

func (c *Collector) avg(field int) float64 {
	f := strings.Fields(c.readFile("/proc/loadavg"))
	if len(f) <= field {
		return -1
	}
	v, _ := strconv.ParseFloat(f[field], 64)
	return v
}

// Load reads the load average.
func (c *Collector) Load() Load {
	cores := runtime.NumCPU()
	percent := 0
	if cores > 0 {
		percent = int(math.Round(c.avg(0) / float64(cores) * 100))
	}
	return Load{
		Raw:     fmt.Sprintf("%.2f %.2f %.2f", c.avg(0), c.avg(1), c.avg(2)),
		One:     int(math.Round(c.avg(0) * 100)),
		Cores:   cores,
		Percent: percent,
	}
}

func humanDuration(d time.Duration) string {
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hours, mins)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, mins)
	}
	return fmt.Sprintf("%dm", mins)
}

// Uptime reads the system uptime.
func (c *Collector) Uptime() Uptime {
	fields := strings.Fields(c.readFile("/proc/uptime"))
	seconds := 0.0
	if len(fields) > 0 {
		seconds, _ = strconv.ParseFloat(fields[0], 64)
	}
	d := time.Duration(seconds) * time.Second
	return Uptime{Seconds: int(seconds), Human: humanDuration(d)}
}

// Memory reads RAM usage.
func (c *Collector) Memory() Memory {
	total, available := 0, 0
	for _, line := range strings.Split(c.readFile("/proc/meminfo"), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		n, _ := strconv.Atoi(fields[1]) // kB
		switch fields[0] {
		case "MemTotal:":
			total = n / 1024
		case "MemAvailable:":
			available = n / 1024
		}
	}
	usedPercent := 0
	if total > 0 {
		usedPercent = (total - available) * 100 / total
	}
	return Memory{TotalMB: total, AvailableMB: available, UsedPercent: usedPercent}
}

// Disk reads storage usage of the configured path (falling back to /).
func (c *Collector) Disk() Disk {
	path := c.cfg.DiskPath
	if exists, _ := c.fs.Stat(path); !exists {
		path = "/"
	}
	total, free, err := c.fs.Statfs(path)
	if err != nil {
		return Disk{}
	}
	usedPercent := 0
	if total > 0 {
		usedPercent = int((total - free) * 100 / total)
	}
	return Disk{
		Free:        fmt.Sprintf("%.1f", float64(free)/1e9),
		UsedPercent: usedPercent,
	}
}

func (c *Collector) wifi() (quality, dbm int) {
	quality, dbm = -1, -1
	prefix := c.cfg.WifiInterface + ":"
	for _, line := range strings.Split(c.readFile("/proc/net/wireless"), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		fields := strings.Fields(strings.SplitN(line, ":", 2)[1])
		if len(fields) < 3 {
			return
		}
		quality, _ = strconv.Atoi(strings.TrimSuffix(fields[1], "."))
		dbm, _ = strconv.Atoi(strings.TrimSuffix(fields[2], "."))
		return
	}
	return
}

// Network reads Wi-Fi signal and interface counters.
func (c *Collector) Network() Net {
	base := "/sys/class/net/" + c.cfg.WifiInterface + "/statistics/"
	rx, tx := c.readInt64(base+"rx_bytes"), c.readInt64(base+"tx_bytes")
	q, dbm := c.wifi()
	return Net{
		RX:          fmt.Sprintf("%.0f", float64(rx)/1e6),
		TX:          fmt.Sprintf("%.0f", float64(tx)/1e6),
		WifiQuality: q,
		WifiDBM:     dbm,
	}
}

func atof(s string) float64 {
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func (c *Collector) healthFrom(cpuT, batT float64, loadPct, memPct, diskPct int) Health {
	level := 0 // 0 ok, 1 busy/warm, 2 hot/heavy
	var issues []string
	add := func(l int, format string, args ...any) {
		if l > level {
			level = l
		}
		issues = append(issues, fmt.Sprintf(format, args...))
	}

	if cpuT >= c.health.CPUHot {
		add(2, "CPU %.0f°C", cpuT)
	} else if cpuT >= c.health.CPUWarn {
		add(1, "CPU %.0f°C", cpuT)
	}
	if batT >= c.health.BatteryHot {
		add(2, "battery %.0f°C", batT)
	} else if batT >= c.health.BatteryWarn {
		add(1, "battery %.0f°C", batT)
	}
	if loadPct >= c.health.LoadHot {
		add(2, "load %d%%", loadPct)
	} else if loadPct >= c.health.LoadWarn {
		add(1, "load %d%%", loadPct)
	}
	if memPct >= c.health.MemoryHot {
		add(2, "RAM %d%%", memPct)
	} else if memPct >= c.health.MemoryWarn {
		add(1, "RAM %d%%", memPct)
	}
	if diskPct >= c.health.DiskHot {
		add(2, "disk %d%%", diskPct)
	} else if diskPct >= c.health.DiskWarn {
		add(1, "disk %d%%", diskPct)
	}

	text := "all good - the phone is happy"
	if level == 1 {
		text = "busy / warm: " + strings.Join(issues, " · ")
	} else if level == 2 {
		text = "hot / heavy: " + strings.Join(issues, " · ")
	}
	labels := []string{"ok", "warn", "hot"}
	return Health{Level: level, Label: labels[level], Text: text}
}

// Snapshot collects every metric once.
func (c *Collector) Snapshot() Snapshot {
	bat := c.Battery()
	cpuPct := c.CPUPercent()
	cpuT := c.CPUTemp()
	load := c.Load()
	mem := c.Memory()
	dsk := c.Disk()
	return Snapshot{
		Time:     time.Now().Format(time.RFC3339),
		Battery:  bat,
		CPU:      CPU{Percent: cpuPct, Temp: cpuT, Cores: runtime.NumCPU()},
		Uptime:   c.Uptime(),
		Load:     load,
		Memory:   mem,
		Disk:     dsk,
		Net:      c.Network(),
		Services: []Service{},
		Health:   c.healthFrom(atof(cpuT), atof(bat.Temp), load.Percent, mem.UsedPercent, dsk.UsedPercent),
	}
}
