// Package mail reads the mail backup state (mbsync + cron on the phone):
// accounts, last run, last successful sync, archive size and the mbsync build.
package mail

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Account is one provisioned account, read from accounts.json keys - the
// tokens in that file are never exposed.
type Account struct {
	Name          string `json:"name"`
	Messages      int    `json:"messages"`
	LastMessageAt string `json:"last_message_at,omitempty"`
}

// Update is the mbsync build compared to the latest source.
type Update struct {
	State     string `json:"state"` // ok | available | unknown | disabled
	Current   string `json:"current,omitempty"`
	Latest    string `json:"latest,omitempty"`
	Text      string `json:"text"`
	URL       string `json:"url,omitempty"`
	CheckedAt string `json:"checked_at,omitempty"`
}

// CommitURL is the GitHub page of a commit (isync has no releases to link).
func CommitURL(repo, sha string) string {
	if repo == "" || sha == "" {
		return ""
	}
	return "https://github.com/" + repo + "/commit/" + sha
}

// Status is the whole mail backup state.
type Status struct {
	Path           string    `json:"path"`
	Found          bool      `json:"found"`
	Accounts       []Account `json:"accounts"`
	Running        bool      `json:"running"`
	LastRun        string    `json:"last_run,omitempty"` // ok | failed
	LastRunAt      string    `json:"last_run_at,omitempty"`
	LastRunMessage string    `json:"last_run_message,omitempty"`
	LastSuccess    string    `json:"last_success,omitempty"`
	LastSuccessAge string    `json:"last_success_age,omitempty"`
	Stale          bool      `json:"stale"`
	NextRun        string    `json:"next_run,omitempty"`
	NextRunIn      string    `json:"next_run_in,omitempty"`
	// Epoch seconds for the dashboard's client-side relative time (the
	// browser's clock, so no timezone mismatch).
	LastSuccessTS   int64  `json:"last_success_ts,omitempty"`
	NextRunTS       int64  `json:"next_run_ts,omitempty"`
	Messages        int    `json:"messages"`
	MbsyncVersion   string `json:"mbsync_version,omitempty"`
	MbsyncText      string `json:"mbsync_text,omitempty"`
	MbsyncBuiltAt   string `json:"mbsync_built_at,omitempty"`
	Update          Update `json:"update"`
	UpdateAvailable bool   `json:"update_available"`
	// MbsyncLine is what the dashboard shows: the version, plus the target
	// when an update is available.
	MbsyncLine string `json:"mbsync_line"`

	// RunningSince is the raw state/running-since content while a sync holds
	// the lock; RunningSinceText is its display form ("since 21:44").
	RunningSince     string `json:"running_since,omitempty"`
	RunningSinceText string `json:"running_since_text"`

	// Pre-rendered lines so a dashboard template stays trivial.
	StatusText      string `json:"status_text"`
	LastSuccessText string `json:"last_success_text"`
	NextRunText     string `json:"next_run_text"`
	UpdateText      string `json:"update_text"`
	RunningText     string `json:"running_text"`
}

// Reader reads one mail backup directory.
type Reader struct {
	Base       string
	StaleAfter time.Duration
	// Interval is the cron cadence; when > 0 the next run time is shown.
	Interval time.Duration
	// MbsyncCommand prints the mbsync version ("isync 1.5.1-14-g...") and is
	// only used when state/build-id is missing.
	MbsyncCommand []string
	Run           func([]string) ([]byte, error)
	Now           func() time.Time
	ReadFile      func(string) ([]byte, error)
	WalkDir       func(string, fs.WalkDirFunc) error
	// TryLock reports whether path can be locked right now (false means the
	// sync holds it).
	TryLock func(string) (bool, error)
}

// New returns a Reader for base with the real filesystem.
func New(base string, staleAfter time.Duration) Reader {
	return Reader{
		Base:       base,
		StaleAfter: staleAfter,
		ReadFile:   os.ReadFile,
		WalkDir:    filepath.WalkDir,
		TryLock:    tryLock,
		Run: func(args []string) ([]byte, error) {
			return exec.Command(args[0], args[1:]...).Output()
		},
	}
}

// Running reports whether a sync currently holds the lock at base. It is
// cheap (one flock), unlike Status which walks the archive.
func Running(base string) bool {
	if base == "" {
		return false
	}
	free, err := tryLock(filepath.Join(base, "state", "mail-sync.lock"))
	return err == nil && !free
}

