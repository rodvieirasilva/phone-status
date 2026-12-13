// Package waxum talks to the waxum WhatsApp API gateway: sending text
// messages and keeping the inbound webhook registered.
package waxum

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client is a waxum API client. Every call is scoped to a session.
type Client struct {
	BaseURL   string
	Token     string
	Session   string
	HTTP      *http.Client
	UserAgent string
}

// New returns a client for one session with the given HTTP timeout.
func New(baseURL, session string, timeout time.Duration) Client {
	return Client{
		BaseURL:   baseURL,
		Session:   session,
		HTTP:      &http.Client{Timeout: timeout},
		UserAgent: "phone-status",
	}
}

// Webhook is one registered webhook.
type Webhook struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
}

// StoredMessage is one message read back from the store.
type StoredMessage struct {
	ID          string `json:"id"`
	Text        string `json:"text"`
	FromMe      bool   `json:"from_me"`
	TimestampMS int64  `json:"timestamp_ms"`
}

type webhookList struct {
	Webhooks []Webhook `json:"webhooks"`
}

// do performs one API call and decodes an optional JSON response into out.
func (c Client) do(ctx context.Context, method, path string, body, out any) error {
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		return errors.New("waxum: no base URL configured")
	}
	session := url.PathEscape(c.Session)
	if session == "" {
		return errors.New("waxum: no session configured")
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+"/api/v1/sessions/"+session+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	ua := c.UserAgent
	if ua == "" {
		ua = "phone-status"
	}
	req.Header.Set("User-Agent", ua)
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		msg := strings.TrimSpace(string(snippet))
		if msg == "" {
			msg = resp.Status
		}
		return fmt.Errorf("waxum: %s: %s", resp.Status, msg)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

// SendText sends a text message to a JID (person or group) and returns the
// sent message id. When replyTo is set the message quotes that message id.
func (c Client) SendText(ctx context.Context, to, text, replyTo string) (string, error) {
	body := map[string]string{"to": to, "text": text}
	if replyTo != "" {
		body["reply_to"] = replyTo
	}
	var resp struct {
		MessageID string `json:"message_id"`
	}
	if err := c.do(ctx, http.MethodPost, "/messages/text", body, &resp); err != nil {
		return "", err
	}
	return resp.MessageID, nil
}

// ChatMessages returns the newest messages of a chat (newest first).
func (c Client) ChatMessages(ctx context.Context, chat string, limit int) ([]StoredMessage, error) {
	if limit <= 0 {
		limit = 20
	}
	var rows []StoredMessage
	path := "/store/chats/" + url.PathEscape(chat) + "/messages?limit=" + strconv.Itoa(limit)
	if err := c.do(ctx, http.MethodGet, path, nil, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// ListWebhooks returns the session's registered webhooks.
func (c Client) ListWebhooks(ctx context.Context) ([]Webhook, error) {
	var list webhookList
	if err := c.do(ctx, http.MethodGet, "/webhooks", nil, &list); err != nil {
		return nil, err
	}
	return list.Webhooks, nil
}

// RegisterWebhook subscribes url to the given events ("message", ...).
func (c Client) RegisterWebhook(ctx context.Context, hookURL string, secret string, events ...string) error {
	if len(events) == 0 {
		events = []string{"message"}
	}
	body := map[string]any{"url": hookURL, "events": events}
	if secret != "" {
		body["secret"] = secret
	}
	return c.do(ctx, http.MethodPost, "/webhooks", body, nil)
}

// EnsureWebhook registers hookURL when it is not already registered. It
// returns whether a registration was made.
func (c Client) EnsureWebhook(ctx context.Context, hookURL, secret string, events ...string) (bool, error) {
	if hookURL == "" {
		return false, errors.New("waxum: no webhook URL configured")
	}
	hooks, err := c.ListWebhooks(ctx)
	if err != nil {
		return false, err
	}
	for _, h := range hooks {
		if h.URL == hookURL {
			return false, nil
		}
	}
	return true, c.RegisterWebhook(ctx, hookURL, secret, events...)
}
