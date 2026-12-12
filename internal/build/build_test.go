package build

import (
	"strings"
	"testing"
)

func TestCurrent(t *testing.T) {
	old := Version
	Version = "v1.2.3"
	t.Cleanup(func() { Version = old })

	info := Current()
	if info.Version != "v1.2.3" {
		t.Fatalf("version: %q", info.Version)
	}
	if want := "https://github.com/" + Repo + "/releases/tag/v1.2.3"; info.ReleaseURL != want {
		t.Fatalf("url: %q, want %q", info.ReleaseURL, want)
	}
	if info.GoVersion == "" || !strings.Contains(info.Platform, "/") {
		t.Fatalf("info: %+v", info)
	}
}

func TestCurrentDev(t *testing.T) {
	old := Version
	Version = "dev"
	t.Cleanup(func() { Version = old })

	if got := Current().ReleaseURL; got != "https://github.com/"+Repo {
		t.Fatalf("url: %q", got)
	}
}
