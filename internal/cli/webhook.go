package cli

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/alerts"
	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/stats"
	"github.com/rodvieirasilva/phone-status/internal/waxum"
)

// waxumEvent is the webhook payload waxum posts for session events.
type waxumEvent struct {
	SessionID string `json:"session_id"`
	Event     string `json:"event"`
	Timestamp int64  `json:"timestamp"`
	Data      struct {
		From      string `json:"from"`
		FromPhone string `json:"from_phone"`
		Chat      string `json:"chat"`
		MessageID string `json:"message_id"`
		IsFromMe  bool   `json:"is_from_me"`
		IsGroup   bool   `json:"is_group"`
		PushName  string `json:"push_name"`
		Text      string `json:"text"`
	} `json:"data"`
}

// handleWaxumWebhook receives waxum events. A "/status" command in the
// configured group is answered with a snapshot reply; everything else is
// acknowledged and ignored so waxum does not retry it.
func (s *server) handleWaxumWebhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "cannot read body", http.StatusBadRequest)
		return
	}
	if secret := s.cfg.Waxum.WebhookSecret; secret != "" && !validWebhookSignature(secret, r, body) {
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}
	var ev waxumEvent
	if err := json.Unmarshal(body, &ev); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
	if ev.Event != "message" {
		return
	}
	// Own messages are allowed: in a homelab group the operator often is the
	// bot's own WhatsApp account. Echoes of our replies are skipped by id.
	s.handleCommand(ev.Data.Chat, ev.Data.MessageID, ev.Data.Text)
}

// handleCommand answers a /status command from chat, at most once per
// message id (the webhook and the poller can both see the same message).
func (s *server) handleCommand(chat, messageID, text string) {
	group := s.cfg.Waxum.Group
	if group != "" && chat != group {
		return
	}
	if !matchesCommand(s.cfg.Waxum.Command, s.cfg.Waxum.CommandMatch, text) {
		return
	}
	if !s.markHandled(messageID) {
		return
	}
	reply := s.statusText()
	go s.sendWaxumReply(chat, reply, messageID)
}

// validWebhookSignature checks waxum's HMAC: sha256 over
// "<timestamp>.<payload>", hex encoded in X-Webhook-Signature.
func validWebhookSignature(secret string, r *http.Request, body []byte) bool {
	ts := r.Header.Get("X-Webhook-Timestamp")
	sig := r.Header.Get("X-Webhook-Signature")
	if ts == "" || !strings.HasPrefix(sig, "sha256=") {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "." + string(body)))
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(sig))
}

// matchesCommand reports whether text invokes command under the configured
// mode: "exact" (default, the whole message), "contains" (case-insensitive
// anywhere in the text) or "regex" (command is the pattern).
func matchesCommand(command, mode, text string) bool {
	if strings.TrimSpace(command) == "" {
		command = "/status"
	}
	switch mode {
	case config.MatchContains:
		return strings.Contains(strings.ToLower(text), strings.ToLower(command))
	case config.MatchRegex:
		re, err := regexp.Compile(command)
		if err != nil {
			return false
		}
		return re.MatchString(text)
	default: // exact
		return strings.EqualFold(strings.TrimSpace(text), strings.TrimSpace(command))
	}
}

// sendWaxumReply answers a command through waxum, quoting the message.
func (s *server) sendWaxumReply(chat, text, replyTo string) {
	cfg := s.cfg
	client := waxum.New(cfg.Waxum.URL, cfg.Waxum.Session, cfg.Waxum.Timeout.Value())
	client.Token = cfg.Waxum.Token
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Waxum.Timeout.Value())
	defer cancel()
	id, err := client.SendText(ctx, chat, WithPrefix(cfg.Waxum.Prefix, text), replyTo)
	if err != nil {
		fmt.Fprintf(s.app.Stderr, "phone-status: waxum reply failed: %v\n", err)
		return
	}
	s.markHandled(id) // the reply must never trigger the command again
}

