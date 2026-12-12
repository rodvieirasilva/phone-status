package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := JSON(&buf, map[string]any{"b": 2, "a": 1}); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["a"] != float64(1) {
		t.Fatalf("got %v", got)
	}
	if !strings.Contains(buf.String(), "\n  \"a\"") {
		t.Fatalf("expected indented output: %q", buf.String())
	}
}

func TestTable(t *testing.T) {
	var buf bytes.Buffer
	Table(&buf, []string{"NAME", "PORT"}, [][]string{
		{"ssh", "22"},
		{"a-much-longer-name", "8022"},
	})
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %d lines: %q", len(lines), buf.String())
	}
	if strings.Index(lines[1], "22") != strings.Index(lines[2], "8022") {
		t.Fatalf("columns are not aligned: %q / %q", lines[1], lines[2])
	}
}

func TestColor(t *testing.T) {
	if !ColorEnabled("always", false, true) {
		t.Fatal("always must win")
	}
	if ColorEnabled("never", true, false) {
		t.Fatal("never must win")
	}
	if !ColorEnabled("auto", true, false) {
		t.Fatal("auto + tty")
	}
	if ColorEnabled("auto", true, true) {
		t.Fatal("no-color must win in auto mode")
	}
	if Paint(false, "32", "ok") != "ok" {
		t.Fatal("disabled paint must be a no-op")
	}
	if Paint(true, "32", "ok") != "\x1b[32mok\x1b[0m" {
		t.Fatal("enabled paint must add ANSI codes")
	}
}
