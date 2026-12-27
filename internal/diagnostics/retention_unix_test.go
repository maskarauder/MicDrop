// SPDX-License-Identifier: MPL-2.0
//go:build darwin || linux

package diagnostics

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestActiveLogLockContentionDoesNotPublishAHeader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.jsonl")
	locked, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer locked.Close()
	if err := syscall.Flock(int(locked.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	writer, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	log, _, err := startFile(writer, DesktopCapture, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Close("test"); err == nil || log.State() != "unavailable" {
		t.Fatalf("missing lock warning: %v, %s", err, log.State())
	}
	if info, err := locked.Stat(); err != nil || info.Size() != 0 {
		t.Fatal("writer published an unprotected log", err)
	}
}

func TestRetentionProtectsLiveLogThroughAnotherDirectoryName(t *testing.T) {
	dir := t.TempDir()
	alias := filepath.Join(t.TempDir(), "shared")
	if err := os.Symlink(dir, alias); err != nil {
		t.Fatal(err)
	}
	old, path, err := CreateInDirectory(dir, DesktopCapture, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close("test")
	newer, _, err := CreateInDirectory(dir, DesktopCapture, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := newer.Close("test"); err != nil {
		t.Fatal(err)
	}
	// Ensure the old log has a recognizable header before pruning. Another
	// host or an alias won't find the writer by its original absolute path.
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) > 0 && data[len(data)-1] == '\n' {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("active log header was not written")
		}
		time.Sleep(time.Millisecond)
	}
	if err := pruneLogs(context.Background(), alias, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("active log was removed", err)
	}
	if err := old.Close("test"); err != nil {
		t.Fatal(err)
	}
	if err := pruneLogs(context.Background(), alias, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("old log not pruned after close", err)
	}
}
