// SPDX-License-Identifier: MPL-2.0
//go:build windows

package updater

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"github.com/maskarauder/MicDrop/internal/i18n"
	"github.com/maskarauder/MicDrop/internal/version"
	"golang.org/x/sys/windows"
)

var (
	ntdllDLL                     = windows.NewLazySystemDLL("ntdll.dll")
	rtlMoveMemory                = ntdllDLL.NewProc("RtlMoveMemory")
	wintrustDLL                  = windows.NewLazySystemDLL("wintrust.dll")
	wtHelperProvDataFromState    = wintrustDLL.NewProc("WTHelperProvDataFromStateData")
	wtHelperGetProvSigner        = wintrustDLL.NewProc("WTHelperGetProvSignerFromChain")
	wtHelperGetProvCertFromChain = wintrustDLL.NewProc("WTHelperGetProvCertFromChain")

	// WINTRUST_ACTION_GENERIC_VERIFY_V2 ({00AAC56B-CD44-11d0-8CC2-00C04FC295EE}).
	winTrustActionGenericVerifyV2 = windows.GUID{
		Data1: 0x00aac56b,
		Data2: 0xcd44,
		Data3: 0x11d0,
		Data4: [8]byte{0x8c, 0xc2, 0x00, 0xc0, 0x4f, 0xc2, 0x95, 0xee},
	}
)

// cryptProviderCert matches the leading fields of Win32 CRYPT_PROVIDER_CERT.
type cryptProviderCert struct {
	cbStruct uint32
	certPtr  uintptr
}

// rawCertContext matches the leading fields of Win32 CERT_CONTEXT using raw
// addresses so copying foreign Win32 memory never introduces C pointers into
// Go pointer-typed struct fields.
type rawCertContext struct {
	encodingType uint32
	encodedCert  uintptr
	length       uint32
}

// CanInstall reports whether this Windows executable is a signed per-user
// installation that supports one-click verified in-app installer upgrades.
// Portable ZIP copies and unsigned local/PR builds fall back to opening the
// GitHub Release page in the browser.
func CanInstall() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return CanInstallExecutable(exe)
}

// CanInstallExecutable inspects exePath for Inno Setup installation markers
// (unins000.exe and payload-manifest.json) and a locally verified Authenticode
// signature. Offline verification avoids unsolicited CRL/OCSP network requests
// on startup (including when automatic update checks are disabled); full online
// revocation verification runs before executing any downloaded installer.
func CanInstallExecutable(exePath string) bool {
	if !hasInstallMarkers(exePath) {
		return false
	}
	subject, err := verifyAuthenticode(exePath, false)
	return err == nil && len(subject) > 0
}

