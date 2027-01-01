// SPDX-License-Identifier: MPL-2.0

package updater

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type failingRoundTripper struct{ err error }

func (f failingRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, f.err
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.1.0", "0.1.0", 0},
		{"0.1.0", "0.1.1", -1},
		{"0.1.1", "0.1.0", 1},
		{"0.1.9", "0.1.10", -1},
		{"0.1.1-beta.4", "0.1.1", -1},
		{"0.1.1-alpha.2", "0.1.1-beta.1", -1},
		{"0.1.1-beta.1", "0.1.1-rc.1", -1},
		{"0.1.1-rc.1", "0.1.1-rc.2", -1},
		{"0.9.9", "1.0.0", -1},
	}
	for _, tc := range cases {
		got, err := CompareVersions(tc.a, tc.b)
		if err != nil {
			t.Fatalf("CompareVersions(%q, %q) unexpected error: %v", tc.a, tc.b, err)
		}
		if got != tc.want {
			t.Fatalf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
	for _, bad := range []string{"", "v0.1.0", "0.1", "0.1.0-dev", "0.1.0+meta", "70000.0.0"} {
		if _, err := CompareVersions(bad, "0.1.0"); err == nil {
			t.Fatalf("CompareVersions(%q, 0.1.0) should fail", bad)
		}
	}
}

func TestParseManifestValidation(t *testing.T) {
	validSHA := strings.Repeat("a", 64)
	validJSON := `{"schema":1,"version":"0.1.2","android_version_code":10,"assets":[{"name":"MicDrop-0.1.2-windows-x64-setup.exe","bytes":1024,"sha256":"` + validSHA + `"}]}`
	m, err := ParseManifest(strings.NewReader(validJSON))
	if err != nil {
		t.Fatalf("ParseManifest valid: %v", err)
	}
	if m.Version != "0.1.2" || len(m.Assets) != 1 {
		t.Fatalf("unexpected manifest: %+v", m)
	}

	badPayloads := []string{
		`{"schema":2,"version":"0.1.2","assets":[]}`,
		`{"schema":1,"version":"0.1.2-rc.1","assets":[]}`,
		`{"schema":1,"version":"0.1.2","assets":[{"name":"../evil.exe","bytes":10,"sha256":"` + validSHA + `"}]}`,
		`{"schema":1,"version":"0.1.2","assets":[{"name":"MicDrop-0.1.2.exe","bytes":0,"sha256":"` + validSHA + `"}]}`,
		`{"schema":1,"version":"0.1.2","assets":[{"name":"MicDrop-0.1.2.exe","bytes":10,"sha256":"not-hex"}]}`,
		validJSON + ` {"extra":true}`,
		strings.Repeat(" ", MaxManifestBytes+10),
	}
	for i, payload := range badPayloads {
		if _, err := ParseManifest(strings.NewReader(payload)); err == nil {
			t.Fatalf("case %d: expected manifest validation error", i)
		}
	}
}

func TestCheckFindsUpdateThrottlesAutoAndAllowsManual(t *testing.T) {
	validSHA := strings.Repeat("b", 64)
	var hits atomic.Int32
	manifest := Manifest{
		Schema:  1,
		Version: "0.2.0",
		Assets: []Asset{
			{Name: "MicDrop-0.2.0-windows-x64-setup.exe", Bytes: 2048, SHA256: validSHA},
			{Name: "MicDrop-0.2.0-macos-arm64-app.zip", Bytes: 4096, SHA256: validSHA},
			{Name: "MicDrop-0.2.0-linux-x64-host.tar.gz", Bytes: 3072, SHA256: validSHA},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("User-Agent") != "MicDrop" {
			t.Errorf("unexpected User-Agent: %q", r.Header.Get("User-Agent"))
		}
		if len(r.Cookies()) != 0 {
			t.Errorf("update check must not send cookies")
		}
		_ = json.NewEncoder(w).Encode(manifest)
	}))
	defer srv.Close()

	now := time.Unix(1_800_000_000, 0)
	client := &Client{
		ManifestURL:     srv.URL + "/release-manifest.json",
		ReleasePageBase: ReleasePageBaseURL,
		DownloadBase:    srv.URL + "/download/v",
		CurrentVersion:  "0.1.1",
		GOOS:            "windows",
		GOARCH:          "amd64",
		StateDir:        t.TempDir(),
		Now:             func() time.Time { return now },
		allowLocalHTTP:  true,
	}

	rel, err := client.Check(context.Background(), false)
	if err != nil {
		t.Fatalf("auto Check failed: %v", err)
	}
	if rel == nil || rel.Version != "0.2.0" || rel.AssetName != "MicDrop-0.2.0-windows-x64-setup.exe" || rel.AssetSHA256 != validSHA {
		t.Fatalf("unexpected release: %+v", rel)
	}
	if err := ValidateReleaseURL(rel.PageURL); err != nil {
		t.Fatalf("invalid page URL %q: %v", rel.PageURL, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected 1 HTTP hit, got %d", hits.Load())
	}

	// Second automatic check within 24 hours must not hit the network.
	now = now.Add(2 * time.Hour)
	rel2, err := client.Check(context.Background(), false)
	if err != ErrCheckSkipped || rel2 != nil {
		t.Fatalf("expected throttled auto check, got rel=%+v err=%v", rel2, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("throttled auto check still hit network (%d hits)", hits.Load())
	}

	// Manual check always bypasses the 24-hour throttle.
	rel3, err := client.Check(context.Background(), true)
	if err != nil || rel3 == nil || rel3.Version != "0.2.0" {
		t.Fatalf("manual check failed: rel=%+v err=%v", rel3, err)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 HTTP hits after manual check, got %d", hits.Load())
	}

	// After 24 hours, automatic check runs again and reports up-to-date when current matches.
	client.CurrentVersion = "0.2.0"
	now = now.Add(AutoCheckInterval + time.Minute)
	rel4, err := client.Check(context.Background(), false)
	if err != nil || rel4 != nil {
		t.Fatalf("expected up-to-date result, got rel=%+v err=%v", rel4, err)
	}
	if hits.Load() != 3 {
		t.Fatalf("expected 3 HTTP hits after interval elapsed, got %d", hits.Load())
	}
}

func TestAutomaticChecksStayADayApartWithoutSavedState(t *testing.T) {
	var hits atomic.Int32
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if fail.Load() {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(Manifest{Schema: 1, Version: "0.1.1", Assets: []Asset{}})
	}))
	defer srv.Close()

	now := time.Unix(1_800_000_000, 0)
	newClient := func(stateDir string) *Client {
		return &Client{
			ManifestURL:    srv.URL + "/release-manifest.json",
			CurrentVersion: "0.1.1",
			StateDir:       stateDir,
			Now:            func() time.Time { return now },
			allowLocalHTTP: true,
		}
	}
	auto := func(c *Client) error {
		_, err := c.Check(context.Background(), false)
		return err
	}

	// A failed check saves no state; a host that keeps asking still waits a day.
	fail.Store(true)
	failing := newClient(t.TempDir())
	if err := auto(failing); err == nil {
		t.Fatal("expected the first automatic check to fail")
	}
	now = now.Add(time.Hour)
	if err := auto(failing); err != ErrCheckSkipped || hits.Load() != 1 {
		t.Fatalf("automatic check an hour after a failure: err=%v, %d requests", err, hits.Load())
	}
	if _, err := failing.Check(context.Background(), true); err == nil || hits.Load() != 2 {
		t.Fatalf("manual check after a failure: err=%v, %d requests", err, hits.Load())
	}
	now = now.Add(AutoCheckInterval - time.Hour)
	if err := auto(failing); err == nil || hits.Load() != 3 {
		t.Fatalf("automatic check a day after a failure: err=%v, %d requests", err, hits.Load())
	}

	// The same holds when the state cannot be saved at all.
	fail.Store(false)
	hits.Store(0)
	stateless := newClient("")
	if err := auto(stateless); err != nil || hits.Load() != 1 {
		t.Fatalf("first automatic check: err=%v, %d requests", err, hits.Load())
	}
	now = now.Add(AutoCheckInterval - time.Minute)
	if err := auto(stateless); err != ErrCheckSkipped || hits.Load() != 1 {
		t.Fatalf("automatic check before a day has passed: err=%v, %d requests", err, hits.Load())
	}
	now = now.Add(time.Minute)
	if err := auto(stateless); err != nil || hits.Load() != 2 {
		t.Fatalf("automatic check after a day: err=%v, %d requests", err, hits.Load())
	}
}

