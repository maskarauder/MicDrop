// SPDX-License-Identifier: MPL-2.0
//go:build windows

package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"debug/pe"
	"encoding/asn1"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/maskarauder/MicDrop/internal/version"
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

// TestVerifyAuthenticodeReturnsSignerSubject runs the success path of
// verifyAuthenticode, where the signer is read through the WTHelper calls and
// CRYPT_PROVIDER_CERT and CERT_CONTEXT are copied out of Windows memory. It
// uses a browser that Windows desktops and runner images already have. The
// subject must be the signer certificate's subject as read from the file's
// own PKCS #7 signature, and a modified copy of the file must be rejected.
func TestVerifyAuthenticodeReturnsSignerSubject(t *testing.T) {
	path := embeddedSignedExecutable(t)
	want, err := peSignerSubject(path)
	if err != nil {
		t.Fatalf("reading the signature of %s: %v", path, err)
	}
	got, err := verifyAuthenticode(path, false)
	if err != nil {
		t.Fatalf("verifyAuthenticode(%s): %v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("verifyAuthenticode(%s) returned a subject other than the signer's", path)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)/4] ^= 0xff // inside the hashed image, far from the signature at the end
	modified := filepath.Join(t.TempDir(), filepath.Base(path))
	if err := os.WriteFile(modified, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyAuthenticode(modified, false); err == nil {
		t.Fatal("verifyAuthenticode accepted a modified copy of a signed executable")
	}
}

// embeddedSignedExecutable returns a browser executable that carries its own
// Authenticode signature. Most system binaries are catalog-signed instead,
// which verifyAuthenticode does not handle.
func embeddedSignedExecutable(t *testing.T) string {
	t.Helper()
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		root := os.Getenv(env)
		if root == "" {
			continue
		}
		for _, rel := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
			path := filepath.Join(root, rel)
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				return path
			}
		}
	}
	t.Skip("no embedded-signed browser executable (Microsoft Edge or Google Chrome) found")
	return ""
}

// peSignerSubject returns the DER subject of the certificate that made the
// first SignerInfo of a PE file's embedded PKCS #7 signature, without using
// any Windows API.
func peSignerSubject(path string) ([]byte, error) {
	f, err := pe.Open(path)
	if err != nil {
		return nil, err
	}
	var dir pe.DataDirectory
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader64:
		dir = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_SECURITY]
	case *pe.OptionalHeader32:
		dir = oh.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_SECURITY]
	}
	_ = f.Close()
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	end := uint64(dir.VirtualAddress) + uint64(dir.Size)
	if dir.Size < 8 || end > uint64(len(raw)) {
		return nil, errors.New("no embedded signature")
	}
	win := raw[dir.VirtualAddress:end] // WIN_CERTIFICATE
	length := binary.LittleEndian.Uint32(win[0:4])
	if binary.LittleEndian.Uint16(win[6:8]) != 2 || length < 8 || uint64(length) > uint64(len(win)) {
		return nil, errors.New("signature is not a PKCS #7 WIN_CERTIFICATE")
	}
	var contentInfo struct {
		Type    asn1.ObjectIdentifier
		Content asn1.RawValue `asn1:"explicit,tag:0"`
	}
	if _, err := asn1.Unmarshal(win[8:length], &contentInfo); err != nil {
		return nil, err
	}
	var signedData struct {
		Version      int
		Digests      asn1.RawValue
		Content      asn1.RawValue
		Certificates asn1.RawValue   `asn1:"optional,tag:0"`
		CRLs         asn1.RawValue   `asn1:"optional,tag:1"`
		Signers      []asn1.RawValue `asn1:"set"`
	}
	if _, err := asn1.Unmarshal(contentInfo.Content.Bytes, &signedData); err != nil {
		return nil, err
	}
	if len(signedData.Signers) == 0 {
		return nil, errors.New("signature has no SignerInfo")
	}
	var signer struct {
		Version int
		ID      struct {
			Issuer asn1.RawValue
			Serial *big.Int
		}
	}
	if _, err := asn1.Unmarshal(signedData.Signers[0].FullBytes, &signer); err != nil {
		return nil, err
	}
	for rest := signedData.Certificates.Bytes; len(rest) > 0; {
		var item asn1.RawValue
		if rest, err = asn1.Unmarshal(rest, &item); err != nil {
			return nil, err
		}
		cert, err := x509.ParseCertificate(item.FullBytes)
		if err != nil {
			continue
		}
		if bytes.Equal(cert.RawIssuer, signer.ID.Issuer.FullBytes) && cert.SerialNumber.Cmp(signer.ID.Serial) == 0 {
			return cert.RawSubject, nil
		}
	}
	return nil, errors.New("signer certificate is not in the signature")
}

// Setup makes MicDrop exit before it replaces it, so a caller that is still
// there when setup ends was not updated and has to hear of it.
func TestSetupEndedReportsACopyThatWasNotUpdated(t *testing.T) {
	for _, tc := range []struct {
		name, exit, want string
	}{
		{"closed in the wizard", "2", "setup was closed before it installed MicDrop 0.9.9"},
		{"finished without closing this copy", "0", "this copy is still running"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setup := exec.Command("cmd", "/c", "exit", tc.exit)
			if err := setup.Start(); err != nil {
				t.Fatal(err)
			}
			if err := setupEnded(context.Background(), "0.9.9", setup.Wait); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("setupEnded = %v, want an error saying %q", err, tc.want)
			}
		})
	}
}