// WithPrefix signs an outgoing message with its sender tag ("@phone-status
// ..."), so a shared waxum session stays attributable.
func WithPrefix(prefix, text string) string {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		return text
	}
	return prefix + " " + text
}

// handledTTL is how long a message id is remembered.
const handledTTL = 10 * time.Minute

// markHandled records id and reports false when it was already seen. Used
// for both incoming commands and our own replies, so the webhook and the
// store poller never act twice on one message.
func (s *server) markHandled(id string) bool {
	if id == "" {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handled == nil {
		s.handled = map[string]time.Time{}
	}
	if _, ok := s.handled[id]; ok {
		return false
	}
	now := time.Now()
	for k, at := range s.handled {
		if now.Sub(at) > handledTTL {
			delete(s.handled, k)
		}
	}
	s.handled[id] = now
	return true
}

// isHandled reports whether id was already acted on.
func (s *server) isHandled(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.handled[id]
	return ok
}

// runStatusPoller watches the group in waxum's store. waxum does not push a
// webhook for messages sent through its own API, so a /status typed by the
// operator's own account would otherwise never be seen. The first poll only
// records a cursor: old commands are not answered after a restart.
func (s *server) runStatusPoller(ctx context.Context) {
	interval := s.cfg.Waxum.PollInterval.Value()
	if interval <= 0 || s.cfg.Waxum.Group == "" || s.cfg.Waxum.Session == "" {
		return
	}
	client := waxum.New(s.cfg.Waxum.URL, s.cfg.Waxum.Session, s.cfg.Waxum.Timeout.Value())
	client.Token = s.cfg.Waxum.Token
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	s.pollGroup(ctx, client)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.pollGroup(ctx, client)
		}
	}
}

func (s *server) pollGroup(ctx context.Context, client waxum.Client) {
	rows, err := client.ChatMessages(ctx, s.cfg.Waxum.Group, 20)
	if err != nil || len(rows) == 0 {
		return
	}
	s.mu.Lock()
	cursor := s.cursor
	s.cursor = rows[0].ID // rows are newest first
	s.mu.Unlock()
	if cursor == "" {
		return // first poll: only establish the cursor
	}
	// Answer only what arrived after the cursor, oldest first.
	start := len(rows) - 1
	for i, m := range rows {
		if m.ID == cursor {
			start = i - 1
			break
		}
	}
	for i := start; i >= 0; i-- {
		s.handleCommand(s.cfg.Waxum.Group, rows[i].ID, rows[i].Text)
	}
}