func TestValidateFetchURLAndRedirectAllowlist(t *testing.T) {
	c := NewClient(t.TempDir())
	for _, good := range []string{
		DefaultManifestURL,
		"https://objects.githubusercontent.com/github-production-release-asset/123",
		"https://release-assets.githubusercontent.com/asset.exe",
	} {
		if err := c.validateFetchURL(good); err != nil {
			t.Fatalf("expected allowed URL %q, got %v", good, err)
		}
	}
	for _, bad := range []string{
		"http://github.com/maskarauder/MicDrop/releases/latest/download/release-manifest.json",
		"https://evil.example.com/release-manifest.json",
		"https://github.com:8443/maskarauder/MicDrop/releases/latest/download/release-manifest.json",
		"https://attacker@github.com/maskarauder/MicDrop/releases/latest/download/release-manifest.json",
		"https://github.com/other/repo/releases/latest/download/release-manifest.json",
		"https://github.com/maskarauder/MicDrop/releases/../other/evil.json",
		"file:///etc/passwd",
	} {
		if err := c.validateFetchURL(bad); err == nil {
			t.Fatalf("expected rejected URL %q", bad)
		}
	}

	// Redirect to an untrusted host must fail closed.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example.com/manifest.json", http.StatusFound)
	}))
	defer srv.Close()
	c.ManifestURL = srv.URL + "/manifest.json"
	c.allowLocalHTTP = true
	if _, err := c.Check(context.Background(), true); err == nil {
		t.Fatal("expected redirect to untrusted host to fail")
	}
}

