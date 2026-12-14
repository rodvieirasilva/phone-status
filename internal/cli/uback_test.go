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

const ubackPrefs = `<?xml version='1.0' encoding='utf-8' standalone='yes' ?>
<map>
    <long name="totalRuns" value="3" />
    <long name="lastSuccessfulRunAtMs" value="1797210700222" />
    <long name="lastRunAtMs" value="1797210700222" />
    <string name="recent_executions_json">[{&quot;finishedAtMs&quot;:1797210700222,&quot;status&quot;:&quot;completed&quot;,&quot;transferred&quot;:106,&quot;skipped&quot;:4,&quot;failed&quot;:0}]</string>
</map>
`

func ubackFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "shared_prefs", "uback_execution_state.xml")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(ubackPrefs), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func ubackServer(t *testing.T, dir string) *server {
	t.Helper()
	cfg := config.Defaults()
	cfg.Update.Enabled = false
	cfg.Services = nil
	cfg.Mail.Enabled = false
	cfg.Uback.StateDir = dir
	cfg.Uback.NotificationCommand = nil // no dumpsys in tests
	cfg.Uback.VersionCommand = nil
	app, _, _ := newTestApp(t, "")
	return newServer(cfg, app)
}

func TestUbackCommand(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	content := "[mail]\nenabled = false\n[uback]\nstate_dir = " + jsonString(ubackFixture(t)) + "\nnotification_command = []\nversion_command = []\n"
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	app, out, errBuf := newTestApp(t, "")
	if code := app.Run([]string{"uback", "--config", cfgPath, "--no-color"}); code != 0 {
		t.Fatalf("code=%d err=%s", code, errBuf)
	}
	text := out.String()
	for _, want := range []string{"UBack", "not running", "last run", "last success"} {
		if !strings.Contains(text, want) {
			t.Fatalf("output misses %q:\n%s", want, text)
		}
	}

	app, out, _ = newTestApp(t, "")
	if code := app.Run([]string{"uback", "--config", cfgPath, "--json"}); code != 0 {
		t.Fatal("json run failed")
	}
	var st map[string]any
	if err := json.Unmarshal(out.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st["installed"] != true || st["total_runs"].(float64) != 3 {
		t.Fatalf("json: %v", st)
	}

	// Missing app dir: a friendly line, exit 0.
	cfgPath2 := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgPath2, []byte("[uback]\nstate_dir = \"/nope\"\nnotification_command = []\nversion_command = []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app, out, _ = newTestApp(t, "")
	if code := app.Run([]string{"uback", "--config", cfgPath2}); code != 0 || !strings.Contains(out.String(), "not installed") {
		t.Fatalf("missing: code=%d %q", code, out.String())
	}
}

// waitUback calls /stats until the (background-filled) uback view appears.
func waitUback(t *testing.T, s *server) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stats", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("code=%d", rec.Code)
		}
		var snap map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
			t.Fatal(err)
		}
		if ub, ok := snap["uback"].(map[string]any); ok {
			return ub
		}
		if time.Now().After(deadline) {
			t.Fatalf("uback never appeared: %v", snap)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestUbackInStats(t *testing.T) {
	s := ubackServer(t, ubackFixture(t))
	ub := waitUback(t, s)
	if ub["installed"] != true || ub["running_text"] != "not running" {
		t.Fatalf("uback view: %v", ub)
	}
}

func TestUbackUpdateCheckInStats(t *testing.T) {
	calls := 0
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/uback/releases/latest" {
			http.NotFound(w, r)
			return
		}
		calls++
		_, _ = w.Write([]byte(`{"tag_name":"v1.4.0","html_url":"` + "http://" + r.Host + `/releases/tag/v1.4.0"}`))
	}))
	defer gh.Close()

	cfg := config.Defaults()
	cfg.Update.Enabled = false
	cfg.Services = nil
	cfg.Mail.Enabled = false
	cfg.Uback.StateDir = ubackFixture(t)
	cfg.Uback.NotificationCommand = nil
	// The package is appended, so it lands in $0 of sh -c.
	cfg.Uback.VersionCommand = []string{"sh", "-c", "echo versionName=1.3.0"}
	cfg.Uback.UpdateRepo = "o/uback"
	cfg.Uback.UpdateCheckInterval = config.Duration(time.Hour)
	cfg.Uback.RefreshInterval = config.Duration(time.Nanosecond)
	app, _, _ := newTestApp(t, gh.URL)
	s := newServer(cfg, app)

	view := waitUback(t, s)
	if view["version"] != "1.3.0" || !strings.Contains(view["update_text"].(string), "update available: 1.3.0 -> v1.4.0") {
		t.Fatalf("update view: %v", view)
	}
	if view["update"].(map[string]any)["url"] != gh.URL+"/releases/tag/v1.4.0" {
		t.Fatalf("release url: %v", view["update"])
	}
	waitUback(t, s)
	if calls != 1 {
		t.Fatalf("release check must be cached, calls=%d", calls)
	}

	// A failing check is reported and cached too.
	s.cfg.Uback.UpdateRepo = "o/missing"
	s.mu.Lock()
	s.ubackTagAt = time.Time{}
	s.ubackAt = time.Time{}
	s.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for {
		view = waitUback(t, s)
		if strings.Contains(view["update_text"].(string), "update check failed") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("failed check not reported: %v", view)
		}
	}
}

func TestUbackNotInstalledIsOmitted(t *testing.T) {
	s := ubackServer(t, filepath.Join(t.TempDir(), "nope"))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stats", nil))
	if strings.Contains(rec.Body.String(), `"uback"`) {
		t.Fatal("an uninstalled app must not appear in /stats")
	}

	// Disabled config: nil view without touching the phone.
	off := ubackServer(t, ubackFixture(t))
	off.cfg.Uback.Enabled = false
	off.cfg.Uback.RefreshInterval = config.Duration(time.Hour)
	if off.ubackView() != nil {
		t.Fatal("disabled uback must return nil")
	}
}

func TestUbackCache(t *testing.T) {
	s := ubackServer(t, ubackFixture(t))
	s.cfg.Uback.RefreshInterval = config.Duration(time.Hour)
	s.refreshUbackStatus()
	first := s.ubackView()
	if first == nil {
		t.Fatal("a cached read must return a view")
	}
	// Within the interval the pointer is served from the cache.
	if again := s.ubackView(); again != first {
		t.Fatal("second read must come from the cache")
	}
	// A request never blocks: with no cache it returns nil immediately.
	s2 := ubackServer(t, ubackFixture(t))
	if s2.ubackView() != nil {
		t.Fatal("the first request must not compute synchronously")
	}
}
