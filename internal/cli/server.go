package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/services"
	"github.com/rodvieirasilva/phone-status/internal/stats"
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

	mu         sync.Mutex
	updApps    []updates.App
	updAt      time.Time
	updRunning bool
	updStarted time.Time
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
	return mux
}

func (s *server) snapshot(ctx context.Context, withUpdates bool) stats.Snapshot {
	snap := s.collector.Snapshot()
	snap.Services = s.checker.Check(s.targets)
	if withUpdates {
		snap.Updates = s.updates(ctx)
	}
	return snap
}

func (s *server) updates(ctx context.Context) updateView {
	if !s.cfg.Update.Enabled {
		return updateView{AvailableText: "update check disabled", Apps: []updates.App{}}
	}
	s.mu.Lock()
	if !s.updAt.IsZero() && time.Since(s.updAt) < s.cfg.Update.CheckInterval.Value() {
		apps, at := s.updApps, s.updAt
		s.mu.Unlock()
		return makeUpdateView(apps, at)
	}
	s.mu.Unlock()

	apps := updates.Check(ctx, s.client, s.cfg.Checks, updates.DefaultResolver())
	now := time.Now()
	s.mu.Lock()
	s.updApps, s.updAt = apps, now
	s.mu.Unlock()
	return makeUpdateView(apps, now)
}

func (s *server) handleStats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(s.snapshot(r.Context(), true)); err != nil {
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
		http.Redirect(w, r, "/update/status", http.StatusSeeOther)
		return
	}
	if len(s.cfg.Server.UpdateCommand) == 0 {
		http.Error(w, "no update command configured", http.StatusNotImplemented)
		return
	}

	s.mu.Lock()
	if s.updRunning {
		s.mu.Unlock()
		http.Redirect(w, r, "/update/status", http.StatusSeeOther)
		return
	}
	logPath := s.cfg.Server.UpdateLog
	if logPath == "" {
		logPath = "/tmp/phone-status-update.log"
	}
	logFile, err := os.Create(logPath)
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
		_ = cmd.Wait()
		logFile.Close()
		s.mu.Lock()
		s.updRunning = false
		s.updApps = nil
		s.updAt = time.Time{}
		s.mu.Unlock()
	}()
	http.Redirect(w, r, "/update/status", http.StatusSeeOther)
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
		_, _ = w.Write([]byte("no update running\n\n"))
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
