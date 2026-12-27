// SPDX-License-Identifier: MPL-2.0
//go:build darwin || linux

package identity

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestUnixIdentityStateRejectsGroupOrWorldAccess(t *testing.T) {
	useTempKeystore(t)
	s, err := NewStore(filepath.Join(t.TempDir(), "identity"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Ensure(); err != nil {
		t.Fatal(err)
	}
	identityPath := filepath.Join(s.directory, Filename)
	if err := os.Chmod(identityPath, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("world-readable host identity: %v", err)
	}
	if _, created, err := s.Ensure(); created || !errors.Is(err, ErrInvalid) {
		t.Fatalf("world-readable identity was replaced: created=%t err=%v", created, err)
	}
	if err := os.Chmod(identityPath, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); err != nil {
		t.Fatal("restored host identity failed", err)
	}

	grants, err := s.OpenPairing()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Save([]byte(`{"devices":[]}`)); err != nil {
		grants.Close()
		t.Fatal(err)
	}
	grantPath := filepath.Join(s.directory, PairingFilename)
	if err := os.Chmod(grantPath, 0o644); err != nil {
		grants.Close()
		t.Fatal(err)
	}
	if _, err := grants.Load(); !errors.Is(err, ErrInvalid) {
		grants.Close()
		t.Fatalf("world-readable pairing grants: %v", err)
	}
	if err := os.Chmod(grantPath, 0o600); err != nil {
		grants.Close()
		t.Fatal(err)
	}
	if _, err := grants.Load(); err != nil {
		grants.Close()
		t.Fatal("restored pairing grants failed", err)
	}
	if err := grants.Close(); err != nil {
		t.Fatal(err)
	}

	lockPath := filepath.Join(s.directory, "paired-listener.lock")
	if err := os.Chmod(lockPath, 0o644); err != nil {
		t.Fatal(err)
	}
	if reopened, err := s.OpenPairing(); !errors.Is(err, ErrUnavailable) {
		if reopened != nil {
			reopened.Close()
		}
		t.Fatalf("world-readable pairing lock accepted: %v", err)
	}
	if err := os.Chmod(lockPath, 0o600); err != nil {
		t.Fatal(err)
	}
	reopened, err := s.OpenPairing()
	if err != nil {
		t.Fatal("restored pairing lock failed", err)
	}
	defer reopened.Close()

	if err := s.SaveRemote([]byte(`{"version":1}`)); err != nil {
		t.Fatal(err)
	}
	remotePath := filepath.Join(s.directory, RemoteFilename)
	if err := os.Chmod(remotePath, 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadRemote(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("group-readable remote settings: %v", err)
	}
	if err := os.Chmod(remotePath, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadRemote(); err != nil {
		t.Fatal("restored remote settings failed", err)
	}
}

func TestUnixIdentityStateRejectsSymlinks(t *testing.T) {
	keystore := useTempKeystore(t)
	s, err := NewStore(filepath.Join(t.TempDir(), "identity"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Ensure(); err != nil {
		t.Fatal(err)
	}
	grants, err := s.OpenPairing()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Save([]byte(`{"devices":[]}`)); err != nil {
		grants.Close()
		t.Fatal(err)
	}
	if err := s.SaveRemote([]byte(`{"version":1}`)); err != nil {
		grants.Close()
		t.Fatal(err)
	}

	replaceWithSymlink := func(targetPath string, dangling bool) {
		t.Helper()
		var linkTarget string
		if dangling {
			linkTarget = filepath.Join(t.TempDir(), "missing")
		} else {
			data, err := os.ReadFile(targetPath)
			if err != nil {
				t.Fatal(err)
			}
			linkTarget = filepath.Join(t.TempDir(), "decoy")
			if err := os.WriteFile(linkTarget, data, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Remove(targetPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(linkTarget, targetPath); err != nil {
			t.Fatal(err)
		}
	}

	// Pairing grants symlink.
	grantPath := filepath.Join(s.directory, PairingFilename)
	grantBackup, err := os.ReadFile(grantPath)
	if err != nil {
		grants.Close()
		t.Fatal(err)
	}
	replaceWithSymlink(grantPath, false)
	if _, err := grants.Load(); !errors.Is(err, ErrInvalid) {
		grants.Close()
		t.Fatalf("symlink pairing grants: %v", err)
	}
	if err := os.Remove(grantPath); err != nil {
		grants.Close()
		t.Fatal(err)
	}
	if err := os.WriteFile(grantPath, grantBackup, 0o600); err != nil {
		grants.Close()
		t.Fatal(err)
	}
	if err := grants.Close(); err != nil {
		t.Fatal(err)
	}

	// Remote settings symlink.
	remotePath := filepath.Join(s.directory, RemoteFilename)
	replaceWithSymlink(remotePath, false)
	if _, err := s.LoadRemote(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("symlink remote settings: %v", err)
	}

	// Master key symlink.
	keyPath := filepath.Join(keystore, masterKeyFilename)
	keyBackup, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	replaceWithSymlink(keyPath, false)
	if _, err := s.Load(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("symlink master key: %v", err)
	}
	if err := os.Remove(keyPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, keyBackup, 0o600); err != nil {
		t.Fatal(err)
	}

	// Host identity valid-target and dangling symlinks (Ensure must fail closed without replacing).
	idPath := filepath.Join(s.directory, Filename)
	replaceWithSymlink(idPath, false)
	if _, created, err := s.Ensure(); created || !errors.Is(err, ErrInvalid) {
		t.Fatalf("symlink host identity: created=%t err=%v", created, err)
	}
	replaceWithSymlink(idPath, true)
	if _, created, err := s.Ensure(); created || !errors.Is(err, ErrInvalid) {
		t.Fatalf("dangling symlink host identity: created=%t err=%v", created, err)
	}
}

func runBounded(t *testing.T, label string, fn func() error) error {
	t.Helper()
	ch := make(chan error, 1)
	go func() { ch <- fn() }()
	select {
	case err := <-ch:
		return err
	case <-time.After(2 * time.Second):
		t.Fatalf("%s blocked on FIFO", label)
		return nil
	}
}

func TestUnixIdentityStateRejectsFIFOWithoutBlocking(t *testing.T) {
	keystore := useTempKeystore(t)
	s, err := NewStore(filepath.Join(t.TempDir(), "identity"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Ensure(); err != nil {
		t.Fatal(err)
	}
	grants, err := s.OpenPairing()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Save([]byte(`{"devices":[]}`)); err != nil {
		grants.Close()
		t.Fatal(err)
	}
	if err := s.SaveRemote([]byte(`{"version":1}`)); err != nil {
		grants.Close()
		t.Fatal(err)
	}

	replaceWithFIFO := func(path string) []byte {
		t.Helper()
		backup, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(path, 0o600); err != nil {
			t.Fatal(err)
		}
		return backup
	}
	restoreFile := func(path string, data []byte) {
		t.Helper()
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// Host identity FIFO.
	idPath := filepath.Join(s.directory, Filename)
	idBackup := replaceWithFIFO(idPath)
	if err := runBounded(t, "Store.Load", func() error { _, err := s.Load(); return err }); !errors.Is(err, ErrInvalid) {
		t.Fatalf("FIFO host identity: %v", err)
	}
	restoreFile(idPath, idBackup)

	// Pairing grants FIFO.
	grantPath := filepath.Join(s.directory, PairingFilename)
	grantBackup := replaceWithFIFO(grantPath)
	if err := runBounded(t, "PairingStore.Load", func() error { _, err := grants.Load(); return err }); !errors.Is(err, ErrInvalid) {
		t.Fatalf("FIFO pairing grants: %v", err)
	}
	restoreFile(grantPath, grantBackup)
	if err := grants.Close(); err != nil {
		t.Fatal(err)
	}

	// Pairing lock FIFO.
	lockPath := filepath.Join(s.directory, "paired-listener.lock")
	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(lockPath, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runBounded(t, "OpenPairing", func() error {
		p, err := s.OpenPairing()
		if p != nil {
			p.Close()
		}
		return err
	}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("FIFO pairing lock: %v", err)
	}
	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}

	// Remote settings FIFO.
	remotePath := filepath.Join(s.directory, RemoteFilename)
	remoteBackup := replaceWithFIFO(remotePath)
	if err := runBounded(t, "LoadRemote", func() error { _, err := s.LoadRemote(); return err }); !errors.Is(err, ErrInvalid) {
		t.Fatalf("FIFO remote settings: %v", err)
	}
	restoreFile(remotePath, remoteBackup)

	// Master key FIFO.
	keyPath := filepath.Join(keystore, masterKeyFilename)
	keyBackup := replaceWithFIFO(keyPath)
	if err := runBounded(t, "readMasterKey", func() error { _, err := s.Load(); return err }); !errors.Is(err, ErrInvalid) {
		t.Fatalf("FIFO master key: %v", err)
	}
	restoreFile(keyPath, keyBackup)
}

func TestUnixIdentityDirectoryRejectsWritablePermissionsAndSymlink(t *testing.T) {
	useTempKeystore(t)
	s, err := NewStore(filepath.Join(t.TempDir(), "identity"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Ensure(); err != nil {
		t.Fatal(err)
	}
	for _, badMode := range []os.FileMode{0o775, 0o777} {
		if err := os.Chmod(s.directory, badMode); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Load(); !errors.Is(err, ErrInvalid) {
			t.Fatalf("writable identity dir (%#o): %v", badMode, err)
		}
		if _, created, err := s.Ensure(); created || !errors.Is(err, ErrInvalid) {
			t.Fatalf("writable identity dir (%#o) replaced: created=%t err=%v", badMode, created, err)
		}
	}
	if err := os.Chmod(s.directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); err != nil {
		t.Fatalf("restored identity dir failed: %v", err)
	}

	linkDir := filepath.Join(t.TempDir(), "identity-link")
	if err := os.Symlink(s.directory, linkDir); err != nil {
		t.Fatal(err)
	}
	linked, err := NewStore(linkDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := linked.Load(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("symlink identity dir load: %v", err)
	}
	if _, created, err := linked.Ensure(); created || !errors.Is(err, ErrInvalid) {
		t.Fatalf("symlink identity dir ensure: created=%t err=%v", created, err)
	}
}