// Exit while setup is still open: nothing failed, and nobody waits for setup.
func TestSetupEndedStopsWaitingWhenMicDropExits(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	open := make(chan struct{})
	defer close(open)
	ended := make(chan error, 1)
	go func() {
		ended <- setupEnded(ctx, "0.9.9", func() error {
			<-open
			return nil
		})
	}()
	cancel()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("setupEnded = %v, want the cancellation", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("setupEnded kept waiting for setup")
	}
}

func TestVerifyLockedFileDigestAndHandleBoundAuthenticode(t *testing.T) {
	// Verify post-lock digest check catches size and content tampering.
	dir := t.TempDir()
	target := filepath.Join(dir, "installer.exe")
	payload := []byte("verified-installer-payload-bytes")
	if err := os.WriteFile(target, payload, 0600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	goodSHA := hex.EncodeToString(sum[:])

	h, err := lockFileReadOnly(target)
	if err != nil {
		t.Fatalf("lockFileReadOnly: %v", err)
	}
	defer windows.CloseHandle(h)

	if err := verifyLockedFileDigest(h, int64(len(payload)), goodSHA); err != nil {
		t.Fatalf("verifyLockedFileDigest valid: %v", err)
	}
	if err := verifyLockedFileDigest(h, int64(len(payload))-1, goodSHA); err == nil {
		t.Fatal("verifyLockedFileDigest accepted oversized file")
	}
	if err := verifyLockedFileDigest(h, int64(len(payload))+1, goodSHA); err == nil {
		t.Fatal("verifyLockedFileDigest accepted undersized file")
	}
	badSHA := strings.Repeat("0", 64)
	if err := verifyLockedFileDigest(h, int64(len(payload)), badSHA); err == nil {
		t.Fatal("verifyLockedFileDigest accepted mismatched SHA-256")
	}

	// lockFileReadOnly must reject directories even when opened with FILE_FLAG_OPEN_REPARSE_POINT.
	if dh, err := lockFileReadOnly(dir); err == nil {
		_ = windows.CloseHandle(dh)
		t.Fatal("lockFileReadOnly accepted a directory")
	}

	// Handle-bound WinVerifyTrustEx must verify an embedded-signed executable
	// through the already-locked handle.
	signed := embeddedSignedExecutable(t)
	want, err := peSignerSubject(signed)
	if err != nil {
		t.Fatalf("peSignerSubject(%s): %v", signed, err)
	}
	signedHandle, err := lockFileReadOnly(signed)
	if err != nil {
		t.Fatalf("lockFileReadOnly(%s): %v", signed, err)
	}
	defer windows.CloseHandle(signedHandle)

	raw, err := os.ReadFile(signed)
	if err != nil {
		t.Fatal(err)
	}
	signedSum := sha256.Sum256(raw)
	if err := verifyLockedFileDigest(signedHandle, int64(len(raw)), hex.EncodeToString(signedSum[:])); err != nil {
		t.Fatalf("verifyLockedFileDigest(%s): %v", signed, err)
	}
	got, err := verifyAuthenticodeHandle(signed, signedHandle, false)
	if err != nil {
		t.Fatalf("verifyAuthenticodeHandle(%s): %v", signed, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("verifyAuthenticodeHandle(%s) returned unexpected signer subject", signed)
	}
}

func TestDownloadAndVerifyInstallerRejectsReparsePointStateDir(t *testing.T) {
	root := t.TempDir()
	realDir := filepath.Join(root, "real")
	if err := os.MkdirAll(realDir, 0700); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(root, "state-junction")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, realDir).CombinedOutput(); err != nil {
		t.Skipf("could not create junction for reparse test: %v (%s)", err, string(out))
	}
	client := &Client{StateDir: junction, allowLocalHTTP: true}
	rel := Release{
		Version:     "0.2.0",
		PageURL:     ReleasePageBaseURL + "0.2.0",
		AssetName:   "MicDrop-0.2.0-windows-x64-setup.exe",
		AssetURL:    "http://127.0.0.1:1/MicDrop-0.2.0-windows-x64-setup.exe",
		AssetBytes:  16,
		AssetSHA256: strings.Repeat("a", 64),
	}
	if _, err := client.DownloadAndVerifyInstaller(context.Background(), rel, nil); err == nil || !strings.Contains(err.Error(), "reparse") {
		t.Fatalf("expected reparse-point rejection for StateDir junction, got %v", err)
	}
}

func TestDownloadAndInstallRejectsDowngradeWithDefaultVersion(t *testing.T) {
	client := &Client{StateDir: t.TempDir()}
	for _, ver := range []string{"0.0.1", version.Current().Version, "not-a-version"} {
		err := client.DownloadAndInstall(context.Background(), Release{Version: ver}, nil, nil)
		if err == nil || !strings.Contains(err.Error(), "not newer") {
			t.Fatalf("DownloadAndInstall(%q) with empty CurrentVersion = %v, want downgrade rejection", ver, err)
		}
	}
}
