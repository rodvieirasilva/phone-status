package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rodvieirasilva/phone-status/internal/config"
)

func makeArchive(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("#!/bin/sh\necho new\n")
	if err := tw.WriteHeader(&tar.Header{Name: "phone-status", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeZip(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("bin/phone-status.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("exe")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractBinary(t *testing.T) {
	tarGz := makeArchive(t)
	got, err := extractBinary(tarGz, "phone-status_0.2.0_linux_amd64.tar.gz")
	if err != nil || !bytes.Contains(got, []byte("echo new")) {
		t.Fatalf("tar.gz: %q %v", got, err)
	}
	z := makeZip(t)
	got, err = extractBinary(z, "phone-status_0.2.0_windows_amd64.zip")
	if err != nil || string(got) != "exe" {
		t.Fatalf("zip: %q %v", got, err)
	}
	if _, err := extractBinary([]byte("garbage"), "x.tar.gz"); err == nil {
		t.Fatal("expected an error for a bad archive")
	}
	if _, err := extractBinary(tarGz, "x.zip"); err == nil {
		t.Fatal("expected an error for a bad zip")
	}
}

func TestChecksumFor(t *testing.T) {
	sums := "abc123  phone-status_0.2.0_linux_amd64.tar.gz\nDEF456 *phone-status_0.2.0_windows_amd64.zip\n"
	got, err := checksumFor(sums, "phone-status_0.2.0_windows_amd64.zip")
	if err != nil || got != "def456" {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := checksumFor(sums, "missing"); err == nil {
		t.Fatal("expected a missing checksum error")
	}
}

func TestPickAsset(t *testing.T) {
	rel := Release{Tag: "v0.2.0", Assets: []Asset{
		{Name: "phone-status_0.2.0_linux_amd64.tar.gz"},
		{Name: "phone-status_0.2.0_darwin_arm64.tar.gz"},
		{Name: "phone-status_0.2.0_checksums.txt"},
	}}
	a, err := pickAsset(rel, "darwin", "arm64")
	if err != nil || a.Name != "phone-status_0.2.0_darwin_arm64.tar.gz" {
		t.Fatalf("asset: %+v %v", a, err)
	}
	if _, err := pickAsset(rel, "windows", "amd64"); err == nil {
		t.Fatal("expected a missing asset error")
	}
	if _, err := pickChecksum(rel); err != nil {
		t.Fatal(err)
	}
	if _, err := pickChecksum(Release{}); err == nil {
		t.Fatal("expected a missing checksums error")
	}
}

func TestUpdateFlow(t *testing.T) {
	archive := makeArchive(t)
	sum := sha256.Sum256(archive)
	assetName := "phone-status_0.2.0_linux_amd64.tar.gz"
	sums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), assetName)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/releases/latest":
			fmt.Fprintf(w, `{"tag_name":"v0.2.0","assets":[
				{"name":%q,"browser_download_url":"%s/archive"},
				{"name":"phone-status_0.2.0_checksums.txt","browser_download_url":"%s/sums"}]}`,
				assetName, "http://"+r.Host, "http://"+r.Host)
		case "/archive":
			_, _ = w.Write(archive)
		case "/sums":
			_, _ = w.Write([]byte(sums))
		default:
			http.Error(w, "nope", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	exe := filepath.Join(dir, "phone-status")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := Updater{
		Repo: "o/r", BaseURL: srv.URL, HTTP: srv.Client(),
		GOOS: "linux", GOARCH: "amd64", Exe: exe,
	}

	dry, err := u.Update(context.Background(), "0.1.0", true, false)
	if err != nil || !dry.Available || dry.Updated || dry.Asset != assetName {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Fatal("dry run must not touch the binary")
	}

	res, err := u.Update(context.Background(), "0.1.0", false, false)
	if err != nil || !res.Updated {
		t.Fatalf("update: %+v %v", res, err)
	}
	if b, _ := os.ReadFile(exe); !bytes.Contains(b, []byte("echo new")) {
		t.Fatalf("binary not replaced: %q", b)
	}

	// Already current: no download, no error.
	res, err = u.Update(context.Background(), "0.2.0", false, false)
	if err != nil || res.Updated || res.Available {
		t.Fatalf("up-to-date: %+v %v", res, err)
	}
}

func TestUpdateChecksumMismatch(t *testing.T) {
	archive := makeArchive(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/releases/latest":
			fmt.Fprintf(w, `{"tag_name":"v0.2.0","assets":[
				{"name":"phone-status_0.2.0_linux_amd64.tar.gz","browser_download_url":"%s/archive"},
				{"name":"phone-status_0.2.0_checksums.txt","browser_download_url":"%s/sums"}]}`,
				"http://"+r.Host, "http://"+r.Host)
		case "/archive":
			_, _ = w.Write(archive)
		case "/sums":
			_, _ = w.Write([]byte("deadbeef  phone-status_0.2.0_linux_amd64.tar.gz\n"))
		}
	}))
	defer srv.Close()

	exe := filepath.Join(t.TempDir(), "phone-status")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	u := Updater{Repo: "o/r", BaseURL: srv.URL, HTTP: srv.Client(), GOOS: "linux", GOARCH: "amd64", Exe: exe}
	if _, err := u.Update(context.Background(), "0.1.0", false, false); err == nil {
		t.Fatal("expected a checksum mismatch")
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Fatal("binary must stay untouched on a checksum mismatch")
	}
}

func TestCheckAndLatestErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	u := Updater{Repo: "o/r", BaseURL: srv.URL, HTTP: srv.Client()}
	if _, err := u.Check(context.Background(), "0.1.0"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestNew(t *testing.T) {
	u := New("o/r", time.Second)
	if u.Repo != "o/r" || u.HTTP == nil || u.GOOS == "" || u.GOARCH == "" || u.BaseURL == "" {
		t.Fatalf("updater: %+v", u)
	}
	if u.Source != config.SourceGitHub {
		t.Fatalf("source = %q", u.Source)
	}
}

func TestLatestUnknownSource(t *testing.T) {
	u := Updater{Source: "gitlab", Repo: "o/r"}
	if _, err := u.Latest(context.Background()); err == nil {
		t.Fatal("unknown source must fail")
	}
}

func TestCheckSuccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v0.2.0"}`))
	}))
	defer srv.Close()
	u := Updater{Repo: "o/r", BaseURL: srv.URL, HTTP: srv.Client()}
	res, err := u.Check(context.Background(), "0.1.0")
	if err != nil || !res.Available || res.Latest != "v0.2.0" {
		t.Fatalf("check: %+v %v", res, err)
	}
}
