package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/alerts"
	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/mail"
	"github.com/rodvieirasilva/phone-status/internal/services"
	"github.com/rodvieirasilva/phone-status/internal/stats"
	"github.com/rodvieirasilva/phone-status/internal/uback"
	"github.com/rodvieirasilva/phone-status/internal/updates"
)

// server exposes the stats over HTTP, compatible with the Glance dashboard.
type server struct {
	app       *App
	cfg       config.Config
	collector *stats.Collector
	checker   services.Checker
	targets   []services.Target
	client    updates.Client

	mu              sync.Mutex
	updApps         []updates.App
	updAt           time.Time
	updRefreshing   bool
	updRunning      bool
	updStarted      time.Time
	updFinished     time.Time
	updExit         int
	handled         map[string]time.Time // waxum message ids already acted on
	cursor          string               // newest group message seen by the poller
	mailStatus      *mail.Status
	mailAt          time.Time
	mailRefreshing  bool
	mailHead        string
	mailHeadAt      time.Time
	mailHeadErr     string
	ubackAt         time.Time
	ubackStatus     *uback.Status
	ubackRefreshing bool
	ubackTag        string
	ubackTagURL     string
	ubackTagAt      time.Time
	ubackTagErr     string
}

func newServer(cfg config.Config, a *App) *server {
	client := a.newUpdateClient(cfg.Update.Timeout.Value())
	return &server{
		app:       a,
		cfg:       cfg,
		collector: stats.New(stats.OSFS{}, cfg.Stats, cfg.Health),
		checker:   services.New(cfg.Stats.ServiceTimeout.Value()),
		targets:   toTargets(cfg.Services),
		client:    client,
	}
}

// Handler returns the HTTP routes.
func (s *server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/stats", s.handleStats)
	mux.HandleFunc("/health", s.handleHealth)
	mux.HandleFunc("/update", s.handleUpdate)
	mux.HandleFunc("/update/status", s.handleUpdateStatus)
	mux.HandleFunc("/update/live", s.handleUpdateLive)
	mux.HandleFunc("/update/log", s.handleUpdateLog)
	mux.HandleFunc("/webhook/waxum", s.handleWaxumWebhook)
	mux.HandleFunc("/mail/sync", s.handleMailSync)
	mux.HandleFunc("/mail/live", s.handleUpdateLive)
	mux.HandleFunc("/mail/log", s.handleMailLog)
	return mux
}

// mailView returns the cached mail status, refreshing it in the background
// when it is older than mail.refresh_interval. Nil when mail is disabled or
// there is no backup on this machine.
func (s *server) mailView() *mail.Status {
	if !s.cfg.Mail.Enabled {
		return nil
	}
	s.mu.Lock()
	st, at := s.mailStatus, s.mailAt
	fresh := st != nil && time.Since(at) < s.cfg.Mail.RefreshInterval.Value()
	s.mu.Unlock()
	if !fresh {
		s.startMailRefresh()
	}
	if st == nil || !st.Found {
		// The first read happens in the background: /stats must never wait
		// for the archive walk (Glance times the fetch out).
		return nil
	}
	return st
}

// startMailRefresh launches one background mail refresh unless one runs.
func (s *server) startMailRefresh() {
	s.mu.Lock()
	if s.mailRefreshing {
		s.mu.Unlock()
		return
	}
	s.mailRefreshing = true
	s.mu.Unlock()
	go s.refreshMail()
}

// refreshMail recomputes the mail status and checks the mbsync source. The
// head commit is cached for mail.update_check_interval: the branch rarely
// moves and the unauthenticated GitHub limit is 60 requests per hour.
func (s *server) refreshMail() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*s.cfg.Update.Timeout.Value())
	defer cancel()
	st := s.app.mailStatusLocal(s.cfg)

	s.mu.Lock()
	head, headAt, headErr := s.mailHead, s.mailHeadAt, s.mailHeadErr
	s.mu.Unlock()
	if time.Since(headAt) > s.cfg.Mail.UpdateCheckInterval.Value() {
		h, err := s.app.newUpdateClient(s.cfg.Update.Timeout.Value()).HeadCommit(ctx, s.cfg.Mail.UpdateRepo, s.cfg.Mail.UpdateBranch)
		s.mu.Lock()
		// Cache the failure too, so a rate limit is not retried every minute.
		s.mailHeadAt = time.Now()
		if err != nil {
			s.mailHead, s.mailHeadErr = "", err.Error()
		} else {
			s.mailHead, s.mailHeadErr = h, ""
		}
		head, headErr = s.mailHead, s.mailHeadErr
		s.mu.Unlock()
	}
	if st.Found {
		switch {
		case head != "":
			u := mail.CompareBuild(st.MbsyncVersion, head, s.app.Now())
			u.URL = mail.CommitURL(s.cfg.Mail.UpdateRepo, head)
			st.SetUpdate(u)
		case headErr != "":
			st.SetUpdate(mail.Update{State: "unknown", Text: "update check failed: " + headErr, Current: st.MbsyncVersion})
		}
	}

	s.mu.Lock()
	s.mailStatus = &st
	s.mailAt = time.Now()
	s.mailRefreshing = false
	s.mu.Unlock()
}