func hasInstallMarkers(exePath string) bool {
	abs, err := filepath.Abs(exePath)
	if err != nil {
		return false
	}
	dir := filepath.Dir(abs)
	for _, marker := range []string{"unins000.exe", "payload-manifest.json"} {
		info, err := os.Lstat(filepath.Join(dir, marker))
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func hasCodeSigningEKU(cert *x509.Certificate) bool {
	for _, eku := range cert.ExtKeyUsage {
		if eku == x509.ExtKeyUsageCodeSigning {
			return true
		}
	}
	return false
}

// verifyAuthenticode validates path's Windows Authenticode signature chain via
// WinVerifyTrustEx and returns the verified leaf code-signing certificate's
// DER-encoded Subject Distinguished Name. When checkRevocation is true, whole-chain
// online revocation checks are enforced; when false, verification stays offline.
func verifyAuthenticode(path string, checkRevocation bool) ([]byte, error) {
	return verifyAuthenticodeHandle(path, 0, checkRevocation)
}

// verifyAuthenticodeHandle binds WinVerifyTrustEx to an already-opened handle
// when handle is non-zero, avoiding path-reopen TOCTOU races.
func verifyAuthenticodeHandle(path string, handle windows.Handle, checkRevocation bool) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if handle != 0 && handle != windows.InvalidHandle {
		if _, err := windows.Seek(handle, 0, io.SeekStart); err != nil {
			return nil, fmt.Errorf("could not rewind installer handle: %w", err)
		}
	}
	pathPtr, err := windows.UTF16PtrFromString(abs)
	if err != nil {
		return nil, err
	}
	fileInfo := windows.WinTrustFileInfo{
		Size:     uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})),
		FilePath: pathPtr,
		File:     handle,
	}
	actionID := winTrustActionGenericVerifyV2
	revocationChecks := uint32(windows.WTD_REVOKE_NONE)
	provFlags := uint32(windows.WTD_CACHE_ONLY_URL_RETRIEVAL)
	if checkRevocation {
		revocationChecks = windows.WTD_REVOKE_WHOLECHAIN
		provFlags = windows.WTD_REVOCATION_CHECK_CHAIN_EXCLUDE_ROOT
	}
	data := windows.WinTrustData{
		Size:                            uint32(unsafe.Sizeof(windows.WinTrustData{})),
		UIChoice:                        windows.WTD_UI_NONE,
		RevocationChecks:                revocationChecks,
		UnionChoice:                     windows.WTD_CHOICE_FILE,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&fileInfo),
		StateAction:                     windows.WTD_STATEACTION_VERIFY,
		ProvFlags:                       provFlags,
	}
	verifyErr := windows.WinVerifyTrustEx(windows.InvalidHWND, &actionID, &data)
	defer func() {
		if data.StateData != 0 {
			data.StateAction = windows.WTD_STATEACTION_CLOSE
			_ = windows.WinVerifyTrustEx(windows.InvalidHWND, &actionID, &data)
		}
		runtime.KeepAlive(pathPtr)
		runtime.KeepAlive(&fileInfo)
	}()
	if verifyErr != nil {
		return nil, fmt.Errorf("Authenticode verification failed: %w", verifyErr)
	}
	if data.StateData == 0 {
		return nil, errors.New("Windows trust state handle unavailable")
	}

	provData, _, _ := wtHelperProvDataFromState.Call(uintptr(data.StateData))
	if provData == 0 {
		return nil, errors.New("Authenticode provider data unavailable")
	}
	signer, _, _ := wtHelperGetProvSigner.Call(provData, 0, 0, 0)
	if signer == 0 {
		return nil, errors.New("Authenticode signer information unavailable")
	}
	provCertPtr, _, _ := wtHelperGetProvCertFromChain.Call(signer, 0)
	if provCertPtr == 0 {
		return nil, errors.New("Authenticode leaf certificate unavailable")
	}
	var provCert cryptProviderCert
	rtlMoveMemory.Call(uintptr(unsafe.Pointer(&provCert)), provCertPtr, unsafe.Sizeof(provCert))
	if provCert.cbStruct < uint32(unsafe.Sizeof(provCert)) || provCert.certPtr == 0 {
		return nil, errors.New("Authenticode leaf certificate is malformed")
	}
	var certCtx rawCertContext
	rtlMoveMemory.Call(uintptr(unsafe.Pointer(&certCtx)), provCert.certPtr, unsafe.Sizeof(certCtx))
	if certCtx.encodingType&1 == 0 || certCtx.encodedCert == 0 || certCtx.length == 0 || certCtx.length > 64*1024 {
		return nil, errors.New("Authenticode leaf certificate bytes are invalid")
	}
	der := make([]byte, certCtx.length)
	rtlMoveMemory.Call(uintptr(unsafe.Pointer(&der[0])), certCtx.encodedCert, uintptr(certCtx.length))
	runtime.KeepAlive(&der)
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, errors.New("Authenticode leaf certificate could not be parsed")
	}
	if cert.IsCA || !hasCodeSigningEKU(cert) || len(cert.RawSubject) == 0 {
		return nil, errors.New("Authenticode certificate is not a valid code-signing leaf")
	}
	return append([]byte(nil), cert.RawSubject...), nil
}

func isReparsePoint(path string) (bool, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, err
	}
	attrs, err := windows.GetFileAttributes(p)
	if err != nil {
		return false, err
	}
	return attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0, nil
}

// lockFileReadOnly opens path with FILE_SHARE_READ only and
// FILE_FLAG_OPEN_REPARSE_POINT so no concurrent writer, deleter, or reparse
// point swap can substitute the verified installer binary between signature
// check and CreateProcessW.
func lockFileReadOnly(path string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return windows.InvalidHandle, err
	}
	h, err := windows.CreateFile(
		p,
		windows.GENERIC_READ,
		windows.FILE_SHARE_READ,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT,
		0,
	)
	if err != nil {
		return windows.InvalidHandle, err
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		_ = windows.CloseHandle(h)
		return windows.InvalidHandle, err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		_ = windows.CloseHandle(h)
		return windows.InvalidHandle, errors.New("installer path is a directory or reparse point")
	}
	return h, nil
}

