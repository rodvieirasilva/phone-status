package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/rodvieirasilva/phone-status/internal/config"
)

func logServer(t *testing.T, logPath string) *server {
	t.Helper()
	cfg := config.Defaults()
	cfg.Update.Enabled = false
	cfg.Services = nil
	cfg.Server.UpdateLog = logPath
	app, _, _ := newTestApp(t, "")
	return newServer(cfg, app)
}

func pollLog(t *testing.T, s *server, offset int64) updateLogChunk {
	t.Helper()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/update/log?offset="+itoa(offset), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d", rec.Code)
	}
	var chunk updateLogChunk
	if err := json.Unmarshal(rec.Body.Bytes(), &chunk); err != nil {
		t.Fatal(err)
	}
	return chunk
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestUpdateLogEndpoint(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "update.log")
	s := logServer(t, logPath)

	// Missing log: empty chunk, nothing to reset.
	if c := pollLog(t, s, 0); c.Text != "" || c.Offset != 0 || c.Reset {
		t.Fatalf("missing log: %+v", c)
	}

	if err := os.WriteFile(logPath, []byte("line 1\nline 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c := pollLog(t, s, 0)
	if c.Text != "line 1\nline 2\n" || c.Offset != int64(len(c.Text)) {
		t.Fatalf("first chunk: %+v", c)
	}
	if c := pollLog(t, s, c.Offset); c.Text != "" || c.Offset != 14 {
		t.Fatalf("no new text: %+v", c)
	}

	// The next run truncates the file: the client is told to reset.
	if err := os.WriteFile(logPath, []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c = pollLog(t, s, 14)
	if !c.Reset || c.Text != "new\n" || c.Offset != 4 {
		t.Fatalf("after truncate: %+v", c)
	}
}

func TestUpdateLivePageAndRedirect(t *testing.T) {
	s := logServer(t, filepath.Join(t.TempDir(), "update.log"))
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/update/live", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("content type: %q", ct)
	}
	if !strings.Contains(rec.Body.String(), "location.pathname.replace(/\\/live$/, '/log')") {
		t.Fatal("the live page must poll the log endpoint derived from its own path")
	}
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/mail/live", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("mail live code=%d", rec.Code)
	}

	cfg := config.Defaults()
	cfg.Update.Enabled = false
	cfg.Server.UpdateLog = filepath.Join(t.TempDir(), "update.log")
	cfg.Server.UpdateCommand = []string{"sh", "-c", "echo hi"}
	app, _, _ := newTestApp(t, "")
	s = newServer(cfg, app)
	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/update", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/update/live" {
		t.Fatalf("redirect: %d %q", rec.Code, rec.Header().Get("Location"))
	}
}
