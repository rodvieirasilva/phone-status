package mail

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, base, name, content string) {
	t.Helper()
	p := filepath.Join(base, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	write(t, base, "accounts.json", `{"b@example.com":{"refresh_token":"secret-b"},"a@example.com":{"refresh_token":"secret-a"}}`)
	write(t, base, "state/status", "failed 2026-12-13 21:30:13\nmalformed journal entry\n")
	write(t, base, "state/last-success", "1765600000")
	write(t, base, "state/build-id", "repo=v1.5.1-13-ge8a7163\nsource=repo\nbuilt=2026-12-13T20:47:48Z\n")
	write(t, base, "Maildir/a@example.com/INBOX/cur/1.eml", "x")
	write(t, base, "Maildir/a@example.com/INBOX/cur/2.eml", "x")
	write(t, base, "Maildir/b@example.com/INBOX/cur/3.eml", "x")
	return base
}

func TestStatus(t *testing.T) {
	base := fixture(t)
	r := New(base, 6*time.Hour)
	r.Now = func() time.Time { return time.Unix(1765600000, 0).Add(2 * time.Hour) }
	st := r.Status()

	if !st.Found || len(st.Accounts) != 2 {
		t.Fatalf("accounts: %+v", st)
	}
	if st.Accounts[0].Name != "a@example.com" || st.Accounts[0].Messages != 2 || st.Accounts[1].Messages != 1 {
		t.Fatalf("per account: %+v", st.Accounts)
	}
	if st.Messages != 3 {
		t.Fatalf("total: %d (status file says none, archive has 3)", st.Messages)
	}
	if st.LastRun != "failed" || st.LastRunAt != "2026-12-13 21:30:13" || !strings.Contains(st.LastRunMessage, "malformed") {
		t.Fatalf("last run: %+v", st)
	}
	if st.Stale || st.LastSuccessAge != "2h0m" {
		t.Fatalf("fresh success: stale=%v age=%q", st.Stale, st.LastSuccessAge)
	}
	if st.MbsyncVersion != "v1.5.1-13-ge8a7163" || st.MbsyncBuiltAt != "2026-12-13T20:47:48Z" {
		t.Fatalf("build: %+v", st)
	}
	if !strings.Contains(st.StatusText, "FAILED") || st.LastSuccessText == "never" {
		t.Fatalf("render: %+v", st)
	}
	if !strings.Contains(st.LastSuccessText, "ago)") {
		t.Fatalf("last success text: %q", st.LastSuccessText)
	}
}

func TestStatusStale(t *testing.T) {
	base := fixture(t)
	r := New(base, time.Hour)
	r.Now = func() time.Time { return time.Unix(1765600000, 0).Add(3 * time.Hour) }
	st := r.Status()
	if !st.Stale || !strings.Contains(st.LastSuccessText, "stale") {
		t.Fatalf("expected stale: %+v", st)
	}
	write(t, base, "state/status", "ok 2026-12-13 21:30:13 messages=42\n")
	st = r.Status()
	// The live archive walk wins over the count frozen in the status file.
	if !strings.Contains(st.StatusText, "STALE") || st.Messages != 3 {
		t.Fatalf("ok status: %+v", st)
	}
}

func TestStatusMissing(t *testing.T) {
	st := New(filepath.Join(t.TempDir(), "nope"), time.Hour).Status()
	if st.Found || st.StatusText != "no sync recorded yet" || st.LastSuccessText != "never" {
		t.Fatalf("missing dir: %+v", st)
	}
	if (New("", time.Hour)).Status().Found {
		t.Fatal("empty path must not be found")
	}
}

func TestStatusNoStatusFile(t *testing.T) {
	base := t.TempDir()
	write(t, base, "accounts.json", `{}`)
	st := New(base, time.Hour).Status()
	if !st.Found || st.StatusText != "no sync recorded yet" || len(st.Accounts) != 0 {
		t.Fatalf("empty backup: %+v", st)
	}
	write(t, base, "accounts.json", "not json")
	if (New(base, time.Hour)).Status().Accounts == nil {
		t.Fatal("accounts must be an empty slice, not nil")
	}
}

func TestStatusWalkError(t *testing.T) {
	r := New("/base", time.Hour)
	r.ReadFile = func(string) ([]byte, error) { return []byte(`{"a":{}}`), nil }
	r.WalkDir = func(string, fs.WalkDirFunc) error { return errors.New("boom") }
	st := r.Status()
	if !st.Found || st.Accounts[0].Messages != 0 {
		t.Fatalf("walk error must not abort: %+v", st)
	}
}

func TestRunningWithFakeLock(t *testing.T) {
	r := New(t.TempDir(), time.Hour)
	r.TryLock = func(string) (bool, error) { return false, nil }
	if !r.running() {
		t.Fatal("a held lock must report running")
	}
	r.TryLock = func(string) (bool, error) { return true, nil }
	if r.running() {
		t.Fatal("a free lock must not report running")
	}
	r.TryLock = nil
	if r.running() {
		t.Fatal("no lock function: not running")
	}
}

func TestSetUpdate(t *testing.T) {
	st := Status{UpdateText: "update check off", MbsyncText: "v1.5.1-13 (e8a7163)"}
	u := CompareBuild("v1.5.1-13-ge8a7163", "8a1ccdb0000000000000000000000000000000000", time.Now())
	st.SetUpdate(u)
	if st.Update.State != "available" || st.UpdateText != u.Text {
		t.Fatalf("SetUpdate: %+v text=%q", st.Update, st.UpdateText)
	}
	if !st.UpdateAvailable || st.MbsyncLine != "v1.5.1-13 (e8a7163) → 8a1ccdb" {
		t.Fatalf("line: %q available=%v", st.MbsyncLine, st.UpdateAvailable)
	}
	st.SetUpdate(CompareBuild("v1.5.1-13-ge8a7163", "e8a7163000000000000000000000000000000000", time.Now()))
	if st.UpdateAvailable || st.MbsyncLine != "v1.5.1-13 (e8a7163)" {
		t.Fatalf("up to date line: %q available=%v", st.MbsyncLine, st.UpdateAvailable)
	}
}

func TestCompareBuild(t *testing.T) {
	now := time.Unix(1765600000, 0)
	u := CompareBuild("v1.5.1-13-ge8a7163", "e8a7163000000000000000000000000000000000", now)
	if u.State != "ok" || !strings.Contains(u.Text, "up to date") {
		t.Fatalf("same commit: %+v", u)
	}
	u = CompareBuild("v1.5.1-13-ge8a7163", "8a1ccdb0000000000000000000000000000000000", now)
	if u.State != "available" || !strings.HasPrefix(u.Text, "update available: e8a7163 -> 8a1ccdb") || u.CheckedAt == "" {
		t.Fatalf("newer: %+v", u)
	}
	if u := CompareBuild("", "abc", now); u.State != "unknown" {
		t.Fatalf("no build: %+v", u)
	}
	if u := CompareBuild("v1.5.1", "abc", now); u.State != "unknown" || !strings.Contains(u.Text, "no commit") {
		t.Fatalf("tag-only build: %+v", u)
	}
	if u := CompareBuild("v1.5.1-13-ge8a7163", "", now); u.State != "unknown" {
		t.Fatalf("no latest: %+v", u)
	}
}

func TestRunningSince(t *testing.T) {
	base := fixture(t)
	write(t, base, "state/running-since", "1797210000 2026-12-14 01:40:00\n")
	r := New(base, time.Hour)
	held := func(string) (bool, error) { return false, nil }
	free := func(string) (bool, error) { return true, nil }

	r.TryLock = held
	st := r.Status()
	if !st.Running || st.RunningSinceText != "since 01:40" || st.RunningSince == "" {
		t.Fatalf("running with since: %+v", st)
	}
	// The dashboard concatenates running_text and running_since_text.
	if st.RunningText != "syncing now" {
		t.Fatalf("running text: %q", st.RunningText)
	}

	r.TryLock = free
	st = r.Status()
	if st.Running || st.RunningSinceText != "" {
		t.Fatalf("idle must not show a since text: %+v", st)
	}

	// Missing and malformed files are empty while running.
	if err := os.Remove(filepath.Join(base, "state", "running-since")); err != nil {
		t.Fatal(err)
	}
	r.TryLock = held
	if st := r.Status(); st.RunningSinceText != "" {
		t.Fatalf("missing file: %+v", st)
	}
	write(t, base, "state/running-since", "garbage\n")
	if st := r.Status(); st.RunningSinceText != "" {
		t.Fatalf("malformed file: %+v", st)
	}
	// Epoch only: the time still comes from the timestamp.
	write(t, base, "state/running-since", "1797210000\n")
	if st := r.Status(); !strings.HasPrefix(st.RunningSinceText, "since ") {
		t.Fatalf("epoch only: %+v", st)
	}
}

func TestCommitURL(t *testing.T) {
	if got := CommitURL("o/r", "abc123"); got != "https://github.com/o/r/commit/abc123" {
		t.Fatalf("commit url: %q", got)
	}
	if CommitURL("", "abc") != "" || CommitURL("o/r", "") != "" {
		t.Fatal("missing parts must yield no URL")
	}
}

func TestVersionText(t *testing.T) {
	cases := map[string]string{
		"1.5.1-14-g8a1ccdb":  "1.5.1-14 (8a1ccdb)",
		"v1.5.1-14-g8a1ccdb": "v1.5.1-14 (8a1ccdb)",
		"1.5.1":              "1.5.1",
		"":                   "",
	}
	for in, want := range cases {
		if got := VersionText(in); got != want {
			t.Errorf("VersionText(%q) = %q, want %q", in, got, want)
		}
	}
	base := fixture(t)
	st := New(base, time.Hour).Status()
	if st.MbsyncText != "v1.5.1-13 (e8a7163)" || st.MbsyncVersion != "v1.5.1-13-ge8a7163" {
		t.Fatalf("status: text=%q raw=%q", st.MbsyncText, st.MbsyncVersion)
	}
}

func TestMbsyncVersionFallback(t *testing.T) {
	cases := map[string]string{
		"isync 1.5.1-14-g8a1ccdb\n": "1.5.1-14-g8a1ccdb",
		"isync 1.5.1":               "1.5.1",
		"":                          "",
		"no version here":           "",
	}
	for in, want := range cases {
		if got := ParseMbsyncVersion(in); got != want {
			t.Errorf("ParseMbsyncVersion(%q) = %q, want %q", in, got, want)
		}
	}

	// build-id wins; the command only fills the gap.
	base := fixture(t)
	r := New(base, time.Hour)
	r.MbsyncCommand = []string{"mbsync", "--version"}
	r.Run = func([]string) ([]byte, error) { return []byte("isync 9.9.9\n"), nil }
	if st := r.Status(); st.MbsyncVersion != "v1.5.1-13-ge8a7163" {
		t.Fatalf("build-id must win: %q", st.MbsyncVersion)
	}
	if err := os.Remove(filepath.Join(base, "state", "build-id")); err != nil {
		t.Fatal(err)
	}
	if st := r.Status(); st.MbsyncVersion != "9.9.9" {
		t.Fatalf("fallback: %q", st.MbsyncVersion)
	}
	// A failing command leaves it empty.
	r.Run = func([]string) ([]byte, error) { return nil, os.ErrNotExist }
	if st := r.Status(); st.MbsyncVersion != "" {
		t.Fatalf("failed command: %q", st.MbsyncVersion)
	}
}

func TestNextRun(t *testing.T) {
	base := time.Date(2026, 12, 13, 22, 7, 30, 0, time.Local)
	next := NextRun(base, 15*time.Minute)
	if want := time.Date(2026, 12, 13, 22, 15, 0, 0, time.Local); !next.Equal(want) {
		t.Fatalf("next = %s, want %s", next, want)
	}
	if got := NextRun(base, time.Hour); !got.Equal(time.Date(2026, 12, 13, 23, 0, 0, 0, time.Local)) {
		t.Fatalf("hourly: %s", got)
	}
	if !NextRun(base, 0).IsZero() {
		t.Fatal("interval 0 means no schedule")
	}

	r := New(fixture(t), time.Hour)
	r.Interval = 15 * time.Minute
	r.Now = func() time.Time { return base }
	st := r.Status()
	if st.NextRunIn != "7m" || !strings.HasPrefix(st.NextRunText, "next run 22:15") {
		t.Fatalf("next run: %q in %q", st.NextRunText, st.NextRunIn)
	}
	if st.NextRunTS != time.Date(2026, 12, 13, 22, 15, 0, 0, time.Local).Unix() {
		t.Fatalf("next run epoch: %d", st.NextRunTS)
	}
	if st.LastSuccessTS == 0 {
		t.Fatal("last success epoch must be set for the browser's relative time")
	}
	r.Interval = 0
	if st := r.Status(); st.NextRunText != "next run off" {
		t.Fatalf("no schedule: %q", st.NextRunText)
	}
}

func TestShortDuration(t *testing.T) {
	cases := map[time.Duration]string{
		30 * time.Second: "0m",
		5 * time.Minute:  "5m",
		2 * time.Hour:    "2h0m",
		26 * time.Hour:   "1d2h",
		-1 * time.Hour:   "0m",
		90 * time.Minute: "1h30m",
	}
	for d, want := range cases {
		if got := shortDuration(d); got != want {
			t.Errorf("shortDuration(%v) = %q, want %q", d, got, want)
		}
	}
}
