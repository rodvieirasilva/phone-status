// Package alerts decides when a battery alert should be sent: it applies
// the low-battery threshold, quiet hours and a cooldown between repeats.
package alerts

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/config"
)

// Notifier sends one alert text.
type Notifier func(text string) error

// Monitor is the battery alert state machine. Call Tick on every sample.
type Monitor struct {
	Low        int    // alert at or below this percentage
	QuietStart string // "HH:MM", empty disables quiet hours
	QuietEnd   string
	Cooldown   time.Duration
	Message    string // template with {battery} {status} {health} {host} {time}
	Host       string // display name; defaults to the machine hostname
	Now        func() time.Time
	Notify     Notifier
	Render     func(percent int, status, health string) string

	active   bool
	lastSent time.Time
}

// InQuietHours reports whether t falls inside the quiet window. A window
// whose start is after its end wraps around midnight (23:00-07:00).
func InQuietHours(t time.Time, start, end string) bool {
	from, ok := config.ParseClock(start)
	if !ok {
		return false
	}
	to, ok := config.ParseClock(end)
	if !ok {
		return false
	}
	m := t.Hour()*60 + t.Minute()
	if from == to {
		return false
	}
	if from < to {
		return m >= from && m < to
	}
	return m >= from || m < to
}

// Tick feeds one battery sample through the monitor. It returns true when an
// alert was sent. percent < 0 (unreadable) is ignored.
func (m *Monitor) Tick(percent int, status, health string) bool {
	if m.Notify == nil || percent < 0 {
		return false
	}
	now := time.Now()
	if m.Now != nil {
		now = m.Now()
	}
	if percent > m.Low {
		m.active = false // recovered: a later drop alerts again
		return false
	}
	if InQuietHours(now, m.QuietStart, m.QuietEnd) {
		return false
	}
	if m.active && now.Sub(m.lastSent) < m.Cooldown {
		return false
	}
	if err := m.Notify(m.format(percent, status, health, now)); err != nil {
		return false // try again on the next tick
	}
	m.active = true
	m.lastSent = now
	return true
}

func (m *Monitor) format(percent int, status, health string, now time.Time) string {
	if m.Render != nil {
		return m.Render(percent, status, health)
	}
	msg := m.Message
	if msg == "" {
		msg = config.Defaults().Alerts.Message
	}
	host := m.Host
	if host == "" {
		host = Hostname()
	}
	return Expand(msg, map[string]string{
		"battery": strconv.Itoa(percent),
		"status":  status,
		"health":  health,
		"host":    host,
		"time":    now.Format("15:04"),
	})
}

// DisplayName is the configured name, falling back to the hostname.
func DisplayName(configured string) string {
	if configured != "" {
		return configured
	}
	return Hostname()
}

// Expand replaces {key} placeholders in template.
func Expand(template string, values map[string]string) string {
	for k, v := range values {
		template = strings.ReplaceAll(template, "{"+k+"}", v)
	}
	return template
}

// Hostname returns the machine name, or "phone-status" when unknown.
func Hostname() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "phone-status"
	}
	return h
}
