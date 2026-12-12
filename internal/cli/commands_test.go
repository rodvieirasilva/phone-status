package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/build"
	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/updates"
)

func newTestApp(t *testing.T, apiBase string) (*App, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	out, errBuf := &bytes.Buffer{}, &bytes.Buffer{}
	app := &App{
		Stdout:        out,
		Stderr:        errBuf,
		Stdin:         strings.NewReader(""),
		Getenv:        func(string) string { return "" },
		IsTTY:         func() bool { return false },
		Now:           time.Now,
		GitHubAPIBase: apiBase,
	}
	return app, out, errBuf
}

func withBuildVersion(t *testing.T, v string) {
	t.Helper()
	old := build.Version
	build.Version = v
	t.Cleanup(func() { build.Version = old })
}

func TestUpdatesCommand(t *testing.T) {
	versionFile := filepath.Join(t.TempDir(), "VERSION")
	if err := os.WriteFile(versionFile, []byte("v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/app/releases/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v1.1.0"}`))
		case "/repos/o/self/releases/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v0.2.0"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	content := fmt.Sprintf(`
[[checks]]
name = "app"
repo = "o/app"
version_file = %q

[update]
repo = "o/self"
`, versionFile)
	if err := os.WriteFile(cfgPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	app, out, errBuf := newTestApp(t, srv.URL)
	if code := app.Run([]string{"updates", "--config", cfgPath, "--json"}); code != 0 {
		t.Fatalf("code=%d err=%s", code, errBuf)
	}
	var report updatesReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Apps) != 1 || report.Apps[0].State != "new" {
		t.Fatalf("apps: %+v", report.Apps)
	}
	if report.Self == nil || report.Self.Latest != "v0.2.0" {
		t.Fatalf("self: %+v", report.Self)
	}

	app, out, errBuf = newTestApp(t, srv.URL)
	if code := app.Run([]string{"updates", "--config", cfgPath}); code != 0 {
		t.Fatalf("text code=%d err=%s", code, errBuf)
	}
	if !strings.Contains(out.String(), "app") || !strings.Contains(out.String(), "phone-status") {
		t.Fatalf("text output: %q", out.String())
	}
}

func TestUpdateCommandCheck(t *testing.T) {
	withBuildVersion(t, "v1.0.0")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/self/releases/latest" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"tag_name":"v9.9.9","assets":[
			{"name":"phone-status_9.9.9_linux_amd64.tar.gz","browser_download_url":"` + "http://" + r.Host + `/archive"},
			{"name":"phone-status_9.9.9_checksums.txt","browser_download_url":"` + "http://" + r.Host + `/sums"}]}`))
	}))
	defer srv.Close()

	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgPath, []byte("[update]\nrepo = \"o/self\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	app, out, errBuf := newTestApp(t, srv.URL)
	if code := app.Run([]string{"update", "--check", "--config", cfgPath}); code != 0 {
		t.Fatalf("code=%d err=%s", code, errBuf)
	}
	if !strings.Contains(out.String(), "update available: v1.0.0 -> v9.9.9") {
		t.Fatalf("out: %q", out.String())
	}

	app, out, errBuf = newTestApp(t, srv.URL)
	if code := app.Run([]string{"update", "--check", "--config", cfgPath, "--json"}); code != 0 {
		t.Fatalf("json code=%d err=%s", code, errBuf)
	}
	var res struct {
		Available bool `json:"available"`
	}
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || !res.Available {
		t.Fatalf("json: %v %v", res, err)
	}

	app, out, errBuf = newTestApp(t, srv.URL)
	if code := app.Run([]string{"update", "--dry-run", "--config", cfgPath}); code != 0 {
		t.Fatalf("dry code=%d err=%s", code, errBuf)
	}
	if !strings.Contains(out.String(), "would install phone-status_9.9.9_linux_amd64.tar.gz") {
		t.Fatalf("dry out: %q", out.String())
	}
}

func TestUpdateCommandUpToDate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v0.0.1"}`))
	}))
	defer srv.Close()
	cfgPath := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(cfgPath, []byte("[update]\nrepo = \"o/self\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app, out, _ := newTestApp(t, srv.URL)
	if code := app.Run([]string{"update", "--config", cfgPath}); code != 0 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(out.String(), "up to date") {
		t.Fatalf("out: %q", out.String())
	}
}

func TestWarnUpdateFromCache(t *testing.T) {
	withBuildVersion(t, "v0.1.0")
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	dir := filepath.Join(cache, config.AppName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"checked_at":"2026-01-01T00:00:00Z","latest":"v0.2.0"}`)
	if err := os.WriteFile(filepath.Join(dir, "update-check.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	app, _, errBuf := newTestApp(t, "")
	if code := app.Run([]string{"stats", "--no-color"}); code != 0 {
		t.Fatalf("code=%d", code)
	}
	if !strings.Contains(errBuf.String(), "newer release v0.2.0") {
		t.Fatalf("stderr: %q", errBuf.String())
	}
}

func TestServeInvalidAddr(t *testing.T) {
	app, _, _ := newTestApp(t, "")
	if code := app.Run([]string{"serve", "--addr", "127.0.0.1:-1"}); code != 1 {
		t.Fatalf("code=%d", code)
	}
}

var _ = updates.Newer
