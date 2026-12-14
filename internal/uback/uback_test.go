package uback

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// runningNotification mirrors the progress notification built by
// BackupNotifications.progress (ongoing, big text, 1000-step progress bar).
const runningNotification = `
    NotificationRecord(0x01: pkg=uback.rodvieirasilva.github.io user=UserHandle{0} id=4202 tag=null importance=2 key=k: Notification(channel=uback_backup_channel shortcut=null contentView=null vibrate=null sound=null defaults=0x0 flags=0x2|0x40 color=0x00000000 vis=PRIVATE))
      uid=10291 userId=0
      flags=0x2
      when=1797210000000
      extras={
          android.title=String (UBack • Backing up media (42%))
          android.text=String (50 / 120 • 70 remaining (1.2 GB / 3.4 GB) • Elapsed 2m • ETA ~5m)
          android.bigText=String (50 / 120 • 70 remaining (1.2 GB / 3.4 GB) • Elapsed 2m • ETA ~5m
Uploading file: photo.jpg (30% • 1.0 MB / 3.3 MB))
          android.progress=Integer (420)
          android.progressMax=Integer (1000)
          android.progressIndeterminate=Boolean (false)
      }
`

func TestParseNotificationComplete(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata", "notification-complete.txt"))
	if err != nil {
		t.Fatal(err)
	}
	n, ok := parseNotification(string(b), "uback.rodvieirasilva.github.io")
	if !ok {
		t.Fatal("record not found")
	}
	if n.running {
		t.Fatal("a completion notification is not running")
	}
	if n.title != "UBack • Backup complete" || n.summary != "Transferred: 106 • Skipped: 4 • Failed: 0" {
		t.Fatalf("notification: %+v", n)
	}
	if n.percent != -1 {
		t.Fatalf("percent must be unknown when not running: %d", n.percent)
	}
}

func TestParseNotificationRunning(t *testing.T) {
	n, ok := parseNotification(runningNotification, "uback.rodvieirasilva.github.io")
	if !ok || !n.running {
		t.Fatalf("running record: %+v ok=%v", n, ok)
	}
	if n.percent != 42 {
		t.Fatalf("percent: %d", n.percent)
	}
	if !strings.HasPrefix(n.summary, "50 / 120") || !strings.HasPrefix(n.detail, "Uploading file") {
		t.Fatalf("big text split: summary=%q detail=%q", n.summary, n.detail)
	}
	if _, ok := parseNotification(runningNotification, "other.package"); ok {
		t.Fatal("another package must not match")
	}
	if n, _ := parseNotification("no records here", ""); n.percent != -1 {
		t.Fatalf("empty input: %+v", n)
	}
}

