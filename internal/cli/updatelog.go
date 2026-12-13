package cli

import (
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

// liveLogPage polls /update/log and appends the text into a full-screen pre.
// Everything is written with textContent, so log output is never interpreted
// as HTML.
const liveLogPage = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>phone-status update</title>
<style>
  html, body { height: 100%; margin: 0; }
  body { background: #0d1117; color: #e6edf3; font: 14px/1.45 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
         display: flex; flex-direction: column; }
  header { display: flex; gap: 1rem; align-items: baseline; justify-content: space-between;
           padding: .6rem 1rem; border-bottom: 1px solid #21262d; flex: 0 0 auto; }
  h1 { font-size: 14px; margin: 0; font-weight: 600; }
  #state { color: #8b949e; }
  #state.running { color: #d29922; }
  #state.ok { color: #3fb950; }
  #state.failed { color: #f85149; }
  pre { flex: 1 1 auto; overflow: auto; margin: 0; padding: 1rem; white-space: pre-wrap; word-break: break-word; }
</style>
</head>
<body>
<header><h1>phone-status · update</h1><span id="state">starting…</span></header>
<pre id="log"></pre>
<script>
(() => {
  const log = document.getElementById('log');
  const state = document.getElementById('state');
  let offset = 0;
  const paint = (s) => {
    state.textContent = s.state;
    state.className = s.running ? 'running' : (/exit 0$/.test(s.state) ? 'ok' : 'failed');
  };
  const nearBottom = () => log.scrollHeight - log.scrollTop - log.clientHeight < 40;
  const tick = async () => {
    try {
      const res = await fetch('/update/log?offset=' + offset, { cache: 'no-store' });
      const d = await res.json();
      if (d.reset) log.textContent = '';
      if (d.text) {
        const stick = nearBottom();
        log.appendChild(document.createTextNode(d.text));
        offset = d.offset;
        if (stick) log.scrollTop = log.scrollHeight;
      }
      paint(d);
      if (d.running) { setTimeout(tick, 1000); return; }
      state.textContent += ' - done';
    } catch (e) {
      state.textContent = 'connection lost - retrying';
      setTimeout(tick, 2000);
    }
  };
  tick();
})();
</script>
</body>
</html>
`