// statusText is the short WhatsApp report answered to /status. It uses the
// cached release check, so answering never waits on GitHub.
func (s *server) statusText() string {
	snap := s.snapshot(false)
	upd := s.updates()
	var b strings.Builder
	fmt.Fprintf(&b, "📱 %s\n", alerts.DisplayName(s.cfg.Server.Name))
	fmt.Fprintf(&b, "%s\n", snap.Health.Text)
	fmt.Fprintf(&b, "🔋 battery %d%% · %s · %s °C\n", snap.Battery.Percent, snap.Battery.Status, snap.Battery.Temp)
	fmt.Fprintf(&b, "⚙️ CPU %d%% · %s °C · load %s (%d%% of %d)\n",
		snap.CPU.Percent, snap.CPU.Temp, snap.Load.Raw, snap.Load.Percent, snap.Load.Cores)
	fmt.Fprintf(&b, "🧠 RAM %d%% of %d MB · 💾 disk %d%% · %s GB free\n",
		snap.Memory.UsedPercent, snap.Memory.TotalMB, snap.Disk.UsedPercent, snap.Disk.Free)
	up := 0
	down := make([]string, 0, len(snap.Services))
	for _, svc := range snap.Services {
		if svc.Up {
			up++
		} else {
			down = append(down, svc.Name)
		}
	}
	fmt.Fprintf(&b, "🔌 services %d up", up)
	if len(down) > 0 {
		fmt.Fprintf(&b, " · down: %s", strings.Join(down, ", "))
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "⬆️ %s", upd.AvailableText)
	if upd.CheckedAt != "" && upd.CheckedAt != "-" {
		fmt.Fprintf(&b, " · checked %s", upd.CheckedAt)
	}
	b.WriteString("\n")
	for _, app := range upd.Apps {
		if app.State == "new" {
			fmt.Fprintf(&b, "   %s %s → %s\n", app.Name, orDash(app.Current), app.Latest)
		}
	}
	if m := s.mailView(); m != nil {
		line := "📬 mail: no sync recorded"
		switch {
		case m.Running:
			line = "📬 mail: syncing now"
			if m.RunningSinceText != "" {
				line += " " + m.RunningSinceText
			}
		case m.LastRun != "":
			line = "📬 mail: last sync " + m.LastRun
			if m.LastRunAt != "" {
				line += " at " + m.LastRunAt
			}
		}
		if m.NextRunIn != "" {
			line += " · next run in " + m.NextRunIn
		}
		if m.Update.State == "available" {
			line += " · mbsync " + m.Update.Text
		}
		b.WriteString(line + "\n")
	}
	if ub := s.ubackView(); ub != nil {
		fmt.Fprintf(&b, "📦 UBack: %s", ub.RunningText)
		if ub.Running {
			fmt.Fprintf(&b, " · %s", ub.ProgressText)
		} else {
			fmt.Fprintf(&b, " · last success %s", ub.LastSuccessText)
		}
		if ub.Update.State == "available" {
			fmt.Fprintf(&b, " · %s", ub.Update.Text)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "⏱️ up %s", snap.Uptime.Human)
	return b.String()
}

// registerWaxumWebhook makes sure waxum posts session events to this server.
// The URL defaults to the local listen port, since waxum runs on the phone.
func (a *App) registerWaxumWebhook(ctx context.Context, cfg config.Config) {
	hookURL := cfg.Waxum.WebhookURL
	if hookURL == "" {
		_, port, err := net.SplitHostPort(cfg.Server.Addr)
		if err != nil {
			fmt.Fprintf(a.Stderr, "phone-status: cannot derive the waxum webhook URL from %q: %v\n", cfg.Server.Addr, err)
			return
		}
		hookURL = "http://127.0.0.1:" + port + "/webhook/waxum"
	}
	client := waxum.New(cfg.Waxum.URL, cfg.Waxum.Session, cfg.Waxum.Timeout.Value())
	client.Token = cfg.Waxum.Token
	registered, err := client.EnsureWebhook(ctx, hookURL, cfg.Waxum.WebhookSecret, "message")
	if err != nil {
		fmt.Fprintf(a.Stderr, "phone-status: waxum webhook: %v\n", err)
		return
	}
	if registered {
		fmt.Fprintf(a.Stderr, "phone-status: registered waxum webhook %s\n", hookURL)
	}
}

// runBatteryAlerts samples the battery on a timer and sends alerts through
// waxum. It stops with ctx.
func (a *App) runBatteryAlerts(ctx context.Context, cfg config.Config, collector *stats.Collector) {
	mon := &alerts.Monitor{
		Low:        cfg.Alerts.BatteryLow,
		QuietStart: cfg.Alerts.QuietStart,
		QuietEnd:   cfg.Alerts.QuietEnd,
		Cooldown:   cfg.Alerts.Cooldown.Value(),
		Message:    cfg.Alerts.Message,
		Host:       cfg.Server.Name,
		Now:        a.Now,
		Notify:     a.channelNotifier(cfg),
	}
	tick := func() {
		bat := collector.Battery()
		mon.Tick(bat.Percent, bat.Status, collector.Snapshot().Health.Text)
	}
	tick()
	ticker := time.NewTicker(cfg.Alerts.Interval.Value())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tick()
		}
	}
}
