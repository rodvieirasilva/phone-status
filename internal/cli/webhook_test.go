package cli

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/waxum"
)

const groupJID = "1203630@g.us"

type waxumCall struct {
	Path string
	Body map[string]string
}

// fakeWaxum records text sends and returns 200.
func fakeWaxum(t *testing.T) (*httptest.Server, chan waxumCall) {
	t.Helper()
	calls := make(chan waxumCall, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		calls <- waxumCall{Path: r.URL.Path, Body: body}
		_, _ = w.Write([]byte(`{"message_id":"reply-1","to":"` + body["to"] + `"}`))
	}))
	t.Cleanup(srv.Close)
	return srv, calls
}

func webhookServer(t *testing.T, waxumURL string) *server {
	t.Helper()
	cfg := config.Defaults()
	cfg.Update.Enabled = false
	cfg.Services = nil
	cfg.Waxum.URL = waxumURL
	cfg.Waxum.Session = "home"
	cfg.Waxum.Group = groupJID
	cfg.Waxum.Timeout = config.Duration(time.Second)
	app, _, _ := newTestApp(t, "")
	return newServer(cfg, app)
}

func messageEvent(chat, text string, fromMe bool) []byte {
	return messageEventID(chat, text, "msg-1", fromMe)
}

func messageEventID(chat, text, id string, fromMe bool) []byte {
	ev := map[string]any{
		"session_id": "home",
		"event":      "message",
		"data": map[string]any{
			"chat":       chat,
			"text":       text,
			"is_from_me": fromMe,
			"is_group":   strings.HasSuffix(chat, "@g.us"),
			"message_id": id,
			"push_name":  "Rodrigo",
		},
	}
	b, _ := json.Marshal(ev)
	return b
}

