package diagnostics

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

// Retention needs a finalized file and the writer's active registration gone.
// Close bounds audio shutdown at two seconds, even if the filesystem is still
// syncing. Wait only in these tests, then check the writer's final result.
func closeRetentionLog(log *Log) error {
	err := log.Close("test")
	if err == nil {
		return nil
	}
	select {
	case <-log.done:
		return log.Close("test")
	case <-time.After(8 * time.Second):
		return err
	}
}

type slowRetentionWriter struct {
	memoryLog
	delay time.Duration
	err   error
}

func (w *slowRetentionWriter) Close() error {
	time.Sleep(w.delay)
	return w.err
}

func TestRetentionWaitsForTheWriterButStillReportsFailureAndStalls(t *testing.T) {
	for _, tc := range []struct {
		name     string
		delay    time.Duration
		closeErr error
		wantWait time.Duration
		wantErr  bool
	}{
		{"slow", 3 * time.Second, nil, 3 * time.Second, false},
		{"failed", 3 * time.Second, errors.New("close failed"), 3 * time.Second, true},
		{"stalled", time.Minute, nil, 10 * time.Second, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				log := newLog(&slowRetentionWriter{delay: tc.delay, err: tc.closeErr}, maxLogBytes, start)
				defer func() { <-log.done }() // Let the simulated stall finish after the assertions.
				err := closeRetentionLog(log)
				if elapsed := time.Since(start); elapsed != tc.wantWait {
					t.Fatalf("unexpected wait: %v", elapsed)
				}
				if (err != nil) != tc.wantErr {
					t.Fatalf("unexpected close result: %v", err)
				}
			})
		})
	}
}

func TestLogCloseStillBoundsShutdownDuringSlowFinalization(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		log := newLog(&slowRetentionWriter{delay: time.Minute}, maxLogBytes, start)
		defer func() { <-log.done }()
		if err := log.Close("test"); err == nil || time.Since(start) != 2*time.Second {
			t.Fatalf("expected a shutdown timeout after two seconds, got %v after %v", err, time.Since(start))
		}
	})
}