func (r Reader) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r Reader) read(name string) string {
	b, err := r.ReadFile(filepath.Join(r.Base, name))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// Status reads the mail backup state. A missing directory yields
// Found=false and no error.
func (r Reader) Status() Status {
	st := Status{Path: r.Base, Accounts: []Account{}, Update: Update{State: "disabled", Text: "update check off"}}
	if r.Base == "" {
		return st
	}
	if _, err := r.ReadFile(filepath.Join(r.Base, "accounts.json")); err != nil {
		r.render(&st)
		return st
	}
	st.Found = true
	st.Accounts = r.accounts()
	for _, a := range st.Accounts {
		st.Messages += a.Messages
	}
	st.Running = r.running()
	r.runningSince(&st)
	r.lastRun(&st)
	r.lastSuccess(&st)
	r.mbsync(&st)
	if next := NextRun(r.now(), r.Interval); !next.IsZero() {
		st.NextRun = next.Format(time.RFC3339)
		st.NextRunIn = shortDuration(next.Sub(r.now()))
		st.NextRunTS = next.Unix()
	}
	r.render(&st)
	return st
}

// NextRun returns the next run of a cron-like schedule every interval,
// anchored to midnight like cron's "*/N" (so 15m is :00, :15, :30, :45).
// Zero when interval <= 0.
func NextRun(now time.Time, interval time.Duration) time.Time {
	if interval <= 0 {
		return time.Time{}
	}
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	elapsed := now.Sub(midnight)
	next := (elapsed/interval + 1) * interval
	return midnight.Add(next)
}

// accounts lists the account names and their archive size.
func (r Reader) accounts() []Account {
	var names map[string]json.RawMessage
	b, err := r.ReadFile(filepath.Join(r.Base, "accounts.json"))
	if err != nil || json.Unmarshal(b, &names) != nil {
		return []Account{}
	}
	out := make([]Account, 0, len(names))
	for name := range names {
		acc := Account{Name: name}
		acc.Messages, acc.LastMessageAt = r.archive(name)
		out = append(out, acc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// archive counts the archived messages of one account and finds the newest.
func (r Reader) archive(account string) (int, string) {
	if r.WalkDir == nil {
		return 0, ""
	}
	dir := filepath.Join(r.Base, "Maildir", account)
	count := 0
	var newest time.Time
	_ = r.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.Contains(path, string(filepath.Separator)+"cur"+string(filepath.Separator)) {
			return nil
		}
		count++
		if info, err := d.Info(); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	at := ""
	if !newest.IsZero() {
		at = newest.Format(time.RFC3339)
	}
	return count, at
}

// running reports whether the sync holds its lock.
func (r Reader) running() bool {
	if r.TryLock == nil {
		return false
	}
	free, err := r.TryLock(filepath.Join(r.Base, "state", "mail-sync.lock"))
	return err == nil && !free
}

// runningSince reads state/running-since while the sync holds the lock. The
// file is "<epoch> <YYYY-MM-DD HH:MM:SS>"; the formatted time wins because it
// is the phone's own timezone. Empty when the file is missing or unreadable.
func (r Reader) runningSince(st *Status) {
	if !st.Running {
		return // a leftover file from a crashed run is ignored
	}
	line := r.read("state/running-since")
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return
	}
	var at time.Time
	if epoch, err := strconv.ParseInt(fields[0], 10, 64); err == nil {
		at = time.Unix(epoch, 0)
	}
	if len(fields) >= 3 {
		if parsed, err := time.ParseInLocation("2006-01-02 15:04:05", fields[1]+" "+fields[2], at.Location()); err == nil {
			at = parsed
		}
	}
	if at.IsZero() {
		return
	}
	st.RunningSince = line
	st.RunningSinceText = "since " + at.Format("15:04")
}

// lastRun parses state/status: "ok <date> <time> messages=N" or
// "failed <date> <time>" followed by the error message.
func (r Reader) lastRun(st *Status) {
	raw := r.readRaw("state/status")
	lines := strings.SplitN(raw, "\n", 2)
	fields := strings.Fields(lines[0])
	if len(fields) == 0 {
		return
	}
	st.LastRun = fields[0]
	if len(fields) >= 3 {
		st.LastRunAt = fields[1] + " " + fields[2]
	}
	// The archive walk above is the live message count; the messages=N in
	// this file is only the count at the last run, so it is not used.
	if len(lines) > 1 {
		st.LastRunMessage = strings.TrimSpace(lines[1])
	}
}

func (r Reader) readRaw(name string) string {
	b, err := r.ReadFile(filepath.Join(r.Base, name))
	if err != nil {
		return ""
	}
	return string(b)
}

// lastSuccess reads state/last-success (unix seconds).
func (r Reader) lastSuccess(st *Status) {
	sec, err := strconv.ParseInt(r.read("state/last-success"), 10, 64)
	if err != nil || sec <= 0 {
		return
	}
	at := time.Unix(sec, 0)
	st.LastSuccess = at.Format(time.RFC3339)
	st.LastSuccessTS = sec
	age := r.now().Sub(at)
	st.LastSuccessAge = shortDuration(age)
	st.Stale = r.StaleAfter > 0 && age > r.StaleAfter
}

// mbsync reads state/build-id: repo=<git describe>, source=..., built=...
// When the file is missing (a migrated state dir) it asks the binary.
func (r Reader) mbsync(st *Status) {
	for _, line := range strings.Split(r.readRaw("state/build-id"), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch key {
		case "repo":
			st.MbsyncVersion = value
		case "built":
			st.MbsyncBuiltAt = value
		}
	}
	if st.MbsyncVersion == "" && len(r.MbsyncCommand) > 0 && r.Run != nil {
		if out, err := r.Run(r.MbsyncCommand); err == nil {
			st.MbsyncVersion = ParseMbsyncVersion(string(out))
		}
	}
	st.MbsyncText = VersionText(st.MbsyncVersion)
	st.refreshLine()
}

// VersionText renders git describe's "1.5.1-14-g8a1ccdb" as
// "1.5.1-14 (8a1ccdb)" so the commit reads exactly like the update line.
func VersionText(v string) string {
	if i := strings.LastIndex(v, "-g"); i >= 0 {
		return v[:i] + " (" + v[i+2:] + ")"
	}
	return v
}

// ParseMbsyncVersion extracts "1.5.1-14-g8a1ccdb" from "isync 1.5.1-14-g...".
func ParseMbsyncVersion(out string) string {
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return ""
	}
	line := strings.SplitN(out, "\n", 2)[0]
	for _, f := range strings.Fields(line) {
		if f != "" && f[0] >= '0' && f[0] <= '9' && strings.Contains(f, ".") {
			return f
		}
	}
	return ""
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

// SetUpdate stores the update check result, keeping the rendered lines in
// sync.
func (st *Status) SetUpdate(u Update) {
	st.Update = u
	st.UpdateText = u.Text
	st.refreshLine()
}

// refreshLine renders the dashboard line: "v1.5.1-14 (8a1ccdb)" or
// "v1.5.1-14 (8a1ccdb) → 9b2d1c".
func (st *Status) refreshLine() {
	st.UpdateAvailable = st.Update.State == "available"
	st.MbsyncLine = st.MbsyncText
	if st.UpdateAvailable && st.Update.Latest != "" {
		st.MbsyncLine += " → " + st.Update.Latest
	}
}

// CompareBuild returns the Update for a build-id repo value (git describe,
// e.g. v1.5.1-13-ge8a7163) against the latest source commit.
func CompareBuild(buildValue, latestSHA string, now time.Time) Update {
	u := Update{State: "unknown", Text: "update unknown", Current: buildValue, Latest: latestSHA}
	if buildValue == "" || latestSHA == "" {
		return u
	}
	hash := ""
	if i := strings.LastIndex(buildValue, "-g"); i >= 0 {
		hash = buildValue[i+2:]
	}
	u.Latest = latestSHA[:min(len(latestSHA), 7)]
	if hash == "" {
		u.Text = "update unknown (no commit in build id)"
		return u
	}
	u.CheckedAt = now.Format(time.RFC3339)
	if strings.HasPrefix(latestSHA, hash) {
		u.State = "ok"
		u.Text = "up to date (" + hash + ")"
		return u
	}
	u.State = "available"
	u.Text = "update available: " + hash + " -> " + u.Latest
	return u
}

// render fills the display lines.
func (r Reader) render(st *Status) {
	switch {
	case st.LastRun == "":
		st.StatusText = "no sync recorded yet"
	case st.LastRun == "ok":
		st.StatusText = fmt.Sprintf("last sync ok at %s (%d messages)", st.LastRunAt, st.Messages)
		if st.Stale {
			st.StatusText += " - STALE"
		}
	default:
		st.StatusText = "last sync FAILED at " + st.LastRunAt
		if st.LastRunMessage != "" {
			st.StatusText += ": " + st.LastRunMessage
		}
	}
	st.LastSuccessText = "never"
	if st.LastSuccess != "" {
		at, _ := time.Parse(time.RFC3339, st.LastSuccess)
		st.LastSuccessText = at.Local().Format("2006-01-02 15:04") + " (" + st.LastSuccessAge + " ago)"
		if st.Stale {
			st.LastSuccessText += " - stale"
		}
	}
	st.NextRunText = "next run off"
	if st.NextRun != "" {
		at, _ := time.Parse(time.RFC3339, st.NextRun)
		st.NextRunText = "next run " + at.Local().Format("15:04") + " (in " + st.NextRunIn + ")"
	}
	st.UpdateText = st.Update.Text
	if st.Running {
		st.RunningText = "syncing now"
	} else {
		st.RunningText = "idle"
	}
}