func postWebhook(t *testing.T, s *server, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/webhook/waxum", bytes.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func TestWaxumWebhookStatusCommand(t *testing.T) {
	wsrv, calls := fakeWaxum(t)
	s := webhookServer(t, wsrv.URL)

	rec := postWebhook(t, s, messageEvent(groupJID, "/status", false), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d", rec.Code)
	}
	select {
	case call := <-calls:
		if call.Path != "/api/v1/sessions/home/messages/text" {
			t.Fatalf("path: %q", call.Path)
		}
		if call.Body["to"] != groupJID || call.Body["reply_to"] != "msg-1" {
			t.Fatalf("body: %v", call.Body)
		}
		if !strings.HasPrefix(call.Body["text"], "@phone-status ") {
			t.Fatalf("the reply must carry the sender prefix: %q", call.Body["text"])
		}
		for _, want := range []string{"battery", "services", "update check", "up "} {
			if !strings.Contains(strings.ToLower(call.Body["text"]), want) {
				t.Fatalf("reply misses %q: %q", want, call.Body["text"])
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no reply sent")
	}
}

func TestWaxumWebhookIgnoresOtherTraffic(t *testing.T) {
	wsrv, calls := fakeWaxum(t)
	s := webhookServer(t, wsrv.URL)

	for _, body := range [][]byte{
		messageEvent(groupJID, "good morning", false),         // not a command
		messageEvent("5511@s.whatsapp.net", "/status", false), // other chat
		[]byte(`{"event":"receipt","data":{}}`),               // other event
	} {
		if rec := postWebhook(t, s, body, nil); rec.Code != http.StatusOK {
			t.Fatalf("code=%d body=%s", rec.Code, body)
		}
	}
	select {
	case call := <-calls:
		t.Fatalf("unexpected send: %+v", call)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestWaxumWebhookOwnCommandAndEcho(t *testing.T) {
	wsrv, calls := fakeWaxum(t)
	s := webhookServer(t, wsrv.URL)

	// The operator's own /status (same WhatsApp account as the bot) works.
	postWebhook(t, s, messageEvent(groupJID, "/status", true), nil)
	select {
	case <-calls:
	case <-time.After(5 * time.Second):
		t.Fatal("own /status must be answered")
	}
	// Its echo carries the id of the reply we just sent: ignored.
	deadline := time.Now().Add(5 * time.Second)
	for !s.isHandled("reply-1") {
		if time.Now().After(deadline) {
			t.Fatal("sent id not recorded")
		}
		time.Sleep(5 * time.Millisecond)
	}
	postWebhook(t, s, messageEventID(groupJID, "/status", "reply-1", true), nil)
	select {
	case call := <-calls:
		t.Fatalf("echo of our own reply must be ignored: %+v", call)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestStatusPoller(t *testing.T) {
	wsrv, calls := fakeWaxum(t)
	rows := []waxum.StoredMessage{
		{ID: "m2", Text: "/status", FromMe: true},
		{ID: "m1", Text: "hello"},
	}
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/sessions/home/store/chats/"+groupJID+"/messages" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(rows)
	}))
	defer store.Close()

	s := webhookServer(t, wsrv.URL)
	client := waxum.New(store.URL, "home", time.Second) // reads the store, sends through wsrv

	// First poll only records the cursor: old commands are not answered.
	s.pollGroup(context.Background(), client)
	select {
	case call := <-calls:
		t.Fatalf("first poll must not answer: %+v", call)
	case <-time.After(100 * time.Millisecond):
	}

	// A new /status typed by the operator's own account (from_me) arrives.
	rows = append([]waxum.StoredMessage{{ID: "m3", Text: "/status", FromMe: true}}, rows...)
	s.pollGroup(context.Background(), client)
	select {
	case <-calls:
	case <-time.After(5 * time.Second):
		t.Fatal("new own /status must be answered by the poller")
	}

	// The same message seen again (store repeat or webhook) is not answered twice.
	s.pollGroup(context.Background(), client)
	postWebhook(t, s, messageEventID(groupJID, "/status", "m3", true), nil)
	select {
	case call := <-calls:
		t.Fatalf("duplicate must be ignored: %+v", call)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestStatusTextReportsEverything(t *testing.T) {
	versionFile := filepath.Join(t.TempDir(), "VERSION")
	if err := os.WriteFile(versionFile, []byte("v1.0.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/app/releases/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v9.9.9","html_url":"https://example/rel"}`))
		case "/repos/rodvieirasilva/isync/commits/android":
			_, _ = w.Write([]byte(`{"sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`))
		case "/repos/rodvieirasilva/uback/releases/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v9.9.9","html_url":"https://example/uback"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer gh.Close()

	cfg := config.Defaults()
	cfg.Services = nil
	cfg.Update.Enabled = true
	cfg.Update.Repo = "o/self"
	cfg.Checks = []config.Check{{Name: "app", Repo: "o/app", VersionFile: versionFile}}
	cfg.Mail.Path = mailFixture(t)
	cfg.Uback.StateDir = ubackFixture(t)
	cfg.Uback.NotificationCommand = nil
	cfg.Uback.VersionCommand = nil
	cfg.Uback.ServiceCommand = nil
	cfg.Waxum.Group = groupJID
	app, _, _ := newTestApp(t, gh.URL)
	s := newServer(cfg, app)
	s.refreshUpdates()
	s.refreshMail()
	s.refreshUbackStatus()

	text := s.statusText()
	for _, want := range []string{
		"📬 mail: last sync ok at 2026-12-13 21:30:13",
		"next run in",
		"mbsync update available:",
		"📦 UBack:",
		"last success",
		"app 1.0.0 → v9.9.9",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("status misses %q:\n%s", want, text)
		}
	}
}

func TestWaxumWebhookCommandVariants(t *testing.T) {
	contains := map[string]bool{
		"/status":        true,
		"/STATUS":        true,
		"/status@123456": true,
		"/status now":    true,
		"hey /status?":   true, // contains: anywhere in the message
		"/statuses":      true, // contains: a known over-match, use regex to avoid it
		"status":         false,
		"":               false,
	}
	for text, want := range contains {
		if got := matchesCommand("/status", config.MatchContains, text); got != want {
			t.Errorf("contains %q = %v, want %v", text, got, want)
		}
	}
	exact := map[string]bool{
		"/status":     true,
		" /STATUS ":   true,
		"/status now": false,
		"hey /status": false,
	}
	for text, want := range exact {
		if got := matchesCommand("/status", config.MatchExact, text); got != want {
			t.Errorf("exact %q = %v, want %v", text, got, want)
		}
	}
	regex := map[string]bool{
		"/status":      true,
		"hey /status?": true,
		"/status now":  true,
		"/statuses":    false,
	}
	for text, want := range regex {
		if got := matchesCommand(`(?i)/status\b`, config.MatchRegex, text); got != want {
			t.Errorf("regex %q = %v, want %v", text, got, want)
		}
	}
	if matchesCommand("(unclosed", config.MatchRegex, "/status") {
		t.Error("an invalid regex must not match")
	}
	if !matchesCommand("", config.MatchContains, "/status") {
		t.Error("an empty command must default to /status")
	}
}

func TestWaxumWebhookSignature(t *testing.T) {
	wsrv, calls := fakeWaxum(t)
	s := webhookServer(t, wsrv.URL)
	s.cfg.Waxum.WebhookSecret = "s3cret"
	body := messageEvent(groupJID, "/status", false)

	if rec := postWebhook(t, s, body, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unsigned must be rejected, code=%d", rec.Code)
	}

	ts := "1765600000"
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write([]byte(ts + "." + string(body)))
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	rec := postWebhook(t, s, body, map[string]string{
		"X-Webhook-Timestamp": ts,
		"X-Webhook-Signature": sig,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("signed code=%d", rec.Code)
	}
	select {
	case <-calls:
	case <-time.After(5 * time.Second):
		t.Fatal("signed command got no reply")
	}

	bad := postWebhook(t, s, body, map[string]string{
		"X-Webhook-Timestamp": ts,
		"X-Webhook-Signature": "sha256=00",
	})
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("wrong signature code=%d", bad.Code)
	}
}

func TestWaxumWebhookBadRequests(t *testing.T) {
	wsrv, _ := fakeWaxum(t)
	s := webhookServer(t, wsrv.URL)

	req := httptest.NewRequest(http.MethodGet, "/webhook/waxum", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET code=%d", rec.Code)
	}
	if rec := postWebhook(t, s, []byte("not json"), nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json code=%d", rec.Code)
	}
}

func TestStatsDoesNotBlockOnReleaseCheck(t *testing.T) {
	block := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(block) }) }
	defer release()
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-block
		_, _ = w.Write([]byte(`{"tag_name":"v1.0.0"}`))
	}))
	defer gh.Close()

	cfg := config.Defaults()
	cfg.Services = nil
	cfg.Update.Enabled = true
	cfg.Update.Repo = "o/self"
	cfg.Update.CheckInterval = config.Duration(time.Hour)
	cfg.Checks = []config.Check{{Name: "app", Repo: "o/app", VersionFile: "/nonexistent"}}
	app, _, _ := newTestApp(t, gh.URL)
	s := newServer(cfg, app)

	started := time.Now()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stats", nil))
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("/stats blocked on the release check: %v", elapsed)
	}
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"available_text":"checking"`) {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}

	release() // let the background refresh finish
	deadline := time.Now().Add(5 * time.Second)
	for {
		rec = httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/stats", nil))
		if !strings.Contains(rec.Body.String(), `"available_text":"checking"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("background refresh never stored its result")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