func TestRetentionKeepsNewestConnectionsAndProtectsActiveAndUnrelatedFiles(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for i := 0; i < 4; i++ {
		log, path, err := CreateInDirectory(dir, DesktopCapture, time.Date(2026, 10, 25, 12, i, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		if err := closeRetentionLog(log); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	// A still-running older session is retained even if it temporarily exceeds X.
	active, activePath, err := CreateInDirectory(dir, DuplexCapture, time.Date(2026, 10, 25, 11, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	defer active.Close("test")
	unrelated := filepath.Join(dir, "micdrop-20261025T100000Z-123.jsonl")
	if err := os.WriteFile(unrelated, []byte("unrelated user file\n"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "micdrop-20261025T090000Z-123.jsonl")
	linkCreated := os.Symlink(paths[3], link) == nil // Requires developer mode on Windows.
	if err := pruneLogs(context.Background(), dir, 2); err != nil {
		t.Fatal(err)
	}
	for i, path := range paths {
		_, err := os.Stat(path)
		if (i < 2 && !os.IsNotExist(err)) || (i >= 2 && err != nil) {
			t.Fatalf("incorrect retention for connection %d: %v", i, err)
		}
	}
	for _, path := range []string{unrelated, activePath} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal("removed protected file", path, err)
		}
	}
	if linkCreated {
		if _, err := os.Lstat(link); err != nil {
			t.Fatal("removed symbolic link", err)
		}
	}
	if err := closeRetentionLog(active); err != nil {
		t.Fatal(err)
	}
	if err := pruneLogs(context.Background(), dir, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(activePath); !os.IsNotExist(err) {
		t.Fatal("closed old session was not pruned", err)
	}
}

func TestRetentionUsesConnectionOrderWithinOneSecond(t *testing.T) {
	for _, active := range []bool{false, true} {
		dir := t.TempDir()
		start := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
		old, oldPath, err := CreateInDirectory(dir, DesktopCapture, start.Add(100*time.Millisecond))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := closeRetentionLog(old); err != nil {
				t.Error(err)
			}
		})
		recent, recentPath, err := CreateInDirectory(dir, PhoneMicrophone, start.Add(900*time.Millisecond))
		if err != nil {
			t.Fatal(err)
		}
		if err := closeRetentionLog(recent); err != nil {
			t.Fatal(err)
		}
		if !active {
			if err := closeRetentionLog(old); err != nil {
				t.Fatal(err)
			}
		}
		// The older connection kept writing after the newer one ended.
		if err := os.Chtimes(recentPath, start, start); err != nil {
			t.Fatal(err)
		}
		if err := pruneLogs(context.Background(), dir, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(recentPath); err != nil {
			t.Errorf("newer log disappeared (older still active = %t): %v", active, err)
		}
		if _, err := os.Stat(oldPath); (active && err != nil) || (!active && !os.IsNotExist(err)) {
			t.Errorf("old log retention (active = %t): %v", active, err)
		}
	}
}

func TestRetentionWaitsForCompleteActiveLogHeader(t *testing.T) {
	dir := t.TempDir()
	start := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	old, previous, err := CreateInDirectory(dir, DesktopCapture, start)
	if err != nil {
		t.Fatal(err)
	}
	if err := closeRetentionLog(old); err != nil {
		t.Fatal(err)
	}
	// The async writer registers before its first write. A full disk can
	// leave that write empty or partial for the rest of the session.
	path := filepath.Join(dir, "micdrop-20261025T120001Z-123.jsonl")
	trackLog(path, true)
	defer trackLog(path, false)
	header := `{"type":"session_start","details":{"schema_version":1}}`
	for _, record := range []string{"", header[:12], header, header + "\n"} {
		if err := os.WriteFile(path, []byte(record), 0600); err != nil {
			t.Fatal(err)
		}
		if err := pruneLogs(context.Background(), dir, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatal("lost active log", err)
		}
		_, err := os.Stat(previous)
		if record == header+"\n" {
			if !os.IsNotExist(err) {
				t.Fatalf("complete log should count toward retention: %v", err)
			}
		} else if err != nil {
			t.Fatalf("lost last readable log with %d bytes written: %v", len(record), err)
		}
	}
}

func TestRetentionLegacyLogDates(t *testing.T) {
	dir := t.TempDir()
	// An old writer may have emitted its header in a different second.
	// Don't let it displace a newer connection. Keep schema-1 logs without
	// timestamps eligible for pruning, without treating other files as logs.
	paths := []string{
		"micdrop-20261025T120000Z-800.jsonl",
		"micdrop-20261025T120001Z-700.jsonl",
		"micdrop-20261025T120002Z-600.jsonl",
		"micdrop-20261025T115959Z-500.jsonl",
	}
	headers := []string{
		`{"type":"session_start","details":{"schema_version":1}}`,
		`{"type":"session_start","host_time":"2026-10-25T12:00:03Z","details":{"schema_version":1}}`,
		`{"type":"session_start","host_time":"2026-10-25T12:00:02.5Z","details":{"schema_version":1}}`,
		`{"type":"session_start","details":{"schema_version":2}}`,
	}
	for i := range paths {
		paths[i] = filepath.Join(dir, paths[i])
		if err := os.WriteFile(paths[i], []byte(headers[i]+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := pruneLogs(context.Background(), dir, 1); err != nil {
		t.Fatal(err)
	}
	for i, path := range paths {
		if _, err := os.Stat(path); (i < 2 && !os.IsNotExist(err)) || (i >= 2 && err != nil) {
			t.Errorf("incorrect retention for log %d: %v", i, err)
		}
	}
}

// Swap the older file after the directory scan, at the next cancellation
// check. No sleeps or simultaneous filesystem operations are needed.
type retentionScanContext struct {
	context.Context
	checks  int
	replace func()
}

func (c *retentionScanContext) Err() error {
	c.checks++
	if c.checks == 3 {
		c.replace()
	}
	return c.Context.Err()
}

func TestRetentionProtectsReplacementAfterScan(t *testing.T) {
	dir := t.TempDir()
	var oldest string
	for i := range 2 {
		log, path, err := CreateInDirectory(dir, DesktopCapture, time.Now().Add(time.Duration(i)*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if err := closeRetentionLog(log); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			oldest = path
		}
	}
	const other = "saved by another application"
	ctx := &retentionScanContext{Context: context.Background(), replace: func() {
		if err := os.Rename(oldest, oldest+".bak"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(oldest, []byte(other), 0600); err != nil {
			t.Fatal(err)
		}
	}}
	if err := pruneLogs(ctx, dir, 1); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(oldest); err != nil || string(got) != other {
		t.Fatal("replacement file lost", err)
	}
}

func TestRetentionUnlimitedAndCancellationDoNotDelete(t *testing.T) {
	dir := t.TempDir()
	log, path, err := CreateInDirectory(dir, DesktopCapture, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := closeRetentionLog(log); err != nil {
		t.Fatal(err)
	}
	if err := pruneLogs(context.Background(), dir, 0); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := pruneLogs(ctx, dir, 1); err == nil {
		t.Fatal("ignored cancellation")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	warned := make(chan error, 1)
	workerCtx, workerCancel := context.WithCancel(context.Background())
	r := NewRetention(workerCtx, dir, 1, func(err error) { warned <- err })
	workerCancel()
	r.Request()
	r.Wait()
	select {
	case err := <-warned:
		t.Fatalf("shutdown cancellation triggered false warning: %v", err)
	default:
	}
	var nilRetention *Retention
	nilRetention.Wait()
}