func (s *server) snapshot(withUpdates bool) stats.Snapshot {
	snap := s.collector.Snapshot()
	snap.Services = s.checker.Check(s.targets)
	if withUpdates {
		snap.Updates = s.updates()
	}
	snap.Updater = s.updaterView()
	if view := s.mailView(); view != nil {
		snap.Mail = view
	}
	if view := s.ubackView(); view != nil {
		snap.Uback = view
	}
	return snap
}

// ubackView returns the UBack status, re-read at most every
// uback.refresh_interval (dumpsys is the expensive part). The first call reads
// it synchronously so the dashboard is never empty.
func (s *server) ubackView() *uback.Status {
	if !s.cfg.Uback.Enabled {
		return nil
	}
	s.mu.Lock()
	st, at := s.ubackStatus, s.ubackAt
	stale := st == nil || time.Since(at) >= s.cfg.Uback.RefreshInterval.Value()
	s.mu.Unlock()
	if stale {
		// dumpsys is slow: refresh in the background and serve the last
		// value, so /stats never waits.
		go s.refreshUbackStatus()
	}
	if st == nil || !st.Installed {
		return nil
	}
	return st
}

// refreshUbackStatus reads UBack once and stores the result.
func (s *server) refreshUbackStatus() {
	s.mu.Lock()
	if s.ubackRefreshing {
		s.mu.Unlock()
		return
	}
	s.ubackRefreshing = true
	s.mu.Unlock()

	fresh := s.app.ubackStatus(s.cfg)
	if fresh.Installed {
		s.applyUbackUpdate(&fresh)
	}
	s.mu.Lock()
	s.ubackStatus, s.ubackAt = &fresh, time.Now()
	s.ubackRefreshing = false
	s.mu.Unlock()
}

// applyUbackUpdate checks the latest UBack release, cached for
// uback.update_check_interval (failures included).
func (s *server) applyUbackUpdate(st *uback.Status) {
	s.mu.Lock()
	tag, tagURL, tagAt, tagErr := s.ubackTag, s.ubackTagURL, s.ubackTagAt, s.ubackTagErr
	s.mu.Unlock()
	if time.Since(tagAt) > s.cfg.Uback.UpdateCheckInterval.Value() {
		ctx, cancel := context.WithTimeout(context.Background(), s.cfg.Update.Timeout.Value())
		rel, err := s.app.newUpdateClient(s.cfg.Update.Timeout.Value()).Latest(ctx, s.cfg.Uback.UpdateRepo)
		cancel()
		s.mu.Lock()
		s.ubackTagAt = time.Now()
		if err != nil {
			s.ubackTag, s.ubackTagURL, s.ubackTagErr = "", "", err.Error()
		} else {
			s.ubackTag, s.ubackTagURL, s.ubackTagErr = rel.Tag, rel.URL, ""
		}
		tag, tagURL, tagErr = s.ubackTag, s.ubackTagURL, s.ubackTagErr
		s.mu.Unlock()
	}
	switch {
	case tag != "":
		u := uback.CompareVersion(st.Version, tag)
		u.URL = tagURL
		st.SetUpdate(u)
	case tagErr != "":
		st.SetUpdate(uback.Update{State: "unknown", Text: "update check failed: " + tagErr, Current: st.Version})
	}
}

// updates returns the cached release check and refreshes it in the
// background when it is stale. It never blocks on the network: /stats is
// polled by the dashboard, and a slow GitHub call used to make it time out.
func (s *server) updates() updateView {
	if !s.cfg.Update.Enabled {
		return updateView{AvailableText: "update check disabled", Apps: []updates.App{}}
	}
	s.mu.Lock()
	apps, at := s.updApps, s.updAt
	fresh := !at.IsZero() && time.Since(at) < s.cfg.Update.CheckInterval.Value()
	s.mu.Unlock()
	if !fresh {
		s.startRefresh()
	}
	if at.IsZero() {
		return updateView{AvailableText: "checking", CheckedAt: "-", Apps: []updates.App{}}
	}
	return makeUpdateView(apps, at)
}

// startRefresh launches one background release check unless one is running.
func (s *server) startRefresh() {
	s.mu.Lock()
	if s.updRefreshing {
		s.mu.Unlock()
		return
	}
	s.updRefreshing = true
	s.mu.Unlock()
	go s.refreshUpdates()
}

