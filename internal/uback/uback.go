// Package uback reads the UBack Android backup app state: the live progress
// from its foreground notification and the last runs from its preferences.
package uback

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/updates"
)

// Update is the installed app compared to its latest GitHub release.
type Update struct {
	State   string `json:"state"` // ok | available | unknown | disabled
	Current string `json:"current,omitempty"`
	Latest  string `json:"latest,omitempty"`
	URL     string `json:"url,omitempty"`
	Text    string `json:"text"`
}

// Status is what UBack is doing and how the last run went.
type Status struct {
	Installed       bool   `json:"installed"`
	Running         bool   `json:"running"`
	Version         string `json:"version,omitempty"`
	Update          Update `json:"update"`
	UpdateAvailable bool   `json:"update_available"`
	// VersionLine is what the dashboard shows: the version, plus the release
	// when an update is available.
	VersionLine string `json:"version_line"`
	Title       string `json:"title,omitempty"`
	Summary     string `json:"summary,omitempty"`
	Detail      string `json:"detail,omitempty"`
	Percent     int    `json:"percent"` // -1 when not running / unknown

	LastRunAt      string `json:"last_run_at,omitempty"`
	LastRunStatus  string `json:"last_run_status,omitempty"`
	LastSuccess    string `json:"last_success,omitempty"`
	LastSuccessAge string `json:"last_success_age,omitempty"`
	TotalRuns      int64  `json:"total_runs,omitempty"`
	// Epoch seconds for the dashboard's client-side relative time.
	LastRunTS     int64 `json:"last_run_ts,omitempty"`
	LastSuccessTS int64 `json:"last_success_ts,omitempty"`

	// Pre-rendered lines for templates and messages, in display order:
	// running, progress, detail, last run, last success.
	RunningText     string `json:"running_text"`
	ProgressText    string `json:"progress_text"`
	DetailText      string `json:"detail_text"`
	LastRunText     string `json:"last_run_text"`
	LastSuccessText string `json:"last_success_text"`
	UpdateText      string `json:"update_text"`
}

// SetUpdate stores the update check result, keeping the rendered line in
// sync.
func (st *Status) SetUpdate(u Update) {
	st.Update = u
	st.UpdateText = u.Text
	st.refreshLine()
}

// refreshLine renders the dashboard line: "1.4.0" or "1.4.0 → v1.5.0".
func (st *Status) refreshLine() {
	st.UpdateAvailable = st.Update.State == "available"
	st.VersionLine = st.Version
	if st.UpdateAvailable && st.Update.Latest != "" {
		st.VersionLine += " → " + st.Update.Latest
	}
}

// CompareVersion returns the Update for the installed version against the
// latest release tag.
func CompareVersion(current, latest string) Update {
	u := Update{State: "unknown", Text: "update unknown", Current: current, Latest: latest}
	if current == "" || latest == "" {
		return u
	}
	if updates.Newer(current, latest) {
		u.State = "available"
		u.Text = "update available: " + current + " -> " + latest
		return u
	}
	u.State = "ok"
	u.Text = "up to date (" + current + ")"
	return u
}

// Reader reads UBack's state on the phone.
type Reader struct {
	// StateDir is the app's data dir (/data/data/<package>).
	StateDir string
	// Package selects the notification; empty means the header is not filtered.
	Package string
	// NotificationCommand prints dumpsys-like notification output.
	NotificationCommand []string
	// VersionCommand is run with the package appended to read versionName.
	VersionCommand []string
	// ServiceCommand is run with the package appended to see whether the
	// backup foreground service is up (the notification can be missing).
	ServiceCommand []string
	ReadFile       func(string) ([]byte, error)
	Run            func([]string) ([]byte, error)
	Now            func() time.Time
}

// commandTimeout bounds one dumpsys call.
const commandTimeout = 5 * time.Second

// New returns a Reader with the real filesystem and exec.
func New(stateDir, pkg string) Reader {
	return Reader{
		StateDir:            stateDir,
		Package:             pkg,
		NotificationCommand: []string{"dumpsys", "notification", "--noredact"},
		VersionCommand:      []string{"dumpsys", "package"},
		ServiceCommand:      []string{"dumpsys", "activity", "services"},
		ReadFile:            os.ReadFile,
		Run: func(args []string) ([]byte, error) {
			// dumpsys can stall; never let it hang the caller.
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			return exec.CommandContext(ctx, args[0], args[1:]...).Output()
		},
	}
}

