// SPDX-License-Identifier: MPL-2.0
//go:build darwin || linux

package diagnostics

import (
	"context"
	"errors"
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
	if err := closeRetentionLog(newer); err != nil {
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
	if err := closeRetentionLog(old); err != nil {
		t.Fatal(err)
	}
	if err := pruneLogs(context.Background(), alias, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("old log not pruned after close", err)
	}
}

func TestRetentionSkipsSymlinksAtOpen(t *testing.T) {
	dir := t.TempDir()
	log, target, err := CreateInDirectory(dir, DesktopCapture, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := closeRetentionLog(log); err != nil {
		t.Fatal(err)
	}
	_, scanned := sessionLogStart(target)
	if scanned == nil {
		t.Fatal("missing log header")
	}
	// Simulate replacement after Lstat. A valid log behind the link
	// must not displace a readable log in the retention count.
	link := filepath.Join(dir, "swapped.jsonl")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, info := sessionLogStart(link); info != nil {
		t.Error("counted a symlink as a log")
	}
	// A loop would return ELOOP if the target were followed.
	loop := filepath.Join(dir, "loop.jsonl")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{link, loop} {
		if err := removeInactiveLog(path, scanned); err != nil {
			t.Errorf("expected a clean skip for %s: %v", path, err)
		}
		if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatal("symlink was changed", err)
		}
	}
}

func TestRetentionSkipsFIFOWithoutWaitingForAWriter(t *testing.T) {
	for _, step := range []string{"scan", "cleanup"} {
		t.Run(step, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "log.jsonl")
			if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			scanned, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(path, path+".original"); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(path, 0600); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				if step == "cleanup" {
					done <- removeInactiveLog(path, scanned)
					return
				}
				_, info := sessionLogStart(path)
				if info != nil {
					done <- errors.New("counted a FIFO as a log")
					return
				}
				done <- nil
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(2 * time.Second):
				// Release a blocked open if the nonblocking flag regresses.
				if f, err := os.OpenFile(path, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
					f.Close()
				}
				t.Fatal("retention waited for a FIFO writer")
			}
		})
	}
}

func TestRetentionRechecksLogMetadataUnderLock(t *testing.T) {
	for _, change := range []string{"size", "mtime"} {
		t.Run(change, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "log.jsonl")
			if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			stamp := time.Unix(1700000000, 0)
			if err := os.Chtimes(path, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			scanned, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			// Change one property after the caller's final path check,
			// without replacing the inode.
			size, mtime := scanned.Size(), scanned.ModTime()
			if change == "size" {
				size++
				if err := os.Truncate(path, size); err != nil {
					t.Fatal(err)
				}
			} else {
				mtime = mtime.Add(-time.Hour)
			}
			if err := os.Chtimes(path, mtime, mtime); err != nil {
				t.Fatal(err)
			}
			changed, err := os.Lstat(path)
			if err != nil || !os.SameFile(scanned, changed) || changed.Size() != size || !changed.ModTime().Equal(mtime) {
				t.Fatal("expected only the selected property to change", err)
			}
			if err := removeInactiveLog(path, scanned); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(path); err != nil {
				t.Fatal("removed a modified log", err)
			}
		})
	}
}
