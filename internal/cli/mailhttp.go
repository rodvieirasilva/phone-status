package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/mail"
)

// mailLogPath is the log the sync writes itself (state/mail-sync.log).
func (s *server) mailLogPath() string {
	return s.cfg.Mail.Path + "/state/mail-sync.log"
}

// mailSyncRunning reports whether a sync holds the lock right now.
func (s *server) mailSyncRunning() bool {
	return mail.Running(s.cfg.Mail.Path)
}

// handleMailSync starts the configured sync command; it is the mail twin of
// /update. Without mail.sync_command it only redirects to the live log.
func (s *server) handleMailSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Redirect(w, r, "/mail/live", http.StatusSeeOther)
		return
	}
	if len(s.cfg.Mail.SyncCommand) == 0 || s.mailSyncRunning() {
		http.Redirect(w, r, "/mail/live", http.StatusSeeOther)
		return
	}
	cmd := exec.Command(s.cfg.Mail.SyncCommand[0], s.cfg.Mail.SyncCommand[1:]...)
	logFile, err := os.OpenFile(s.mailLogPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		http.Error(w, "cannot write the mail log", http.StatusInternalServerError)
		return
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		logFile.Close()
		http.Error(w, "cannot start the mail sync", http.StatusInternalServerError)
		return
	}
	s.mu.Lock()
	s.mailAt = time.Time{} // refresh the status after the run
	s.mu.Unlock()
	go func() {
		_ = cmd.Wait()
		logFile.Close()
	}()
	http.Redirect(w, r, "/mail/live", http.StatusSeeOther)
}

// handleMailLog is /update/log for the mail sync log: chunks after ?offset=.
func (s *server) handleMailLog(w http.ResponseWriter, r *http.Request) {
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if offset < 0 {
		offset = 0
	}
	chunk := updateLogChunk{Running: s.mailSyncRunning()}
	chunk.State = s.mailState()
	if f, err := os.Open(s.mailLogPath()); err == nil {
		defer f.Close()
		if info, err := f.Stat(); err == nil && offset > info.Size() {
			offset = 0
			chunk.Reset = true
		}
		if _, err := f.Seek(offset, io.SeekStart); err == nil {
			buf := make([]byte, 64<<10)
			n, _ := f.Read(buf)
			chunk.Text = string(buf[:n])
			chunk.Offset = offset + int64(n)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(chunk)
}

// mailState is a one-line state for the live page header.
func (s *server) mailState() string {
	if s.mailSyncRunning() {
		return "syncing now"
	}
	if st := s.mailView(); st != nil {
		return st.StatusText
	}
	return "idle"
}
