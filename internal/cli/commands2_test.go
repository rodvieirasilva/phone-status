package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/updates"
)

func TestDebugAndVerboseFlags(t *testing.T) {
	app, out, errBuf := newTestApp(t, "")
	if code := app.Run([]string{"stats", "--json", "--debug"}); code != 0 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(errBuf.String(), "[debug] config ") {
		t.Fatalf("--debug must print the resolved config path to stderr: %q", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "mail=") {
		t.Fatalf("--debug must summarize the config: %q", errBuf.String())
	}
	var v map[string]any
	if err := json.Unmarshal(out.Bytes(), &v); err != nil {
		t.Fatalf("stdout must stay clean JSON: %q", out.String())
	}

	app, _, errBuf = newTestApp(t, "")
	app.Run([]string{"stats", "--verbose"})
	if !strings.Contains(errBuf.String(), "[verbose]") && errBuf.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", errBuf.String())
	}
	if strings.Contains(errBuf.String(), "[debug]") {
		t.Fatal("--verbose must not print debug lines")
	}
}

func TestQuietSuppressesUpdateNotice(t *testing.T) {
	withBuildVersion(t, "v1.0.0")
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	writeUpdateCache(t, cache, "v9.0.0")

	app, _, errBuf := newTestApp(t, "")
	if code := app.Run([]string{"stats"}); code != 0 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(errBuf.String(), "newer release v9.0.0") {
		t.Fatalf("the notice must print by default: %q", errBuf.String())
	}

	app, _, errBuf = newTestApp(t, "")
	if code := app.Run([]string{"stats", "--quiet"}); code != 0 {
		t.Fatalf("quiet code=%d", code)
	}
	if strings.Contains(errBuf.String(), "newer release") {
		t.Fatalf("--quiet must suppress the notice: %q", errBuf.String())
	}
}

func writeUpdateCache(t *testing.T, cacheDir, latest string) {
	t.Helper()
	dir := filepath.Join(cacheDir, config.AppName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"checked_at":"2026-12-13T00:00:00Z","latest":%q}`, latest)
	if err := os.WriteFile(filepath.Join(dir, "update-check.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMakeUpdateView(t *testing.T) {
	at := time.Date(2026, 12, 12, 10, 30, 0, 0, time.Local)
	v := makeUpdateView([]updates.App{{Name: "a", State: "new"}}, at)
	if !v.Available || v.AvailableText != "updates available" || v.CheckedAt != "10:30" {
		t.Fatalf("view: %+v", v)
	}
	if v.CheckedTS != at.Unix() {
		t.Fatalf("checked epoch: %d", v.CheckedTS)
	}
	v = makeUpdateView(nil, at)
	if v.Available || v.AvailableText != "up to date" {
		t.Fatalf("view: %+v", v)
	}
}

func TestServicesText(t *testing.T) {
	out, _, code := runCLI(t, "services", "--timeout", "1ms", "--no-color")
	if code != 0 || !strings.Contains(out, "SERVICE") || !strings.Contains(out, "PORT") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestStatsWithUpdates(t *testing.T) {
	versionFile := filepath.Join(t.TempDir(), "VERSION")
	if err := os.WriteFile(versionFile, []byte("v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v9.9.9"}`))
	}))
	defer srv.Close()
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	content := fmt.Sprintf("[[checks]]\nname = \"app\"\nrepo = \"o/app\"\nversion_file = %q\n", versionFile)
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	app, out, errBuf := newTestApp(t, srv.URL)
	if code := app.Run([]string{"stats", "--with-updates", "--config", cfgPath, "--json"}); code != 0 {
		t.Fatalf("code=%d err=%s", code, errBuf)
	}
	var snap map[string]any
	if err := json.Unmarshal(out.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if snap["updates"] == nil {
		t.Fatalf("missing updates in %v", snap)
	}
}