func writePrefs(t *testing.T, dir, content string) {
	t.Helper()
	p := filepath.Join(dir, "shared_prefs", "uback_execution_state.xml")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const prefsXML = `<?xml version='1.0' encoding='utf-8' standalone='yes' ?>
<map>
    <long name="totalFilesSkipped" value="90" />
    <long name="successfulRuns" value="10" />
    <long name="totalRuns" value="12" />
    <long name="lastSuccessfulRunAtMs" value="1797210700222" />
    <long name="lastRunAtMs" value="1797210700222" />
    <string name="recent_executions_json">[{&quot;finishedAtMs&quot;:1797200000000,&quot;status&quot;:&quot;completed&quot;,&quot;transferred&quot;:10,&quot;skipped&quot;:1,&quot;failed&quot;:0},{&quot;finishedAtMs&quot;:1797210700222,&quot;status&quot;:&quot;completed&quot;,&quot;transferred&quot;:106,&quot;skipped&quot;:4,&quot;failed&quot;:0}]</string>
</map>
`

func TestStatus(t *testing.T) {
	dir := t.TempDir()
	writePrefs(t, dir, prefsXML)
	r := New(dir, "uback.rodvieirasilva.github.io")
	r.Now = func() time.Time { return time.UnixMilli(1797210700222).Add(90 * time.Minute) }
	r.NotificationCommand = nil // no dumpsys on the host
	st := r.Status()

	if !st.Installed || st.Running {
		t.Fatalf("status: %+v", st)
	}
	if st.TotalRuns != 12 || st.LastRunStatus != "completed" {
		t.Fatalf("history: %+v", st)
	}
	if !strings.Contains(st.Summary, "transferred 106") {
		t.Fatalf("summary must come from the newest run: %q", st.Summary)
	}
	if st.LastSuccessAge != "1h30m" || st.RunningText != "not running" {
		t.Fatalf("render: %+v", st)
	}
	if strings.Contains(st.LastRunText, "last success") {
		t.Fatalf("last run and last success are separate lines: %q", st.LastRunText)
	}
	if !strings.HasSuffix(st.LastSuccessText, "(1h30m ago)") {
		t.Fatalf("last success text: %q", st.LastSuccessText)
	}
	if st.LastSuccessTS != 1797210700 || st.LastRunTS != 1797210700 {
		t.Fatalf("epochs: run=%d success=%d", st.LastRunTS, st.LastSuccessTS)
	}
}

func TestLastSuccessNever(t *testing.T) {
	dir := t.TempDir()
	writePrefs(t, dir, `<map><long name="lastRunAtMs" value="1797210700222" /></map>`)
	r := New(dir, "p")
	r.NotificationCommand, r.VersionCommand, r.ServiceCommand = nil, nil, nil
	st := r.Status()
	if st.LastSuccessText != "never" || !strings.Contains(st.LastRunText, "at ") {
		t.Fatalf("no success recorded: %+v", st)
	}
}

func TestStatusRunning(t *testing.T) {
	dir := t.TempDir()
	writePrefs(t, dir, prefsXML)
	r := New(dir, "uback.rodvieirasilva.github.io")
	r.Run = func([]string) ([]byte, error) { return []byte(runningNotification), nil }
	st := r.Status()
	if !st.Running || st.Percent != 42 || st.RunningText != "running 42%" {
		t.Fatalf("running: %+v", st)
	}
	if st.DetailText != "Uploading file: photo.jpg (30% • 1.0 MB / 3.3 MB)" {
		t.Fatalf("detail: %q", st.DetailText)
	}
}

// serviceDump mirrors `dumpsys activity services <pkg>` for the backup
// foreground service.
const serviceDumpRunning = `ACTIVITY MANAGER SERVICES (dumpsys activity services)
  * ServiceRecord{4f2a1 uback.rodvieirasilva.github.io/.BackupForegroundService}
    intent={cmp=uback.rodvieirasilva.github.io/.BackupForegroundService}
    packageName=uback.rodvieirasilva.github.io
    processName=uback.rodvieirasilva.github.io
    isForeground=true foregroundId=4202 foregroundNoti=Notification(channel=uback_backup_channel)
`

const serviceDumpStopped = `ACTIVITY MANAGER SERVICES (dumpsys activity services)
  (nothing)
`

func TestServiceRunning(t *testing.T) {
	if !serviceRunning(serviceDumpRunning) {
		t.Fatal("a foreground backup service must count as running")
	}
	if serviceRunning(serviceDumpStopped) {
		t.Fatal("no service must not count as running")
	}
	// A lingering record without the foreground flag is not a running backup.
	if serviceRunning(strings.Replace(serviceDumpRunning, "isForeground=true", "", 1)) {
		t.Fatal("a non-foreground record must not count")
	}
}

func TestStatusRunningFromService(t *testing.T) {
	// The notification is absent/stale, the service is up: still running.
	r := New(t.TempDir(), "p")
	r.NotificationCommand = nil
	r.VersionCommand = nil
	r.Run = func(args []string) ([]byte, error) {
		if args[0] == "dumpsys" && args[1] == "activity" && args[len(args)-1] == "p" {
			return []byte(serviceDumpRunning), nil
		}
		return nil, os.ErrNotExist
	}
	st := r.Status()
	if !st.Running || st.RunningText != "running" {
		t.Fatalf("service-based running: %+v", st)
	}
	r.Run = func([]string) ([]byte, error) { return []byte(serviceDumpStopped), nil }
	if st := r.Status(); st.Running {
		t.Fatalf("stopped service: %+v", st)
	}
}

func TestStatusInstalledOnlyByNotification(t *testing.T) {
	r := New(t.TempDir(), "uback.rodvieirasilva.github.io")
	r.Run = func([]string) ([]byte, error) { return []byte(runningNotification), nil }
	if st := r.Status(); !st.Installed || !st.Running {
		t.Fatalf("a notification alone proves it is installed: %+v", st)
	}
}

func TestStatusMissing(t *testing.T) {
	r := New(filepath.Join(t.TempDir(), "nope"), "")
	r.NotificationCommand = nil
	st := r.Status()
	if st.Installed || st.RunningText != "UBack not installed" || st.LastRunText != "no UBack state found" {
		t.Fatalf("missing: %+v", st)
	}
	if st.ProgressText != "no progress reported" {
		t.Fatalf("progress: %q", st.ProgressText)
	}
	// Bad XML and a failing dumpsys must not panic.
	dir := t.TempDir()
	writePrefs(t, dir, "not xml")
	r = New(dir, "p")
	r.Run = func([]string) ([]byte, error) { return nil, os.ErrNotExist }
	if st := r.Status(); st.Installed {
		t.Fatalf("bad xml: %+v", st)
	}
}

func TestVersionAndUpdate(t *testing.T) {
	out := "Packages:\n  Package [uback.rodvieirasilva.github.io] (abc):\n    versionCode=12400 minSdk=26\n    versionName=1.4.0\n"
	if got := parseVersion(out); got != "1.4.0" {
		t.Fatalf("version: %q", got)
	}
	if got := parseVersion("no version here"); got != "" {
		t.Fatalf("missing version: %q", got)
	}

	r := New(t.TempDir(), "p") // no prefs, no notification: the package is enough
	r.Run = func(args []string) ([]byte, error) {
		if args[0] == "dumpsys" && args[1] == "package" && args[len(args)-1] == "p" {
			return []byte(out), nil
		}
		return nil, os.ErrNotExist
	}
	st := r.Status()
	if st.Version != "1.4.0" || !st.Installed {
		t.Fatalf("status: %+v", st)
	}
	if st.RunningText != "not running" {
		t.Fatalf("installed without state must not say 'not installed': %q", st.RunningText)
	}

	cases := []struct {
		current, latest string
		state           string
	}{
		{"1.4.0", "v1.4.0", "ok"},
		{"1.3.0", "v1.4.0", "available"},
		{"", "v1.4.0", "unknown"},
		{"1.4.0", "", "unknown"},
	}
	for _, c := range cases {
		u := CompareVersion(c.current, c.latest)
		if u.State != c.state {
			t.Errorf("CompareVersion(%q, %q) = %+v", c.current, c.latest, u)
		}
	}
	st.Version = "1.3.0"
	st.SetUpdate(CompareVersion(st.Version, "v1.4.0"))
	if !strings.HasPrefix(st.UpdateText, "update available") || st.Update.State != "available" {
		t.Fatalf("set update: %+v text=%q", st.Update, st.UpdateText)
	}
	if !st.UpdateAvailable || st.VersionLine != "1.3.0 → v1.4.0" {
		t.Fatalf("line: %q available=%v", st.VersionLine, st.UpdateAvailable)
	}
	st.Version = "1.4.0"
	st.SetUpdate(CompareVersion(st.Version, "v1.4.0"))
	if st.UpdateAvailable || st.VersionLine != "1.4.0" {
		t.Fatalf("up to date line: %q available=%v", st.VersionLine, st.UpdateAvailable)
	}
}

func TestUpdateKeepsURL(t *testing.T) {
	u := CompareVersion("1.3.0", "v1.4.0")
	u.URL = "https://github.com/o/uback/releases/tag/v1.4.0"
	st := Status{Version: "1.3.0"}
	st.SetUpdate(u)
	if st.Update.URL != u.URL || !st.UpdateAvailable {
		t.Fatalf("url: %+v", st.Update)
	}
}

func TestShortDuration(t *testing.T) {
	cases := map[time.Duration]string{
		30 * time.Second: "0m",
		5 * time.Minute:  "5m",
		2 * time.Hour:    "2h0m",
		26 * time.Hour:   "1d2h",
		-1:               "0m",
	}
	for d, want := range cases {
		if got := shortDuration(d); got != want {
			t.Errorf("shortDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestLocalTime(t *testing.T) {
	if got := localTime("not a time"); got != "not a time" {
		t.Fatalf("invalid input must pass through: %q", got)
	}
	if got := localTime("2026-12-14T01:11:40Z"); got == "" {
		t.Fatal("valid time")
	}
}
