// Package updates checks configured applications against their latest
// GitHub release and compares versions.
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/config"
)

// Release is the subset of the GitHub release API used here.
type Release struct {
	Tag string `json:"tag_name"`
	URL string `json:"html_url"`
}

// Getter resolves the latest release of a check. Source selects the
// implementation, so new release backends only need one case in LatestOf.
type Getter interface {
	LatestFor(ctx context.Context, check config.Check) (Release, error)
}

// Client queries the GitHub releases API.
type Client struct {
	HTTP      *http.Client
	BaseURL   string
	Token     string
	UserAgent string
}

// NewClient returns a GitHub client with the given timeout.
func NewClient(timeout time.Duration) Client {
	return Client{
		HTTP:      &http.Client{Timeout: timeout},
		BaseURL:   "https://api.github.com",
		UserAgent: "phone-status",
	}
}

// Latest fetches the latest release of repo.
func (c Client) Latest(ctx context.Context, repo string) (Release, error) {
	base := c.BaseURL
	if base == "" {
		base = "https://api.github.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(base, "/")+"/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return Release{}, err
	}
	ua := c.UserAgent
	if ua == "" {
		ua = "phone-status"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/vnd.github+json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("github: %s", resp.Status)
	}
	var r Release
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return Release{}, err
	}
	return r, nil
}

// do sends req and, when a token is configured but rejected (401 expired or
// 403 out of quota), retries once unauthenticated instead of failing: a stale
// token must never stop the checks. GET requests are safe to repeat.
func (c Client) do(req *http.Request) (*http.Response, error) {
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if c.Token == "" || (resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden) {
		return resp, nil
	}
	resp.Body.Close()
	anon := req.Clone(req.Context())
	anon.Header.Del("Authorization")
	return client.Do(anon)
}

// HeadCommit returns the current commit sha of a branch (used to tell whether
// a build from a fork branch is outdated).
func (c Client) HeadCommit(ctx context.Context, repo, branch string) (string, error) {
	base := c.BaseURL
	if base == "" {
		base = "https://api.github.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(base, "/")+"/repos/"+repo+"/commits/"+branch, nil)
	if err != nil {
		return "", err
	}
	ua := c.UserAgent
	if ua == "" {
		ua = "phone-status"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/vnd.github+json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("github: %s", resp.Status)
	}
	var commit struct {
		SHA string `json:"sha"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&commit); err != nil {
		return "", err
	}
	return commit.SHA, nil
}

// LatestFor implements Getter for GitHub releases.
func (c Client) LatestFor(ctx context.Context, check config.Check) (Release, error) {
	return c.Latest(ctx, check.Repo)
}

// LatestOf resolves a check through the getter matching its source. An empty
// source means github, and an unknown source is an error instead of a guess.
func LatestOf(ctx context.Context, getter Getter, check config.Check) (Release, error) {
	switch check.Source {
	case "", config.SourceGitHub:
		if getter == nil {
			return Release{}, errors.New("no release getter configured")
		}
		return getter.LatestFor(ctx, check)
	default:
		return Release{}, fmt.Errorf("unknown update source %q", check.Source)
	}
}

// App is one check result.
type App struct {
	Name       string `json:"name"`
	Current    string `json:"current"`
	Latest     string `json:"latest"`
	State      string `json:"state"` // ok | new | unknown
	ReleaseURL string `json:"release_url,omitempty"`
}

// Resolver reads the installed version of a check.
type Resolver struct {
	ReadFile func(string) ([]byte, error)
	Run      func([]string) ([]byte, error)
}

// DefaultResolver uses the real filesystem and exec.
func DefaultResolver() Resolver {
	return Resolver{
		ReadFile: os.ReadFile,
		Run: func(args []string) ([]byte, error) {
			return exec.Command(args[0], args[1:]...).Output()
		},
	}
}

// Current returns the installed version of a check, or "" when unknown.
func (r Resolver) Current(c config.Check) string {
	if c.VersionFile != "" {
		b, err := r.ReadFile(c.VersionFile)
		if err != nil {
			return ""
		}
		return FirstVersion(string(b))
	}
	if len(c.Command) > 0 && r.Run != nil {
		out, err := r.Run(c.Command)
		if err != nil {
			return ""
		}
		return FirstVersion(string(out))
	}
	return ""
}

// FirstVersion extracts the first version-like token from command output.
func FirstVersion(s string) string {
	for _, f := range strings.Fields(s) {
		f = strings.Trim(f, `",'=()[]`)
		f = strings.TrimPrefix(f, "v")
		if f == "" || f[0] < '0' || f[0] > '9' {
			continue
		}
		if !strings.Contains(f, ".") {
			continue
		}
		if i := strings.IndexAny(f, ":-,+"); i > 0 {
			f = f[:i]
		}
		return f
	}
	return ""
}

// ParseVersion parses a dotted version, tolerating missing parts.
func ParseVersion(v string) (major, minor, patch int, ok bool) {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "v"))
	if i := strings.IndexAny(v, "-+"); i > 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) == 0 || parts[0] == "" {
		return 0, 0, 0, false
	}
	nums := []*int{&major, &minor, &patch}
	for i := 0; i < len(parts) && i < len(nums); i++ {
		n := 0
		for _, r := range parts[i] {
			if r < '0' || r > '9' {
				break
			}
			n = n*10 + int(r-'0')
		}
		*nums[i] = n
	}
	if major == 0 && minor == 0 && patch == 0 && len(parts) == 1 && parts[0] != "0" {
		return 0, 0, 0, false
	}
	return major, minor, patch, true
}

// Newer reports whether latest is newer than current.
func Newer(current, latest string) bool {
	ca, cb, cc, ok := ParseVersion(current)
	if !ok {
		return false
	}
	la, lb, lc, ok := ParseVersion(latest)
	if !ok {
		return false
	}
	if ca != la {
		return la > ca
	}
	if cb != lb {
		return lb > cb
	}
	return lc > cc
}

// Check resolves every configured app and compares it to its latest release.
func Check(ctx context.Context, client Client, checks []config.Check, resolver Resolver) []App {
	apps := make([]App, 0, len(checks))
	for _, c := range checks {
		cur := resolver.Current(c)
		rel, err := LatestOf(ctx, client, c)
		app := App{Name: c.Name, Current: cur}
		if err == nil {
			app.Latest = rel.Tag
			app.ReleaseURL = rel.URL
		}
		switch {
		case cur == "" || app.Latest == "":
			app.State = "unknown"
		case Newer(cur, app.Latest):
			app.State = "new"
		default:
			app.State = "ok"
		}
		apps = append(apps, app)
	}
	return apps
}

// Available reports whether any app has a pending update.
func Available(apps []App) bool {
	for _, a := range apps {
		if a.State == "new" {
			return true
		}
	}
	return false
}
