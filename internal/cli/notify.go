package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/alerts"
	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/waxum"
)

// defaultChannelTimeout bounds one alert delivery when a channel sets none.
const defaultChannelTimeout = 8 * time.Second

func channelTimeout(d config.Duration) time.Duration {
	if d.Value() > 0 {
		return d.Value()
	}
	return defaultChannelTimeout
}

// channelNotifier fans an alert out to every configured channel and joins
// their errors: one broken channel must not silence the others.
func (a *App) channelNotifier(cfg config.Config) alerts.Notifier {
	senders := make([]func(ctx context.Context, text string) error, 0, len(cfg.Alerts.Channels))
	for _, ch := range cfg.Alerts.Channels {
		switch ch.Type {
		case config.ChannelWaxum:
			t := ch.Waxum.WithFallback(cfg.Waxum)
			client := waxum.New(t.URL, t.Session, channelTimeout(t.Timeout))
			client.Token = t.Token
			chat, prefix := t.Chat, t.Prefix
			senders = append(senders, func(ctx context.Context, text string) error {
				_, err := client.SendText(ctx, chat, WithPrefix(prefix, text), "")
				return err
			})
		case config.ChannelHTTP:
			h := ch.HTTP
			client := &http.Client{Timeout: channelTimeout(h.Timeout)}
			senders = append(senders, func(ctx context.Context, text string) error {
				return postHTTP(ctx, client, h, text)
			})
		}
	}
	return func(text string) error {
		var errs []error
		for _, send := range senders {
			if err := send(context.Background(), text); err != nil {
				fmt.Fprintf(a.Stderr, "phone-status: channel: %v\n", err)
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}
}

// postHTTP delivers an alert to a generic endpoint. The body template gets
// {message} expanded to the alert text; without a template the text itself
// is the body (except for GET).
func postHTTP(ctx context.Context, client *http.Client, h config.HTTPTarget, text string) error {
	method := strings.ToUpper(strings.TrimSpace(h.Method))
	if method == "" {
		method = http.MethodPost
	}
	body := ""
	if h.Body != "" {
		body = alerts.Expand(h.Body, map[string]string{"message": text})
	} else if method != http.MethodGet {
		body = text
	}
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, h.URL, reader)
	if err != nil {
		return err
	}
	if body != "" {
		ct := h.ContentType
		if ct == "" {
			ct = "application/json"
		}
		req.Header.Set("Content-Type", ct)
	}
	for k, v := range h.Headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("%s %s: %s", method, h.URL, resp.Status)
	}
	return nil
}