func (r Reader) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Status reads the preferences (history), the notification (live) and the
// installed version.
func (r Reader) Status() Status {
	st := Status{Percent: -1, Update: Update{State: "disabled", Text: "update check off"}}
	// The installed package version proves the app is there even when it has
	// no state files yet (fresh install or cleared data).
	if len(r.VersionCommand) > 0 && r.Run != nil && r.Package != "" {
		args := append(append([]string{}, r.VersionCommand...), r.Package)
		if out, err := r.Run(args); err == nil {
			st.Version = parseVersion(string(out))
			st.Installed = st.Version != ""
		}
	}
	prefs := r.prefs()
	if prefs != nil {
		st.Installed = true
		r.history(&st, prefs)
	}
	if len(r.NotificationCommand) > 0 && r.Run != nil {
		if out, err := r.Run(r.NotificationCommand); err == nil {
			if n, ok := parseNotification(string(out), r.Package); ok {
				st.Installed = true
				st.Title, st.Summary, st.Detail = n.title, n.summary, n.detail
				st.Percent = n.percent
				st.Running = n.running
			}
		}
	}
	// The foreground service is the authoritative "running" signal: the
	// notification may be absent, muted or already replaced by a stale one.
	if len(r.ServiceCommand) > 0 && r.Run != nil && r.Package != "" {
		args := append(append([]string{}, r.ServiceCommand...), r.Package)
		if out, err := r.Run(args); err == nil && serviceRunning(string(out)) {
			st.Installed = true
			st.Running = true
		}
	}
	r.render(&st)
	return st
}

// serviceRunning reports whether UBack's backup foreground service is up in
// dumpsys activity services output.
func serviceRunning(out string) bool {
	if !strings.Contains(out, "BackupForegroundService") {
		return false
	}
	// A lingering record without the foreground flag is not a running backup.
	return strings.Contains(out, "isForeground=true")
}

// parseVersion finds "versionName=1.2.3" in dumpsys package output.
func parseVersion(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "versionName="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// prefs parses shared_prefs/uback_execution_state.xml. Nil when missing.
func (r Reader) prefs() map[string]string {
	if r.ReadFile == nil || r.StateDir == "" {
		return nil
	}
	b, err := r.ReadFile(filepath.Join(r.StateDir, "shared_prefs", "uback_execution_state.xml"))
	if err != nil {
		return nil
	}
	// Android writes <map><long name=.. value=../><string .../></map>;
	// ",any" matches the children whatever their type element is.
	var doc struct {
		Entries []struct {
			Name string `xml:"name,attr"`
			Attr string `xml:"value,attr"`
			Text string `xml:",chardata"`
		} `xml:",any"`
	}
	if err := xml.Unmarshal(b, &doc); err != nil {
		return nil
	}
	out := make(map[string]string, len(doc.Entries))
	for _, e := range doc.Entries {
		// <long ... value="1"/> keeps it in an attribute,
		// <string name="...">text</string> in the content.
		if e.Attr != "" {
			out[e.Name] = e.Attr
		} else {
			out[e.Name] = e.Text
		}
	}
	return out
}

// execution is one entry of recent_executions_json.
type execution struct {
	FinishedAtMs int64  `json:"finishedAtMs"`
	Status       string `json:"status"`
	Transferred  int    `json:"transferred"`
	Skipped      int    `json:"skipped"`
	Failed       int    `json:"failed"`
	ErrorCount   int    `json:"errorCount"`
	Trigger      string `json:"trigger"`
}

// history fills the last run and last success from the prefs.
func (r Reader) history(st *Status, prefs map[string]string) {
	if v, err := strconv.ParseInt(prefs["totalRuns"], 10, 64); err == nil {
		st.TotalRuns = v
	}
	if ms, err := strconv.ParseInt(prefs["lastRunAtMs"], 10, 64); err == nil && ms > 0 {
		st.LastRunAt = msToRFC3339(ms)
		st.LastRunTS = ms / 1000
	}
	if ms, err := strconv.ParseInt(prefs["lastSuccessfulRunAtMs"], 10, 64); err == nil && ms > 0 {
		at := time.UnixMilli(ms)
		st.LastSuccess = msToRFC3339(ms)
		st.LastSuccessAge = shortDuration(r.now().Sub(at))
		st.LastSuccessTS = ms / 1000
	}
	var runs []execution
	if raw := prefs["recent_executions_json"]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &runs); err == nil && len(runs) > 0 {
			sort.Slice(runs, func(i, j int) bool { return runs[i].FinishedAtMs > runs[j].FinishedAtMs })
			last := runs[0]
			st.LastRunStatus = last.Status
			st.LastRunAt = msToRFC3339(last.FinishedAtMs)
			st.LastRunTS = last.FinishedAtMs / 1000
			st.Summary = fmt.Sprintf("transferred %d · skipped %d · failed %d",
				last.Transferred, last.Skipped, last.Failed)
		}
	}
}

