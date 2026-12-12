// Package build carries the version metadata injected at build time.
package build

import "runtime"

// These values are overridden with -ldflags -X at release time.
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

// Repo is the canonical GitHub repository for phone-status.
const Repo = "rodvieirasilva/phone-status"

// Info is the machine-readable description of this build.
type Info struct {
	Version    string `json:"version"`
	Commit     string `json:"commit"`
	Date       string `json:"date"`
	GoVersion  string `json:"go_version"`
	Platform   string `json:"platform"`
	ReleaseURL string `json:"release_url"`
}

// Current returns the build information for the running binary.
func Current() Info {
	url := "https://github.com/" + Repo
	if Version != "dev" {
		url += "/releases/tag/" + Version
	}
	return Info{
		Version:    Version,
		Commit:     Commit,
		Date:       Date,
		GoVersion:  runtime.Version(),
		Platform:   runtime.GOOS + "/" + runtime.GOARCH,
		ReleaseURL: url,
	}
}