func TestUpdatesRefreshCache(t *testing.T) {
	withBuildVersion(t, "v1.0.0")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v9.9.9"}`))
	}))
	defer srv.Close()
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgPath, []byte("[update]\nrepo = \"o/self\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)

	app, out, errBuf := newTestApp(t, srv.URL)
	if code := app.Run([]string{"updates", "--config", cfgPath}); code != 0 {
		t.Fatalf("code=%d err=%s", code, errBuf)
	}
	if !strings.Contains(out.String(), "available") {
		t.Fatalf("out: %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(cache, config.AppName, "update-check.json")); err != nil {
		t.Fatalf("cache not written: %v", err)
	}
}

func TestServerStatsWithUpdates(t *testing.T) {
	versionFile := filepath.Join(t.TempDir(), "VERSION")
	if err := os.WriteFile(versionFile, []byte("v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v9.9.9"}`))
	}))
	defer srv.Close()

	cfg := config.Defaults()
	cfg.Update.Enabled = true
	cfg.Update.Repo = "o/self"
	cfg.Checks = []config.Check{{Name: "app", Repo: "o/app", VersionFile: versionFile}}
	app, _, _ := newTestApp(t, srv.URL)
	s := newServer(cfg, app)
	handler := s.Handler()

	for i := 0; i < 2; i++ { // second request exercises the cache
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stats", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("code=%d", rec.Code)
		}
		var snap map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
			t.Fatal(err)
		}
		if snap["updates"] == nil {
			t.Fatalf("missing updates: %v", snap)
		}
	}
}

func TestServerUpdateCommandRuns(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "update.log")
	cfg := config.Defaults()
	cfg.Update.Enabled = false
	cfg.Server.UpdateLog = logPath
	cfg.Server.UpdateCommand = []string{"sh", "-c", "echo done-from-updater"}
	app, _, _ := newTestApp(t, "")
	s := newServer(cfg, app)

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/update", nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("code=%d", rec.Code)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, _ := os.ReadFile(logPath)
		if strings.Contains(string(b), "done-from-updater") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("updater did not run")
		}
		time.Sleep(10 * time.Millisecond)
	}

	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/update/status", nil))
	if !strings.Contains(rec.Body.String(), "done-from-updater") {
		t.Fatalf("status: %q", rec.Body.String())
	}
}

func TestUpdateCompletionNotify(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "update.log")
	wsrv, calls := fakeWaxum(t)
	cfg := config.Defaults()
	cfg.Update.Enabled = false
	cfg.Server.UpdateLog = logPath
	cfg.Server.UpdateCommand = []string{"sh", "-c", "exit 3"}
	cfg.Waxum.URL = wsrv.URL
	cfg.Waxum.Session = "home"
	cfg.Waxum.Group = groupJID
	cfg.Waxum.Timeout = config.Duration(time.Second)
	cfg.Alerts.NotifyUpdate = config.NotifyAlways
	cfg.Alerts.Channels = []config.Channel{{Type: config.ChannelWaxum}}
	app, _, _ := newTestApp(t, "")
	s := newServer(cfg, app)

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/update", nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("code=%d", rec.Code)
	}
	select {
	case call := <-calls:
		if !strings.Contains(call.Body["text"], "failed (exit 3)") {
			t.Fatalf("notification: %v", call.Body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no completion notification")
	}

	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/update/status", nil))
	if !strings.Contains(rec.Body.String(), "exit 3") {
		t.Fatalf("status: %q", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stats", nil))
	if !strings.Contains(rec.Body.String(), `"updater":{"running":false`) {
		t.Fatalf("stats: %s", rec.Body.String())
	}

	// failure mode stays quiet on success
	cfg.Alerts.NotifyUpdate = config.NotifyFailure
	cfg.Server.UpdateCommand = []string{"sh", "-c", "true"}
	s = newServer(cfg, app)
	s.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/update", nil))
	deadline := time.Now().Add(5 * time.Second)
	for {
		rec = httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/update/status", nil))
		if strings.Contains(rec.Body.String(), "exit 0") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("successful update did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case call := <-calls:
		t.Fatalf("failure mode must stay quiet on success: %+v", call)
	case <-time.After(100 * time.Millisecond):
	}
}

func testArchive(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("new-binary")
	if err := tw.WriteHeader(&tar.Header{Name: "phone-status", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUpdateCommandInstalls(t *testing.T) {
	withBuildVersion(t, "v1.0.0")
	archive := testArchive(t)
	sum := sha256.Sum256(archive)
	assetName := fmt.Sprintf("phone-status_9.9.9_%s_%s.tar.gz", runtime.GOOS, runtime.GOARCH)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/self/releases/latest":
			fmt.Fprintf(w, `{"tag_name":"v9.9.9","assets":[
				{"name":%q,"browser_download_url":"%s/archive"},
				{"name":"phone-status_9.9.9_checksums.txt","browser_download_url":"%s/sums"}]}`,
				assetName, "http://"+r.Host, "http://"+r.Host)
		case "/archive":
			_, _ = w.Write(archive)
		case "/sums":
			fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), assetName)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgPath, []byte("[update]\nrepo = \"o/self\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "phone-status")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	app, out, errBuf := newTestApp(t, srv.URL)
	app.ExePath = exe
	if code := app.Run([]string{"update", "--yes", "--config", cfgPath}); code != 0 {
		t.Fatalf("code=%d err=%s", code, errBuf)
	}
	if !strings.Contains(out.String(), "updated phone-status") {
		t.Fatalf("out: %q", out.String())
	}
	if b, _ := os.ReadFile(exe); string(b) != "new-binary" {
		t.Fatalf("binary: %q", b)
	}
}
