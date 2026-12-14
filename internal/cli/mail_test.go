package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/config"
)

// mailFixture creates a minimal mailbackup tree and returns its path.
func mailFixture(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	files := map[string]string{
		"accounts.json":                         `{"a@example.com":{},"b@example.com":{}}`,
		"state/status":                          "ok 2026-12-13 21:30:13 messages=2\n",
		"state/last-success":                    "1765590000",
		"state/build-id":                        "repo=v1.5.1-13-ge8a7163\nsource=repo\nbuilt=2026-12-13T20:47:48Z\n",
		"state/mail-sync.log":                   "line one\nline two\n",
		"Maildir/a@example.com/INBOX/cur/1.eml": "x",
		"Maildir/b@example.com/INBOX/cur/2.eml": "x",
	}
	for name, content := range files {
		p := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return base
}

func mailServer(t *testing.T, base string) *server {
	t.Helper()
	cfg := config.Defaults()
	cfg.Update.Enabled = false
	cfg.Services = nil
	cfg.Mail.Path = base
	cfg.Mail.RefreshInterval = config.Duration(time.Hour)
	app, _, _ := newTestApp(t, "")
	return newServer(cfg, app)
}

func TestMailCommand(t *testing.T) {
	base := mailFixture(t)
	app, stdout, errBuf := newTestApp(t, "")
	if code := app.Run([]string{"mail", "--no-update", "--config", writeMailConfig(t, base), "--no-color"}); code != 0 {
		t.Fatalf("code=%d err=%s", code, errBuf)
	}
	text := stdout.String()
	for _, want := range []string{"mail backup", "account", "a@example.com", "mbsync", "update check off"} {
		if !strings.Contains(text, want) {
			t.Fatalf("output misses %q:\n%s", want, text)
		}
	}

	app, stdout, _ = newTestApp(t, "")
	if code := app.Run([]string{"mail", "--no-update", "--config", writeMailConfig(t, base), "--json"}); code != 0 {
		t.Fatalf("json code=%d", code)
	}
	var st map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st["found"] != true || st["messages"].(float64) != 2 {
		t.Fatalf("json: %v", st)
	}

	app, stdout, _ = newTestApp(t, "")
	if code := app.Run([]string{"mail", "--no-update", "--config", writeMailConfig(t, filepath.Join(base, "missing"))}); code != 0 {
		t.Fatalf("missing code=%d", code)
	}
	if !strings.Contains(stdout.String(), "no mail backup") {
		t.Fatalf("missing: %q", stdout.String())
	}
}

func writeMailConfig(t *testing.T, base string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	content := "[mail]\npath = " + jsonString(base) + "\nupdate_repo = \"\"\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestMailUpdateCheck(t *testing.T) {
	base := mailFixture(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/rodvieirasilva/isync/commits/android" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"sha":"8a1ccdb0000000000000000000000000000000000"}`))
	}))
	defer srv.Close()
	cfg := config.Defaults()
	cfg.Update.Enabled = false
	cfg.Mail.Path = base
	cfg.Mail.UpdateRepo = "rodvieirasilva/isync"
	app, _, _ := newTestApp(t, srv.URL)
	st := app.mailStatus(t.Context(), cfg, true)
	if st.Update.State != "available" || !strings.Contains(st.Update.Text, "e8a7163 -> 8a1ccdb") {
		t.Fatalf("update: %+v", st.Update)
	}

	srv404 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv404.Close()
	app, _, _ = newTestApp(t, srv404.URL)
	st = app.mailStatus(t.Context(), cfg, true)
	if st.Update.State != "unknown" || !strings.Contains(st.Update.Text, "update check failed") {
		t.Fatalf("failed check: %+v", st.Update)
	}
}

func TestMailStatsAndLog(t *testing.T) {
	base := mailFixture(t)
	s := mailServer(t, base)

	// The view is filled in the background: poll until it appears.
	deadline := time.Now().Add(2 * time.Second)
	var mailView map[string]any
	for {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stats", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("stats code=%d", rec.Code)
		}
		var snap map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
			t.Fatal(err)
		}
		if v, ok := snap["mail"].(map[string]any); ok {
			mailView = v
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("mail never appeared in /stats: %v", snap)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if mailView["accounts"] == nil || mailView["status_text"] == "" {
		t.Fatalf("mail view: %v", mailView)
	}

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/mail/log?offset=5", nil))
	var chunk updateLogChunk
	if err := json.Unmarshal(rec.Body.Bytes(), &chunk); err != nil {
		t.Fatal(err)
	}
	if chunk.Text != "one\nline two\n" || chunk.Offset != 18 {
		t.Fatalf("chunk: %+v", chunk)
	}

	// No sync command: the POST just redirects to the live page.
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mail/sync", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/mail/live" {
		t.Fatalf("sync redirect: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestMailSyncRuns(t *testing.T) {
	base := mailFixture(t)
	cfg := config.Defaults()
	cfg.Update.Enabled = false
	cfg.Services = nil
	cfg.Mail.Path = base
	cfg.Mail.RefreshInterval = config.Duration(time.Hour)
	cfg.Mail.SyncCommand = []string{"sh", "-c", "echo synced-from-test"}
	app, _, _ := newTestApp(t, "")
	s := newServer(cfg, app)

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/mail/sync", nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("code=%d", rec.Code)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		b, _ := os.ReadFile(filepath.Join(base, "state", "mail-sync.log"))
		if strings.Contains(string(b), "synced-from-test") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sync command did not run")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
