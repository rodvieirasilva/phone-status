package alerts

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func at(hour, min int) time.Time {
	return time.Date(2026, 12, 13, hour, min, 0, 0, time.Local)
}

func TestInQuietHours(t *testing.T) {
	cases := []struct {
		t     time.Time
		start string
		end   string
		want  bool
	}{
		{at(22, 59), "23:00", "07:00", false},
		{at(23, 0), "23:00", "07:00", true},
		{at(3, 0), "23:00", "07:00", true},
		{at(7, 0), "23:00", "07:00", false},
		{at(12, 0), "13:00", "14:00", false},
		{at(13, 30), "13:00", "14:00", true},
		{at(12, 0), "", "", false},
		{at(12, 0), "nope", "07:00", false},
		{at(12, 0), "12:00", "12:00", false},
	}
	for _, c := range cases {
		if got := InQuietHours(c.t, c.start, c.end); got != c.want {
			t.Errorf("InQuietHours(%s, %q, %q) = %v, want %v", c.t.Format("15:04"), c.start, c.end, got, c.want)
		}
	}
}

func newMonitor(now *time.Time, sent *[]string) *Monitor {
	return &Monitor{
		Low:      20,
		Cooldown: time.Hour,
		Now:      func() time.Time { return *now },
		Notify: func(text string) error {
			*sent = append(*sent, text)
			return nil
		},
	}
}

func TestTickThresholdAndCooldown(t *testing.T) {
	now := at(12, 0)
	var sent []string
	m := newMonitor(&now, &sent)

	if m.Tick(50, "Discharging", "ok") {
		t.Fatal("healthy battery must not alert")
	}
	if !m.Tick(15, "Discharging", "ok") {
		t.Fatal("low battery must alert")
	}
	if m.Tick(15, "Discharging", "ok") {
		t.Fatal("cooldown must suppress the repeat")
	}
	now = now.Add(61 * time.Minute)
	if !m.Tick(15, "Discharging", "ok") {
		t.Fatal("cooldown elapsed: must alert again")
	}
	// Recovery resets the state: the next drop alerts immediately.
	m.Tick(80, "Charging", "ok")
	if !m.Tick(10, "Discharging", "ok") {
		t.Fatal("a new drop must alert without waiting for the cooldown")
	}
	if len(sent) != 3 {
		t.Fatalf("sent %d messages: %v", len(sent), sent)
	}
}

func TestTickQuietHours(t *testing.T) {
	now := at(1, 0) // inside 23:00-07:00
	var sent []string
	m := newMonitor(&now, &sent)
	m.QuietStart, m.QuietEnd = "23:00", "07:00"
	if m.Tick(5, "Discharging", "ok") {
		t.Fatal("must stay silent at night")
	}
	now = at(7, 30)
	if !m.Tick(5, "Discharging", "ok") {
		t.Fatal("must alert after quiet hours when still low")
	}
	if len(sent) != 1 {
		t.Fatalf("sent: %v", sent)
	}
}

func TestTickNotifyErrorRetries(t *testing.T) {
	now := at(12, 0)
	calls := 0
	m := &Monitor{
		Low: 20,
		Now: func() time.Time { return now },
		Notify: func(string) error {
			calls++
			return errors.New("waxum down")
		},
	}
	if m.Tick(5, "", "") {
		t.Fatal("a failed send must not count as sent")
	}
	if m.Tick(5, "", "") {
		t.Fatal("still failing")
	}
	if calls != 2 {
		t.Fatalf("calls: %d", calls)
	}
}

func TestTickIgnoresUnreadable(t *testing.T) {
	now := at(12, 0)
	var sent []string
	m := newMonitor(&now, &sent)
	if m.Tick(-1, "", "") {
		t.Fatal("unknown battery must not alert")
	}
	if (&Monitor{Low: 20}).Tick(5, "", "") {
		t.Fatal("a nil notifier must not panic or alert")
	}
}

func TestFormat(t *testing.T) {
	now := at(12, 5)
	m := &Monitor{Message: "b={battery} s={status} h={health} t={time} n={host}", Host: "motog8power", Now: func() time.Time { return now }}
	got := m.format(15, "Discharging", "busy", now)
	if got != "b=15 s=Discharging h=busy t=12:05 n=motog8power" {
		t.Fatalf("got %q", got)
	}
	if DisplayName("") == "" || DisplayName("phone") != "phone" {
		t.Fatal("DisplayName fallback")
	}
	m = &Monitor{Render: func(p int, s, h string) string { return strings.Repeat("x", p) }}
	if m.format(3, "", "", now) != "xxx" {
		t.Fatal("Render must win")
	}
	// No message and no render: the built-in default is used.
	m = &Monitor{}
	if def := m.format(9, "", "", now); !strings.Contains(def, "9%") {
		t.Fatalf("default message: %q", def)
	}
}