// refreshUpdates performs one release check and stores the result.
func (s *server) refreshUpdates() {
	ctx, cancel := context.WithTimeout(context.Background(), s.cfg.Update.Timeout.Value())
	defer cancel()
	apps := updates.Check(ctx, s.client, s.cfg.Checks, updates.DefaultResolver())
	now := time.Now()
	s.mu.Lock()
	s.updApps, s.updAt = apps, now
	s.updRefreshing = false
	s.mu.Unlock()
}

func (s *server) handleStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(s.snapshot(true)); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(s.collector.Snapshot().Health); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Redirect(w, r, "/update/live", http.StatusSeeOther)
		return
	}
	if len(s.cfg.Server.UpdateCommand) == 0 {
		http.Error(w, "no update command configured", http.StatusNotImplemented)
		return
	}

	s.mu.Lock()
	if s.updRunning {
		s.mu.Unlock()
		http.Redirect(w, r, "/update/live", http.StatusSeeOther)
		return
	}
	logFile, err := os.Create(s.updateLogPath())
	if err != nil {
		s.mu.Unlock()
		http.Error(w, "cannot write update log", http.StatusInternalServerError)
		return
	}
	cmdArgs := append([]string(nil), s.cfg.Server.UpdateCommand...)
	if s.cfg.Server.UpdateUser != "" {
		cmdArgs = append([]string{"su", s.cfg.Server.UpdateUser}, cmdArgs...)
	}
	cmd := exec.Command(cmdArgs[0], cmdArgs[1:]...)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		logFile.Close()
		s.mu.Unlock()
		http.Error(w, "cannot start updater", http.StatusInternalServerError)
		return
	}
	s.updRunning = true
	s.updStarted = time.Now()
	s.mu.Unlock()

	go func() {
		err := cmd.Wait()
		logFile.Close()
		code := 0
		if err != nil {
			code = -1
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				code = exit.ExitCode()
			}
		}
		s.mu.Lock()
		s.updRunning = false
		s.updExit = code
		s.updFinished = time.Now()
		s.updApps = nil
		s.updAt = time.Time{}
		elapsed := s.updFinished.Sub(s.updStarted)
		s.mu.Unlock()
		s.notifyUpdateDone(code, elapsed)
	}()
	http.Redirect(w, r, "/update/live", http.StatusSeeOther)
}

// updaterView is the /update state exposed in /stats for the dashboard.
type updaterView struct {
	Running  bool   `json:"running"`
	State    string `json:"state"`
	Started  string `json:"started,omitempty"`
	Finished string `json:"finished,omitempty"`
	ExitCode int    `json:"exit_code"`
	Duration string `json:"duration,omitempty"`
}

func (s *server) updaterView() updaterView {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := updaterView{Running: s.updRunning, ExitCode: s.updExit}
	if !s.updStarted.IsZero() {
		v.Started = s.updStarted.Format("15:04:05")
	}
	switch {
	case s.updRunning:
		v.State = "running since " + v.Started
	case !s.updFinished.IsZero():
		v.Finished = s.updFinished.Format("15:04:05")
		v.Duration = s.updFinished.Sub(s.updStarted).Round(time.Second).String()
		v.State = fmt.Sprintf("finished %s in %s (exit %d)", v.Finished, v.Duration, v.ExitCode)
	default:
		v.State = "idle"
	}
	return v
}

// notifyUpdateDone reports the /update result through the alert channels,
// as configured by alerts.notify_update.
func (s *server) notifyUpdateDone(exit int, elapsed time.Duration) {
	switch s.cfg.Alerts.NotifyUpdate {
	case config.NotifyAlways:
	case config.NotifyFailure:
		if exit == 0 {
			return
		}
	default:
		return
	}
	result := "ok"
	if exit != 0 {
		result = fmt.Sprintf("failed (exit %d)", exit)
	}
	text := fmt.Sprintf("🔄 %s: update %s after %s",
		alerts.DisplayName(s.cfg.Server.Name), result, elapsed.Round(time.Second))
	if err := s.app.channelNotifier(s.cfg)(text); err != nil {
		fmt.Fprintf(s.app.Stderr, "phone-status: update notification failed: %v\n", err)
	}
}

func (s *server) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	running := s.updRunning
	started := s.updStarted
	s.mu.Unlock()

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if running {
		_, _ = w.Write([]byte("update running since " + started.Format("15:04:05") + "\n\n"))
	} else {
		_, _ = w.Write([]byte("no update running - last: " + s.updaterView().State + "\n\n"))
	}
	if logPath := s.cfg.Server.UpdateLog; logPath != "" {
		_, _ = w.Write([]byte(tailLines(logPath, 60)))
	}
}

func tailLines(path string, max int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > max {
		lines = lines[len(lines)-max:]
	}
	return strings.Join(lines, "\n")
}