// verifyLockedFileDigest re-verifies the exact byte length and SHA-256 digest
// directly from the locked read-only file handle before Authenticode check and
// launch, closing any rename/swap window after download finalization.
func verifyLockedFileDigest(handle windows.Handle, expectedBytes int64, expectedSHA256 string) error {
	if expectedBytes <= 0 || expectedBytes > MaxAssetBytes || !sha256Pattern.MatchString(expectedSHA256) {
		return errors.New("invalid expected installer digest")
	}
	if _, err := windows.Seek(handle, 0, io.SeekStart); err != nil {
		return err
	}
	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	var total int64
	for {
		var n uint32
		if err := windows.ReadFile(handle, buf, &n, nil); err != nil {
			return err
		}
		if n == 0 {
			break
		}
		total += int64(n)
		if total > expectedBytes {
			return errors.New("locked installer size exceeds manifest")
		}
		_, _ = hasher.Write(buf[:n])
	}
	if _, err := windows.Seek(handle, 0, io.SeekStart); err != nil {
		return err
	}
	if total != expectedBytes {
		return errors.New("locked installer size does not match manifest")
	}
	if hex.EncodeToString(hasher.Sum(nil)) != expectedSHA256 {
		return errors.New("locked installer checksum does not match manifest")
	}
	return nil
}

// DownloadAndVerifyInstaller downloads rel's Windows setup executable into a
// private updates folder under StateDir and verifies its exact byte length and
// SHA-256 digest against rel.
func (c *Client) DownloadAndVerifyInstaller(ctx context.Context, rel Release, progress func(string)) (string, error) {
	if !IsStableVersion(rel.Version) {
		return "", errors.New("refusing to download a non-stable release")
	}
	if !assetNameRe.MatchString(rel.AssetName) || strings.Contains(rel.AssetName, "..") || filepath.Base(rel.AssetName) != rel.AssetName || !strings.HasSuffix(rel.AssetName, "-windows-x64-setup.exe") {
		return "", errors.New("unexpected Windows installer asset name")
	}
	if rel.AssetURL == "" || rel.AssetBytes <= 0 || rel.AssetBytes > MaxAssetBytes || !sha256Pattern.MatchString(rel.AssetSHA256) {
		return "", errors.New("release manifest does not include a verifiable Windows installer")
	}
	if err := c.validateFetchURL(rel.AssetURL); err != nil {
		return "", err
	}
	if c.StateDir == "" {
		return "", errors.New("update staging directory is unavailable")
	}

	if _, err := os.Lstat(c.StateDir); err == nil {
		if reparse, err := isReparsePoint(c.StateDir); err != nil || reparse {
			return "", errors.New("update staging folder is invalid or uses a reparse point")
		}
	}
	if err := os.MkdirAll(c.StateDir, 0700); err != nil {
		return "", errors.New("could not prepare update folder")
	}
	if reparse, err := isReparsePoint(c.StateDir); err != nil || reparse {
		return "", errors.New("update staging folder is invalid or uses a reparse point")
	}
	updatesDir := filepath.Join(c.StateDir, "updates")
	if err := os.MkdirAll(updatesDir, 0700); err != nil {
		return "", errors.New("could not prepare update folder")
	}
	if reparse, err := isReparsePoint(updatesDir); err != nil || reparse {
		return "", errors.New("update staging folder is invalid or uses a reparse point")
	}
	cleanupStaleUpdates(updatesDir)

	if progress != nil {
		progress(i18n.Tf("update.downloading", "version", rel.Version))
	}
	reqCtx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rel.AssetURL, nil)
	if err != nil {
		return "", errors.New("could not build installer download request")
	}
	req.Header.Set("User-Agent", "MicDrop")

	resp, err := c.httpClient(downloadTimeout).Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", fetchError(err, "could not download the MicDrop installer")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("installer download returned HTTP %d", resp.StatusCode)
	}

	destPath := filepath.Join(updatesDir, rel.AssetName)
	partialPath := destPath + ".partial"
	_ = os.Remove(partialPath)
	out, err := os.OpenFile(partialPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", errors.New("could not create temporary installer file")
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(out, hasher), io.LimitReader(resp.Body, rel.AssetBytes+1))
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(partialPath)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", ctxErr
		}
		return "", errors.New("installer download failed before completion")
	}
	if written != rel.AssetBytes {
		_ = os.Remove(partialPath)
		return "", errors.New("downloaded installer size does not match the release manifest")
	}
	actualSHA := hex.EncodeToString(hasher.Sum(nil))
	if actualSHA != rel.AssetSHA256 {
		_ = os.Remove(partialPath)
		return "", errors.New("downloaded installer checksum does not match the release manifest")
	}

	_ = os.Remove(destPath)
	if err := os.Rename(partialPath, destPath); err != nil {
		_ = os.Remove(partialPath)
		return "", errors.New("could not finalize downloaded installer")
	}
	return destPath, nil
}