func msToRFC3339(ms int64) string {
	return time.UnixMilli(ms).Format(time.RFC3339)
}

// notification is the parsed live notification.
type notification struct {
	title   string
	summary string
	detail  string
	percent int
	running bool
}

// FLAG_ONGOING_EVENT: the progress notification is ongoing, the completion
// one is not.
const flagOngoing = 0x2

// parseNotification finds the record of pkg in dumpsys notification output.
// Extras are indented lines like "android.title=String (UBack • ...)".
func parseNotification(out, pkg string) (notification, bool) {
	n := notification{percent: -1}
	inRecord, inExtras := false, false
	var flags int
	found := false
	extras := map[string]string{}
	lastKey := ""
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "NotificationRecord(") {
			inRecord = pkg == "" || strings.Contains(trimmed, "pkg="+pkg+" ")
			if inRecord {
				found = true
				flags = 0
			}
			inExtras = false
			continue
		}
		if !inRecord {
			continue
		}
		if v, ok := strings.CutPrefix(trimmed, "flags="); ok && !inExtras {
			if parsed, err := strconv.ParseInt(strings.TrimPrefix(v, "0x"), 16, 64); err == nil {
				flags = int(parsed)
			}
		}
		if trimmed == "extras={" {
			inExtras = true
			continue
		}
		if !inExtras {
			continue
		}
		if trimmed == "}" {
			inExtras = false
			continue
		}
		if key, value, ok := strings.Cut(trimmed, "="); ok {
			lastKey = key
			extras[key] = value
		} else if lastKey != "" {
			// A multi-line extra value continues without a key.
			extras[lastKey] += "\n" + trimmed
		}
	}
	if !found {
		return n, false
	}
	n.title = extraString(extras["android.title"])
	n.summary = extraString(extras["android.text"])
	if big := extraString(extras["android.bigText"]); big != "" {
		first, rest, hasRest := strings.Cut(big, "\n")
		n.summary = first
		if hasRest {
			n.detail = strings.TrimSpace(rest)
		}
	}
	progress, _ := extraInt(extras["android.progress"])
	progressMax, _ := extraInt(extras["android.progressMax"])
	n.running = flags&flagOngoing != 0
	if n.running && progressMax > 0 && progress >= 0 {
		n.percent = progress * 100 / progressMax
	}
	return n, true
}

// extraString parses `String (text)`.
func extraString(v string) string {
	v = strings.TrimSpace(v)
	if after, ok := strings.CutPrefix(v, "String ("); ok {
		return strings.TrimSuffix(after, ")")
	}
	return v
}

// extraInt parses `Integer (42)`.
func extraInt(v string) (int, bool) {
	v = strings.TrimSpace(v)
	inner, ok := strings.CutPrefix(v, "Integer (")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSuffix(inner, ")"))
	return n, err == nil
}

// render fills the display lines.
func (r Reader) render(st *Status) {
	st.UpdateText = st.Update.Text
	st.refreshLine()
	if !st.Installed {
		st.RunningText = "UBack not installed"
		st.LastRunText = "no UBack state found"
		st.ProgressText = "no progress reported"
		return
	}
	if st.Running {
		st.RunningText = "running"
		if st.Percent >= 0 {
			st.RunningText = fmt.Sprintf("running %d%%", st.Percent)
		}
	} else {
		st.RunningText = "not running"
	}
	st.ProgressText = st.Summary
	st.DetailText = st.Detail
	if st.ProgressText == "" {
		st.ProgressText = "no progress reported"
	}
	st.LastRunText = "no run recorded yet"
	if st.LastRunAt != "" {
		st.LastRunText = "last run " + st.LastRunStatus + " at " + localTime(st.LastRunAt)
	}
	// Same shape as the mail backup's last_success_text.
	st.LastSuccessText = "never"
	if st.LastSuccess != "" {
		st.LastSuccessText = localTime(st.LastSuccess) + " (" + st.LastSuccessAge + " ago)"
	}
}

// localTime renders an RFC3339 timestamp as local HH:MM on its date.
func localTime(s string) string {
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return at.Local().Format("2006-01-02 15:04")
}

// shortDuration renders an age compactly: 3m, 5h12m, 2d4h.
func shortDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	d = d.Truncate(time.Minute)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh%dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd%dh", int(d.Hours())/24, int(d.Hours())%24)
	}
}
