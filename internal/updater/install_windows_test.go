// SPDX-License-Identifier: MPL-2.0
//go:build windows

package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCanInstallExecutableRejectsPortableAndUnsigned(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "MicDrop.exe")
	if err := os.WriteFile(exe, []byte("not-a-signed-pe"), 0600); err != nil {
		t.Fatal(err)
	}
	if CanInstallExecutable(exe) {
		t.Fatal("portable directory without install markers must not report CanInstallExecutable")
	}
	if err := os.WriteFile(filepath.Join(dir, "unins000.exe"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "payload-manifest.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if !hasInstallMarkers(exe) {
		t.Fatal("expected install markers to be detected")
	}
	if CanInstallExecutable(exe) {
		t.Fatal("unsigned executable must not pass CanInstallExecutable")
	}
}

func TestDownloadAndVerifyInstallerEnforcesSizeAndSHA256(t *testing.T) {
	payload := []byte("fake-windows-installer-bytes-for-checksum-verification")
	sum := sha256.Sum256(payload)
	goodSHA := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	stateDir := t.TempDir()
	client := &Client{
		StateDir:       stateDir,
		allowLocalHTTP: true,
	}

	goodRel := Release{
		Version:     "0.2.0",
		PageURL:     ReleasePageBaseURL + "0.2.0",
		AssetName:   "MicDrop-0.2.0-windows-x64-setup.exe",
		AssetURL:    srv.URL + "/MicDrop-0.2.0-windows-x64-setup.exe",
		AssetBytes:  int64(len(payload)),
		AssetSHA256: goodSHA,
	}
	path, err := client.DownloadAndVerifyInstaller(context.Background(), goodRel, nil)
	if err != nil {
		t.Fatalf("DownloadAndVerifyInstaller valid: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("verified installer missing at %q: %v", path, err)
	}

	// Bad SHA-256 must fail and leave no file behind.
	badSHA := goodRel
	badSHA.AssetSHA256 = "0000000000000000000000000000000000000000000000000000000000000000"
	if _, err := client.DownloadAndVerifyInstaller(context.Background(), badSHA, nil); err == nil {
		t.Fatal("expected checksum mismatch error")
	}
	entries, _ := os.ReadDir(filepath.Join(stateDir, "updates"))
	if len(entries) != 0 {
		t.Fatalf("expected updates dir to be cleaned on checksum failure, got %d files", len(entries))
	}

	// Size mismatch must fail and leave no file behind.
	badSize := goodRel
	badSize.AssetBytes = int64(len(payload)) - 1
	if _, err := client.DownloadAndVerifyInstaller(context.Background(), badSize, nil); err == nil {
		t.Fatal("expected size mismatch error")
	}
	entries, _ = os.ReadDir(filepath.Join(stateDir, "updates"))
	if len(entries) != 0 {
		t.Fatalf("expected updates dir to be cleaned on size failure, got %d files", len(entries))
	}
}