// DownloadAndInstall downloads the verified Windows installer, confirms its
// Authenticode signature matches the currently running signed MicDrop.exe's
// publisher Subject DN, and launches the interactive per-user upgrade wizard.
// It asks resumeHost once, just before the wizard starts, whether the wizard
// should offer to start the host again when it is done; nil means no.
// It then waits for the wizard: see setupEnded for what its return means.
func (c *Client) DownloadAndInstall(ctx context.Context, rel Release, resumeHost func() bool, progress func(string)) error {
	current := c.CurrentVersion
	if current == "" {
		current = version.Current().Version
	}
	if cmp, err := CompareVersions(rel.Version, current); err != nil || cmp <= 0 {
		return errors.New("downloaded update is not newer than the installed version")
	}
	exePath, err := os.Executable()
	if err != nil || !hasInstallMarkers(exePath) {
		return errors.New("in-app update installation is available only for installed Windows copies")
	}
	expectedSubject, err := verifyAuthenticode(exePath, true)
	if err != nil || len(expectedSubject) == 0 {
		return errors.New("in-app update installation requires a signed MicDrop installation")
	}

	installerPath, err := c.DownloadAndVerifyInstaller(ctx, rel, progress)
	if err != nil {
		return err
	}
	if progress != nil {
		progress(i18n.T("update.verifying"))
	}
	lockHandle, err := lockFileReadOnly(installerPath)
	if err != nil {
		_ = os.Remove(installerPath)
		return errors.New("could not lock downloaded installer for verification")
	}
	locked := true
	releaseLock := func() {
		if locked {
			locked = false
			_ = windows.CloseHandle(lockHandle)
		}
	}
	defer releaseLock()

	if err := verifyLockedFileDigest(lockHandle, rel.AssetBytes, rel.AssetSHA256); err != nil {
		releaseLock()
		_ = os.Remove(installerPath)
		return errors.New("downloaded installer changed before verification")
	}
	installerSubject, err := verifyAuthenticodeHandle(installerPath, lockHandle, true)
	if err != nil {
		releaseLock()
		_ = os.Remove(installerPath)
		return errors.New("downloaded installer failed Windows Authenticode verification")
	}
	if !bytes.Equal(installerSubject, expectedSubject) {
		releaseLock()
		_ = os.Remove(installerPath)
		return errors.New("downloaded installer publisher does not match this MicDrop installation")
	}

	if progress != nil {
		progress(i18n.Tf("update.starting_installer", "version", rel.Version))
	}
	if err := ctx.Err(); err != nil {
		releaseLock()
		_ = os.Remove(installerPath)
		return err
	}
	cmd := exec.Command(installerPath, setupArguments(resumeHost != nil && resumeHost())...)
	if err := cmd.Start(); err != nil {
		releaseLock()
		_ = os.Remove(installerPath)
		return errors.New("could not start the downloaded MicDrop installer")
	}
	releaseLock()
	if progress != nil {
		progress(i18n.Tf("update.continue_setup", "version", rel.Version))
	}
	waitErr := setupEnded(ctx, rel.Version, cmd.Wait)
	if ctx.Err() == nil {
		_ = os.Remove(installerPath)
	}
	return waitErr
}

// setupEnded waits for setup and says what its end means for this process.
// Setup makes MicDrop exit before it replaces any file, so a copy that is
// still running when setup ends was not updated: the wizard was closed, or it
// could not go on. The caller hears of that like any other failed install.
func setupEnded(ctx context.Context, version string, wait func() error) error {
	ended := make(chan error, 1)
	go func() { ended <- wait() }()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-ended:
		if err == nil {
			return errors.New("MicDrop " + version + " setup finished, but this copy is still running; exit MicDrop and start it again")
		}
		return errors.New("setup was closed before it installed MicDrop " + version)
	}
}

func cleanupStaleUpdates(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".partial") || strings.HasSuffix(name, "-windows-x64-setup.exe") {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}
