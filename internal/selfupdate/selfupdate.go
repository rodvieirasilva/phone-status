// Package selfupdate replaces the running phone-status binary with the
// latest GitHub release after verifying its SHA-256 checksum.
package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/config"
	"github.com/rodvieirasilva/phone-status/internal/updates"
)

const binaryName = "phone-status"

// Asset is one release asset.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

// Release is a GitHub release with assets.
type Release struct {
	Tag    string  `json:"tag_name"`
	URL    string  `json:"html_url"`
	Assets []Asset `json:"assets"`
}

// Updater checks and applies self updates.
type Updater struct {
	Source    string
	Repo      string
	BaseURL   string
	HTTP      *http.Client
	GOOS      string
	GOARCH    string
	Exe       string
	Token     string
	UserAgent string
}

// New returns an Updater for repo using the GitHub release source.
func New(repo string, timeout time.Duration) Updater {
	return Updater{
		Source:    config.SourceGitHub,
		Repo:      repo,
		BaseURL:   "https://api.github.com",
		HTTP:      &http.Client{Timeout: timeout},
		GOOS:      runtime.GOOS,
		GOARCH:    runtime.GOARCH,
		UserAgent: "phone-status",
	}
}

// Result describes a check or update operation.
type Result struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	Available bool   `json:"available"`
	Updated   bool   `json:"updated"`
	Asset     string `json:"asset,omitempty"`
}

// Latest fetches the latest release.
func (u Updater) Latest(ctx context.Context) (Release, error) {
	switch u.Source {
	case "", config.SourceGitHub:
	default:
		return Release{}, fmt.Errorf("unknown update source %q", u.Source)
	}
	base := u.BaseURL
	if base == "" {
		base = "https://api.github.com"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		strings.TrimRight(base, "/")+"/repos/"+u.Repo+"/releases/latest", nil)
	if err != nil {
		return Release{}, err
	}
	ua := u.UserAgent
	if ua == "" {
		ua = "phone-status"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/vnd.github+json")
	if u.Token != "" {
		req.Header.Set("Authorization", "Bearer "+u.Token)
	}
	client := u.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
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

func (u Updater) goos() string {
	if u.GOOS != "" {
		return u.GOOS
	}
	return runtime.GOOS
}

func (u Updater) goarch() string {
	if u.GOARCH != "" {
		return u.GOARCH
	}
	return runtime.GOARCH
}

func (u Updater) exe() (string, error) {
	if u.Exe != "" {
		return u.Exe, nil
	}
	return os.Executable()
}

func pickAsset(r Release, goos, goarch string) (Asset, error) {
	suffix := "_" + goos + "_" + goarch
	for _, a := range r.Assets {
		if strings.Contains(a.Name, suffix) &&
			(strings.HasSuffix(a.Name, ".tar.gz") || strings.HasSuffix(a.Name, ".zip")) {
			return a, nil
		}
	}
	return Asset{}, fmt.Errorf("no release asset for %s/%s in %s", goos, goarch, r.Tag)
}

func pickChecksum(r Release) (Asset, error) {
	for _, a := range r.Assets {
		if strings.HasSuffix(a.Name, "_checksums.txt") {
			return a, nil
		}
	}
	return Asset{}, fmt.Errorf("no checksums file in release %s", r.Tag)
}

// Check reports whether a newer release is available.
func (u Updater) Check(ctx context.Context, current string) (Result, error) {
	rel, err := u.Latest(ctx)
	if err != nil {
		return Result{}, err
	}
	return Result{Current: current, Latest: rel.Tag, Available: updates.Newer(current, rel.Tag)}, nil
}

// Update downloads, verifies and installs the latest release. With dryRun it
// stops after resolving the asset; with force it reinstalls even when the
// version is not newer.
func (u Updater) Update(ctx context.Context, current string, dryRun, force bool) (Result, error) {
	rel, err := u.Latest(ctx)
	if err != nil {
		return Result{}, err
	}
	res := Result{Current: current, Latest: rel.Tag, Available: updates.Newer(current, rel.Tag)}
	if !res.Available && !force {
		return res, nil
	}
	asset, err := pickAsset(rel, u.goos(), u.goarch())
	if err != nil {
		return res, err
	}
	res.Asset = asset.Name
	if dryRun {
		return res, nil
	}
	sumAsset, err := pickChecksum(rel)
	if err != nil {
		return res, err
	}
	archive, err := u.download(ctx, asset.URL, 64<<20)
	if err != nil {
		return res, err
	}
	sums, err := u.download(ctx, sumAsset.URL, 1<<20)
	if err != nil {
		return res, err
	}
	want, err := checksumFor(string(sums), asset.Name)
	if err != nil {
		return res, err
	}
	got := sha256.Sum256(archive)
	if hex.EncodeToString(got[:]) != want {
		return res, errors.New("checksum mismatch, not updating")
	}
	bin, err := extractBinary(archive, asset.Name)
	if err != nil {
		return res, err
	}
	exe, err := u.exe()
	if err != nil {
		return res, err
	}
	if err := replaceBinary(exe, bin, u.goos()); err != nil {
		return res, err
	}
	res.Updated = true
	return res, nil
}

func (u Updater) download(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "phone-status")
	if u.Token != "" {
		req.Header.Set("Authorization", "Bearer "+u.Token)
	}
	client := u.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func checksumFor(sums, assetName string) (string, error) {
	for _, line := range strings.Split(sums, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == assetName {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("no checksum for %s", assetName)
}

func extractBinary(archive []byte, assetName string) ([]byte, error) {
	if strings.HasSuffix(assetName, ".zip") {
		return extractZip(archive)
	}
	return extractTarGz(archive)
}

func extractTarGz(archive []byte) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag == tar.TypeReg && isBinaryName(hdr.Name) {
			return io.ReadAll(tr)
		}
	}
	return nil, errors.New("binary not found in archive")
}

func extractZip(archive []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if isBinaryName(f.Name) {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(rc)
		}
	}
	return nil, errors.New("binary not found in archive")
}

func isBinaryName(name string) bool {
	base := filepath.Base(name)
	return base == binaryName || base == binaryName+".exe"
}

func replaceBinary(exe string, data []byte, goos string) error {
	dir := filepath.Dir(exe)
	tmp, err := os.CreateTemp(dir, ".phone-status-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(name, 0o755); err != nil {
		return err
	}
	if err := os.Rename(name, exe); err != nil {
		if goos == "windows" {
			_ = os.Remove(exe)
			return os.Rename(name, exe)
		}
		return err
	}
	return nil
}
