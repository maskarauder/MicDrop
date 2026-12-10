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
	"os/exec"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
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

func TestWindowsUpdaterStructLayouts(t *testing.T) {
	if unsafe.Sizeof(cryptProviderCert{}) != 16 || unsafe.Sizeof(rawCertContext{}) != 24 {
		t.Fatalf("unexpected Win64 Authenticode struct layouts: provCert=%d certCtx=%d",
			unsafe.Sizeof(cryptProviderCert{}), unsafe.Sizeof(rawCertContext{}))
	}
}

func TestLockFileReadOnlyBlocksWritesAllowsReadAndExec(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "sample.bin")
	if err := os.WriteFile(target, []byte("immutable-payload"), 0600); err != nil {
		t.Fatal(err)
	}
	h, err := lockFileReadOnly(target)
	if err != nil {
		t.Fatalf("lockFileReadOnly failed: %v", err)
	}
	// Concurrent write and delete must fail while locked read-only.
	if f, err := os.OpenFile(target, os.O_WRONLY, 0); err == nil {
		_ = f.Close()
		_ = windows.CloseHandle(h)
		t.Fatal("lockFileReadOnly permitted concurrent write open")
	}
	if err := os.Remove(target); err == nil {
		_ = windows.CloseHandle(h)
		t.Fatal("lockFileReadOnly permitted concurrent delete")
	}
	if raw, err := os.ReadFile(target); err != nil || string(raw) != "immutable-payload" {
		_ = windows.CloseHandle(h)
		t.Fatalf("lockFileReadOnly blocked concurrent read: %q err=%v", string(raw), err)
	}
	_ = windows.CloseHandle(h)

	// Verify lockFileReadOnly still permits CreateProcessW on a signed Windows executable.
	sysDir, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	cmdExe := filepath.Join(sysDir, "cmd.exe")
	cmdHandle, err := lockFileReadOnly(cmdExe)
	if err != nil {
		t.Fatalf("lockFileReadOnly(cmd.exe) failed: %v", err)
	}
	defer windows.CloseHandle(cmdHandle)
	if err := exec.Command(cmdExe, "/c", "exit", "0").Run(); err != nil {
		t.Fatalf("CreateProcessW failed while read-only lock held: %v", err)
	}
}
