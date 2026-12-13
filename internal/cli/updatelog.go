package cli

import (
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
)

// updateLogChunk is one poll of the /update log: new text since the
// requested offset plus the current run state.
type updateLogChunk struct {
	Text    string `json:"text"`
	Offset  int64  `json:"offset"`
	Running bool   `json:"running"`
	State   string `json:"state"`
	Reset   bool   `json:"reset,omitempty"` // the log was truncated by a new run
}

// updateLogPath is the file the update command writes to.
func (s *server) updateLogPath() string {
	if s.cfg.Server.UpdateLog != "" {
		return s.cfg.Server.UpdateLog
	}
	return "/tmp/phone-status-update.log"
}

// handleUpdateLog returns the log text after ?offset=, so the live page can
// append it as the update runs. Each poll reads at most 64 KiB.
func (s *server) handleUpdateLog(w http.ResponseWriter, r *http.Request) {
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if offset < 0 {
		offset = 0
	}
	view := s.updaterView()
	chunk := updateLogChunk{Running: view.Running, State: view.State}
	if f, err := os.Open(s.updateLogPath()); err == nil {
		defer f.Close()
		if info, err := f.Stat(); err == nil && offset > info.Size() {
			offset = 0 // a new run truncated the log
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

// handleUpdateLive renders a full-screen log page that follows the update.
func (s *server) handleUpdateLive(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, liveLogPage)
}

//go:embed update-live.html
var liveLogPage string
