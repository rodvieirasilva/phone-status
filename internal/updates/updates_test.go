package updates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rodvieirasilva/phone-status/internal/config"
)

func TestFirstVersion(t *testing.T) {
	cases := map[string]string{
		"AdGuard Home, version v0.107.63": "0.107.63",
		"Caddy v2.10.0 h1:abc":            "2.10.0",
		"31.1:MAGISK:R":                   "31.1",
		"version = \"2.0.0\"":             "2.0.0",
		"v0.8.8":                          "0.8.8",
		"no version here":                 "",
		"":                                "",
		"time 12:34:56 no dots":           "",
	}
	for in, want := range cases {
		if got := FirstVersion(in); got != want {
			t.Errorf("FirstVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseVersion(t *testing.T) {
	major, minor, patch, ok := ParseVersion("v1.2.3-beta.1")
	if !ok || major != 1 || minor != 2 || patch != 3 {
		t.Fatalf("got %d.%d.%d ok=%v", major, minor, patch, ok)
	}
	if _, _, _, ok := ParseVersion("nope"); ok {
		t.Fatal("nope must not parse")
	}
	if _, _, _, ok := ParseVersion(""); ok {
		t.Fatal("empty must not parse")
	}
	if _, _, _, ok := ParseVersion("0"); !ok {
		t.Fatal("0 must parse")
	}
}

func TestNewer(t *testing.T) {
	cases := []struct {
		current, latest string
		want            bool
	}{
		{"0.1.0", "v0.1.1", true},
		{"0.1.0", "v0.2.0", true},
		{"1.9.9", "v2.0.0", true},
		{"0.2.0", "v0.2.0", false},
		{"0.107.63", "v0.107.62", false},
		{"31.1", "31.10", true},
		{"", "v1.0.0", false},
		{"dev", "v1.0.0", false},
	}
	for _, c := range cases {
		if got := Newer(c.current, c.latest); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.current, c.latest, got, c.want)
		}
	}
}

func TestClientLatest(t *testing.T) {
	var gotPath, gotAuth, gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotUA = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(`{"tag_name":"v1.2.3","html_url":"https://example/rel"}`))
	}))
	defer srv.Close()

	c := Client{HTTP: srv.Client(), BaseURL: srv.URL, Token: "tok"}
	rel, err := c.Latest(context.Background(), "owner/repo")
	if err != nil {
		t.Fatal(err)
	}
	if rel.Tag != "v1.2.3" || rel.URL != "https://example/rel" {
		t.Fatalf("release: %+v", rel)
	}
	if gotPath != "/repos/owner/repo/releases/latest" {
		t.Fatalf("path: %q", gotPath)
	}
	if gotAuth != "Bearer tok" || gotUA != "phone-status" {
		t.Fatalf("headers: auth=%q ua=%q", gotAuth, gotUA)
	}
}

func TestClientFallsBackWithoutToken(t *testing.T) {
	var auths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		auths = append(auths, auth)
		if auth != "" {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"tag_name":"v1.0.0"}`))
	}))
	defer srv.Close()

	c := Client{HTTP: srv.Client(), BaseURL: srv.URL, Token: "expired"}
	rel, err := c.Latest(context.Background(), "o/r")
	if err != nil || rel.Tag != "v1.0.0" {
		t.Fatalf("an expired token must fall back to anonymous: %+v %v", rel, err)
	}
	if len(auths) != 2 || auths[0] != "Bearer expired" || auths[1] != "" {
		t.Fatalf("auth attempts: %v", auths)
	}

	// Without a token there is no retry.
	auths = nil
	if _, err := (Client{HTTP: srv.Client(), BaseURL: srv.URL}).Latest(context.Background(), "o/r"); err != nil {
		t.Fatal(err)
	}
	if len(auths) != 1 {
		t.Fatalf("anonymous attempts: %v", auths)
	}
}

func TestClientLatestError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	c := Client{HTTP: srv.Client(), BaseURL: srv.URL}
	if _, err := c.Latest(context.Background(), "owner/repo"); err == nil {
		t.Fatal("expected an error for a 500")
	}
}

func TestResolverCurrent(t *testing.T) {
	r := Resolver{
		ReadFile: func(name string) ([]byte, error) {
			if name == "/version" {
				return []byte("v1.4.0\n"), nil
			}
			return nil, http.ErrNotSupported
		},
		Run: func(args []string) ([]byte, error) {
			if args[0] == "ok" {
				return []byte("App v2.0.1 extra"), nil
			}
			return nil, http.ErrNotSupported
		},
	}
	if got := r.Current(config.Check{VersionFile: "/version"}); got != "1.4.0" {
		t.Fatalf("file: %q", got)
	}
	if got := r.Current(config.Check{Command: []string{"ok"}}); got != "2.0.1" {
		t.Fatalf("command: %q", got)
	}
	if got := r.Current(config.Check{VersionFile: "/missing"}); got != "" {
		t.Fatalf("missing file: %q", got)
	}
	if got := r.Current(config.Check{Command: []string{"fail"}}); got != "" {
		t.Fatalf("failing command: %q", got)
	}
	if got := r.Current(config.Check{}); got != "" {
		t.Fatalf("empty check: %q", got)
	}
}

func TestLatestOf(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o/r/releases/latest" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"tag_name":"v1.2.3"}`))
	}))
	defer srv.Close()
	client := Client{HTTP: srv.Client(), BaseURL: srv.URL}
	ctx := context.Background()

	for _, source := range []string{"", config.SourceGitHub} {
		rel, err := LatestOf(ctx, client, config.Check{Source: source, Repo: "o/r"})
		if err != nil || rel.Tag != "v1.2.3" {
			t.Fatalf("source %q: %+v %v", source, rel, err)
		}
	}
	if _, err := LatestOf(ctx, client, config.Check{Source: "gitlab", Repo: "o/r"}); err == nil {
		t.Fatal("unknown source must fail")
	}
	if _, err := LatestOf(ctx, nil, config.Check{Repo: "o/r"}); err == nil {
		t.Fatal("nil getter must fail")
	}
}

func TestCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/newer/releases/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v2.0.0","html_url":"https://github.com/o/newer/releases/tag/v2.0.0"}`))
		case "/repos/o/same/releases/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v1.0.0"}`))
		default:
			http.Error(w, "nope", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client := Client{HTTP: srv.Client(), BaseURL: srv.URL}
	resolver := Resolver{
		ReadFile: func(string) ([]byte, error) { return []byte("v1.0.0"), nil },
	}
	checks := []config.Check{
		{Name: "newer", Repo: "o/newer", VersionFile: "/v"},
		{Name: "same", Repo: "o/same", VersionFile: "/v"},
		{Name: "missing", Repo: "o/missing", VersionFile: "/v"},
	}
	apps := Check(context.Background(), client, checks, resolver)
	if len(apps) != 3 {
		t.Fatalf("got %d apps", len(apps))
	}
	if apps[0].State != "new" || apps[1].State != "ok" || apps[2].State != "unknown" {
		t.Fatalf("states: %+v", apps)
	}
	if apps[0].ReleaseURL != "https://github.com/o/newer/releases/tag/v2.0.0" {
		t.Fatalf("release url: %+v", apps[0])
	}
	if !Available(apps) {
		t.Fatal("expected an update to be available")
	}
	if Available(apps[1:]) {
		t.Fatal("no update expected")
	}
}
