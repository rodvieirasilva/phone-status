//go:build e2e

package tests

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var bin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "phone-status-e2e")
	if err != nil {
		panic(err)
	}
	bin = filepath.Join(dir, "phone-status")
	cmd := exec.Command("go", "build", "-o", bin, "../cmd/phone-status")
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

func run(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errBuf bytes.Buffer
	cmd := exec.Command(bin, args...)
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return out.String(), errBuf.String(), exitErr.ExitCode()
		}
		t.Fatalf("run %v: %v", args, err)
	}
	return out.String(), errBuf.String(), 0
}

func TestVersionJSON(t *testing.T) {
	out, _, code := run(t, "version", "--json")
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	var info map[string]any
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		t.Fatal(err)
	}
	if info["version"] == "" || info["platform"] == "" {
		t.Fatalf("info: %v", info)
	}
}

func TestHelpExitsZero(t *testing.T) {
	out, _, code := run(t, "--help")
	if code != 0 || !strings.Contains(out, "Usage:") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}

func TestStatsJSONSchema(t *testing.T) {
	out, errOut, code := run(t, "stats", "--json", "--no-update-check")
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	var snap map[string]any
	if err := json.Unmarshal([]byte(out), &snap); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"time", "battery", "cpu", "uptime", "load", "memory", "disk", "net", "services", "health"} {
		if _, ok := snap[key]; !ok {
			t.Fatalf("missing key %q in %v", key, snap)
		}
	}
	if errOut != "" {
		t.Fatalf("stderr must be clean, got %q", errOut)
	}
}

func TestUnknownCommandExitsTwo(t *testing.T) {
	_, errOut, code := run(t, "bogus")
	if code != 2 || !strings.Contains(errOut, "unknown command") {
		t.Fatalf("code=%d err=%q", code, errOut)
	}
}