func TestCheckReportsRefusedRedirect(t *testing.T) {
	newClient := func(manifestURL string) *Client {
		c := NewClient(t.TempDir())
		c.ManifestURL = manifestURL
		c.allowLocalHTTP = true
		return c
	}

	offsite := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example.com/manifest.json", http.StatusFound)
	}))
	defer offsite.Close()
	_, err := newClient(offsite.URL+"/manifest.json").Check(context.Background(), true)
	if err == nil || err.Error() != `redirect refused: update host "evil.example.com" is not allowed` {
		t.Fatalf("redirect to an untrusted host: got %v", err)
	}

	loop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, r.URL.Path, http.StatusFound)
	}))
	defer loop.Close()
	_, err = newClient(loop.URL+"/manifest.json").Check(context.Background(), true)
	if err == nil || err.Error() != "redirect refused: too many redirects while fetching update" {
		t.Fatalf("redirect loop: got %v", err)
	}

	// Use a failing transport instead of closing an httptest.Server so Linux
	// ephemeral-port reuse cannot hand the port to another listener between Close and Check.
	gone := newClient(DefaultManifestURL)
	gone.HTTPClient = &http.Client{Transport: failingRoundTripper{err: errors.New("connection refused")}}
	_, err = gone.Check(context.Background(), true)
	if err == nil || err.Error() != "could not reach GitHub to check for updates" {
		t.Fatalf("unreachable server: got %v", err)
	}
}

func TestValidateReleaseURLHardening(t *testing.T) {
	if err := ValidateReleaseURL("https://github.com/maskarauder/MicDrop/releases/tag/v0.2.0"); err != nil {
		t.Fatalf("expected valid release URL to pass: %v", err)
	}
	for _, bad := range []string{
		"http://github.com/maskarauder/MicDrop/releases/tag/v0.2.0",
		"https://user@github.com/maskarauder/MicDrop/releases/tag/v0.2.0",
		"https://github.com:443/maskarauder/MicDrop/releases/tag/v0.2.0",
		"https://github.com/maskarauder/MicDrop/releases/tag/v0.2.0?q=1",
		"https://github.com/maskarauder/MicDrop/releases/tag/v0.2.0#frag",
		"https://github.com/maskarauder/MicDrop/releases/tag/v0.2.0-beta.1",
		"https://github.com/maskarauder/MicDrop/releases/../../../evil/repo",
		"https://github.com/maskarauder/MicDrop/releases/tag/v0.2.0%2f..%2fevil",
		"https://github.com/other/repo/releases/tag/v0.2.0",
	} {
		if err := ValidateReleaseURL(bad); err == nil {
			t.Fatalf("expected ValidateReleaseURL(%q) to fail", bad)
		}
	}
}

