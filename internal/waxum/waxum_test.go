package waxum

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSendText(t *testing.T) {
	var gotPath, gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_, _ = w.Write([]byte(`{"message_id":"3EB0AA","to":"123@g.us"}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "home", time.Second)
	c.Token = "tok"
	id, err := c.SendText(context.Background(), "123@g.us", "hello", "msg-1")
	if err != nil {
		t.Fatal(err)
	}
	if id != "3EB0AA" {
		t.Fatalf("sent id: %q", id)
	}
	if gotPath != "/api/v1/sessions/home/messages/text" {
		t.Fatalf("path: %q", gotPath)
	}
	if gotAuth != "Bearer tok" {
		t.Fatalf("auth: %q", gotAuth)
	}
	var body map[string]string
	if err := json.Unmarshal([]byte(gotBody), &body); err != nil {
		t.Fatal(err)
	}
	if body["to"] != "123@g.us" || body["text"] != "hello" || body["reply_to"] != "msg-1" {
		t.Fatalf("body: %v", body)
	}
}

func TestSendTextError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no session", http.StatusNotFound)
	}))
	defer srv.Close()
	c := New(srv.URL, "missing", time.Second)
	_, err := c.SendText(context.Background(), "1@g.us", "hi", "")
	if err == nil || !strings.Contains(err.Error(), "no session") {
		t.Fatalf("err: %v", err)
	}
}

func TestClientRequiresURLAndSession(t *testing.T) {
	if _, err := (Client{Session: "s"}).SendText(context.Background(), "1", "x", ""); err == nil {
		t.Fatal("missing URL must fail")
	}
	if _, err := (Client{BaseURL: "http://x"}).SendText(context.Background(), "1", "x", ""); err == nil {
		t.Fatal("missing session must fail")
	}
}

func TestEnsureWebhook(t *testing.T) {
	var registered []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/sessions/home/webhooks":
			_, _ = w.Write([]byte(`{"webhooks":[{"id":"1","url":"http://old/hook","enabled":true}],"count":1}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/sessions/home/webhooks":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			registered = append(registered, body)
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "home", time.Second)

	made, err := c.EnsureWebhook(context.Background(), "http://old/hook", "sec", "message")
	if err != nil || made {
		t.Fatalf("existing hook must not be re-registered: made=%v err=%v", made, err)
	}
	made, err = c.EnsureWebhook(context.Background(), "http://new/hook", "sec", "message")
	if err != nil || !made {
		t.Fatalf("missing hook must be registered: made=%v err=%v", made, err)
	}
	if len(registered) != 1 {
		t.Fatalf("registered: %v", registered)
	}
	if registered[0]["url"] != "http://new/hook" || registered[0]["secret"] != "sec" {
		t.Fatalf("registration body: %v", registered[0])
	}
	if _, err := c.EnsureWebhook(context.Background(), "", "", "message"); err == nil {
		t.Fatal("empty URL must fail")
	}
}

func TestWebhookDefaultEvents(t *testing.T) {
	var events []any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"webhooks":[]}`))
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		events, _ = body["events"].([]any)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "home", time.Second)
	if _, err := c.EnsureWebhook(context.Background(), "http://hook", ""); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0] != "message" {
		t.Fatalf("events: %v", events)
	}
}
