package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/build"
	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/stats"
)

func runCLI(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errBuf bytes.Buffer
	code = Run(args, &out, &errBuf)
	return out.String(), errBuf.String(), code
}

func TestHelp(t *testing.T) {
	out, _, code := runCLI(t, "--help")
	if code != 0 || !strings.Contains(out, "Usage:") {
		t.Fatalf("help: code=%d out=%q", code, out)
	}
	out, _, code = runCLI(t, "help")
	if code != 0 || !strings.Contains(out, "phone-status") {
		t.Fatalf("help command: code=%d out=%q", code, out)
	}
}

func TestUnknownCommand(t *testing.T) {
	_, errOut, code := runCLI(t, "nope")
	if code != 2 || !strings.Contains(errOut, "unknown command") {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
}

func TestVersionCommand(t *testing.T) {
	out, _, code := runCLI(t, "version")
	if code != 0 || !strings.Contains(out, "phone-status") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	out, _, code = runCLI(t, "version", "--json")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	var info build.Info
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		t.Fatal(err)
	}
	if info.Version == "" || info.Platform == "" {
		t.Fatalf("info: %+v", info)
	}
}

func TestStatsJSON(t *testing.T) {
	out, _, code := runCLI(t, "stats", "--json")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	var snap stats.Snapshot
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Time == "" || snap.CPU.Cores == 0 {
		t.Fatalf("snapshot: %+v", snap)
	}
}

func TestStatsText(t *testing.T) {
	out, _, code := runCLI(t, "stats", "--no-color")
	if code != 0 || !strings.Contains(out, "health") || !strings.Contains(out, "uptime") {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if strings.Contains(out, "\x1b[") {
		t.Fatal("--no-color still emitted ANSI codes")
	}
}

func TestStatsBadFlag(t *testing.T) {
	_, _, code := runCLI(t, "stats", "--nope")
	if code != 2 {
		t.Fatalf("code=%d, want 2", code)
	}
}

func TestServicesJSON(t *testing.T) {
	out, _, code := runCLI(t, "services", "--json", "--timeout", "1ms")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	var res []stats.Service
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if len(res) == 0 {
		t.Fatal("expected the default services")
	}
}

func TestFormatFlag(t *testing.T) {
	out, _, code := runCLI(t, "services", "--format", "json", "--timeout", "1ms")
	if code != 0 || !strings.HasPrefix(strings.TrimSpace(out), "[") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestConfigInitAndShow(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("PHONE_STATUS_CONFIG", path)

	out, _, code := runCLI(t, "config", "--path")
	if code != 0 || strings.TrimSpace(out) != path {
		t.Fatalf("path: code=%d out=%q", code, out)
	}
	if _, _, code := runCLI(t, "config", "--init"); code != 0 {
		t.Fatalf("init code=%d", code)
	}
	if _, _, code := runCLI(t, "config", "--init"); code != 1 {
		t.Fatalf("second init must fail, code=%d", code)
	}
	if _, _, code := runCLI(t, "config", "--init", "--force"); code != 0 {
		t.Fatalf("force init code=%d", code)
	}
	out, _, code = runCLI(t, "config", "--json")
	if code != 0 {
		t.Fatalf("show code=%d", code)
	}
	var cfg config.Config
	if err := json.Unmarshal([]byte(out), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Addr == "" {
		t.Fatal("empty config")
	}
	out, _, code = runCLI(t, "config")
	if code != 0 || !strings.Contains(out, "[server]") {
		t.Fatalf("toml output: code=%d out=%q", code, out)
	}
}

func TestInvalidConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.toml")
	if err := os.WriteFile(path, []byte("[output]\nformat = \"xml\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := runCLI(t, "stats", "--config", path)
	if code != 1 || !strings.Contains(errOut, "output.format") {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
}

func TestCompletion(t *testing.T) {
	for _, sh := range []string{"bash", "zsh", "fish"} {
		out, _, code := runCLI(t, "completion", sh)
		if code != 0 || !strings.Contains(out, "phone-status") {
			t.Fatalf("%s: code=%d out=%q", sh, code, out)
		}
	}
	if _, _, code := runCLI(t, "completion"); code != 2 {
		t.Fatalf("missing shell: code=%d", code)
	}
	if _, _, code := runCLI(t, "completion", "tcsh"); code != 2 {
		t.Fatalf("unknown shell: code=%d", code)
	}
}

func TestServerHandlers(t *testing.T) {
	cfg := config.Defaults()
	cfg.Update.Enabled = false
	logPath := filepath.Join(t.TempDir(), "update.log")
	if err := os.WriteFile(logPath, []byte("line1\nline2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.Server.UpdateLog = logPath
	var out, errBuf bytes.Buffer
	app := &App{
		Stdout: &out,
		Stderr: &errBuf,
		Stdin:  strings.NewReader(""),
		Getenv: func(string) string { return "" },
		IsTTY:  func() bool { return false },
		Now:    time.Now,
	}
	srv := newServer(cfg, app)
	handler := srv.Handler()

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("health code=%d", rec.Code)
	}
	var health stats.Health
	if err := json.Unmarshal(rec.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("stats code=%d", rec.Code)
	}
	var snap stats.Snapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Updates == nil {
		t.Fatal("updates must be present for Glance")
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/update", nil))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("GET /update code=%d", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/update", nil))
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("POST /update without a command code=%d", rec.Code)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/update/status", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "line2") {
		t.Fatalf("status: code=%d body=%q", rec.Code, rec.Body.String())
	}
}