func TestCancelledOrInvalidAutoCheckPreservesCancellationAndDoesNotBurnThrottle(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			select {
			case started <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
				return
			case <-release:
			}
		}
		_ = json.NewEncoder(w).Encode(Manifest{Schema: 1, Version: "0.2.0", Assets: []Asset{}})
	}))
	defer func() {
		close(release)
		srv.Close()
	}()

	now := time.Unix(1_800_000_000, 0)
	client := &Client{
		ManifestURL:    srv.URL + "/release-manifest.json",
		CurrentVersion: "0.1.0",
		StateDir:       t.TempDir(),
		Now:            func() time.Time { return now },
		allowLocalHTTP: true,
	}

	// 1. Pre-cancelled context must return context.Canceled and leave auto-check throttle untouched.
	preCtx, preCancel := context.WithCancel(context.Background())
	preCancel()
	if _, err := client.Check(preCtx, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled Check err = %v, want context.Canceled", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("pre-cancelled Check made %d HTTP requests, want 0", hits.Load())
	}

	// 2. Invalid ManifestURL must not burn the 24h auto-check throttle.
	badClient := &Client{
		ManifestURL:    "http://evil.example.com/release-manifest.json",
		CurrentVersion: "0.1.0",
		StateDir:       t.TempDir(),
		Now:            func() time.Time { return now },
	}
	if _, err := badClient.Check(context.Background(), false); err == nil {
		t.Fatal("expected invalid URL error")
	}
	badClient.ManifestURL = srv.URL + "/release-manifest.json"
	badClient.allowLocalHTTP = true

	// 3. In-flight cancellation (e.g. toggling automatic checks off then back on) must return
	// context.Canceled and allow an immediate re-check without hitting ErrCheckSkipped.
	flightCtx, flightCancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := client.Check(flightCtx, false)
		errCh <- err
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("first automatic check did not reach server")
	}
	flightCancel()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("in-flight cancelled Check err = %v, want context.Canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled Check did not return")
	}

	rel, err := client.Check(context.Background(), false)
	if err != nil || rel == nil || rel.Version != "0.2.0" {
		t.Fatalf("re-enabled automatic Check after cancel = (%+v, %v), want 0.2.0", rel, err)
	}

	// Confirm the previously invalid-URL client was also not locked out for 24h.
	rel2, err := badClient.Check(context.Background(), false)
	if err != nil || rel2 == nil || rel2.Version != "0.2.0" {
		t.Fatalf("automatic Check after invalid URL = (%+v, %v), want 0.2.0", rel2, err)
	}
}

type cancelAfterBody struct {
	body   string
	cancel context.CancelFunc
}

func (c cancelAfterBody) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(&cancelOnEOF{r: strings.NewReader(c.body), cancel: c.cancel}),
		Header:     make(http.Header),
	}, nil
}

type cancelOnEOF struct {
	r      *strings.Reader
	cancel context.CancelFunc
}

func (c *cancelOnEOF) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if err == io.EOF {
		c.cancel()
	}
	return n, err
}

type staticManifest struct{ body string }

func (s staticManifest) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(s.body)),
		Header:     make(http.Header),
	}, nil
}

// Opt-out can land after the manifest has already been read. That unused
// answer must not start the 24-hour automatic-check interval.
func TestCancelledAutoCheckAfterSuccessfulFetchDoesNotBurnThrottle(t *testing.T) {
	manifest, err := json.Marshal(Manifest{Schema: 1, Version: "0.2.0", Assets: []Asset{}})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	ctx, cancel := context.WithCancel(context.Background())
	client := &Client{
		ManifestURL:    DefaultManifestURL,
		CurrentVersion: "0.1.0",
		StateDir:       t.TempDir(),
		Now:            func() time.Time { return now },
		HTTPClient:     &http.Client{Transport: cancelAfterBody{body: string(manifest), cancel: cancel}},
	}

	if _, err := client.Check(ctx, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled automatic Check after a completed fetch = %v, want context.Canceled", err)
	}

	client.HTTPClient = &http.Client{Transport: staticManifest{body: string(manifest)}}
	rel, err := client.Check(context.Background(), false)
	if err != nil || rel == nil || rel.Version != "0.2.0" {
		t.Fatalf("re-enabled automatic Check after a cancelled success = (%+v, %v), want 0.2.0", rel, err)
	}
}
