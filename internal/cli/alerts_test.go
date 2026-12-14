package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/stats"
)

// fakeFS feeds the stats collector without touching the host.
type fakeFS map[string]string

func (f fakeFS) ReadFile(name string) ([]byte, error) {
	if v, ok := f[name]; ok {
		return []byte(v), nil
	}
	return nil, os.ErrNotExist
}
func (f fakeFS) Glob(string) ([]string, error)         { return nil, nil }
func (f fakeFS) Statfs(string) (uint64, uint64, error) { return 0, 0, nil }
func (f fakeFS) Stat(string) (bool, error)             { return false, nil }

func TestRunBatteryAlertsSendsWhenLow(t *testing.T) {
	wsrv, calls := fakeWaxum(t)
	fs := fakeFS{
		"/sys/class/power_supply/battery/capacity": "5",
		"/sys/class/power_supply/battery/status":   "Discharging",
	}
	cfg := config.Defaults()
	cfg.Alerts.Enabled = true
	cfg.Alerts.Interval = config.Duration(5 * time.Millisecond)
	cfg.Alerts.QuietStart = ""
	cfg.Alerts.QuietEnd = ""
	cfg.Alerts.Cooldown = config.Duration(time.Hour)
	cfg.Alerts.Message = "low {battery}"
	cfg.Alerts.Channels = []config.Channel{{
		Type: config.ChannelWaxum,
		Waxum: config.WaxumTarget{
			URL:     wsrv.URL,
			Session: "home",
			Chat:    groupJID,
			Timeout: config.Duration(time.Second),
		},
	}}
	app, _, _ := newTestApp(t, "")
	collector := stats.New(fs, cfg.Stats, cfg.Health)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		app.runBatteryAlerts(ctx, cfg, collector)
		close(done)
	}()
	select {
	case call := <-calls:
		if call.Body["text"] != "@phone-status low 5" || call.Body["to"] != groupJID {
			t.Fatalf("body: %v", call.Body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no alert sent")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("alerts did not stop with the context")
	}
}

func TestChannelNotifierFanOut(t *testing.T) {
	wsrv, calls := fakeWaxum(t)
	var gotMethod, gotBody, gotAuth string
	hsrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(b)
		gotMethod, gotBody, gotAuth = r.Method, string(b), r.Header.Get("Authorization")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer hsrv.Close()
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadGateway)
	}))
	defer broken.Close()

	cfg := config.Defaults()
	cfg.Waxum.Token = "shared-token"
	cfg.Alerts.Channels = []config.Channel{
		{Type: config.ChannelWaxum, Waxum: config.WaxumTarget{URL: wsrv.URL, Session: "home", Chat: groupJID, Timeout: config.Duration(time.Second)}},
		{Type: config.ChannelHTTP, HTTP: config.HTTPTarget{
			URL:     hsrv.URL,
			Method:  "put",
			Body:    `{"text":"{message}"}`,
			Headers: map[string]string{"Authorization": "Bearer hook"},
		}},
		{Type: config.ChannelHTTP, HTTP: config.HTTPTarget{URL: broken.URL}},
	}
	app, _, errBuf := newTestApp(t, "")
	if err := app.channelNotifier(cfg)("battery 5%"); err == nil {
		t.Fatal("a failing watcher must be reported")
	}
	if !strings.Contains(errBuf.String(), "502") {
		t.Fatalf("stderr: %q", errBuf.String())
	}

	select {
	case call := <-calls:
		if call.Body["text"] != "@phone-status battery 5%" || call.Body["to"] != groupJID {
			t.Fatalf("waxum body: %v", call.Body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waxum watcher not called")
	}
	if gotMethod != "PUT" || gotBody != `{"text":"battery 5%"}` || gotAuth != "Bearer hook" {
		t.Fatalf("http watcher: method=%q body=%q auth=%q", gotMethod, gotBody, gotAuth)
	}
}

func TestPostHTTPDefaults(t *testing.T) {
	var gotMethod, gotBody, gotCT string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotMethod, gotBody, gotCT = r.Method, string(b), r.Header.Get("Content-Type")
	}))
	defer srv.Close()
	if err := postHTTP(context.Background(), srv.Client(), config.HTTPTarget{URL: srv.URL}, "raw text"); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotBody != "raw text" || gotCT != "application/json" {
		t.Fatalf("method=%q body=%q ct=%q", gotMethod, gotBody, gotCT)
	}
	if err := postHTTP(context.Background(), srv.Client(), config.HTTPTarget{URL: srv.URL, Method: "GET"}, "ignored"); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodGet || gotBody != "" {
		t.Fatalf("GET must carry no body: %q %q", gotMethod, gotBody)
	}
	if err := postHTTP(context.Background(), srv.Client(), config.HTTPTarget{URL: "http://127.0.0.1:1"}, "x"); err == nil {
		t.Fatal("unreachable endpoint must fail")
	}
}

func TestRegisterWaxumWebhook(t *testing.T) {
	type reg struct {
		Path string
		URL  string
	}
	got := make(chan reg, 1)
	wsrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"webhooks":[]}`))
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		got <- reg{Path: r.URL.Path, URL: body["url"].(string)}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer wsrv.Close()

	cfg := config.Defaults()
	cfg.Waxum.URL = wsrv.URL
	cfg.Waxum.Session = "home"
	cfg.Waxum.Timeout = config.Duration(time.Second)
	cfg.Server.Addr = "127.0.0.1:8089"
	app, _, _ := newTestApp(t, "")
	app.registerWaxumWebhook(context.Background(), cfg)

	select {
	case r := <-got:
		if r.Path != "/api/v1/sessions/home/webhooks" || r.URL != "http://127.0.0.1:8089/webhook/waxum" {
			t.Fatalf("registration: %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("webhook not registered")
	}

	// An explicit URL wins and a bad listen address is skipped quietly.
	cfg.Waxum.WebhookURL = "http://example/hook"
	app.registerWaxumWebhook(context.Background(), cfg)
	select {
	case r := <-got:
		if r.URL != "http://example/hook" {
			t.Fatalf("explicit URL: %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("explicit webhook URL not used")
	}
	cfg.Waxum.WebhookURL = ""
	cfg.Server.Addr = "no-port"
	app.registerWaxumWebhook(context.Background(), cfg)
	select {
	case r := <-got:
		t.Fatalf("unexpected registration: %+v", r)
	case <-time.After(100 * time.Millisecond):
	}
}
