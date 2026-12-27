package main

import (
	"bytes"
	"context"
	"flag"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/diagnostics"
)

func TestStreamNumbers(t *testing.T) {
	for _, tc := range []struct {
		text string
		want int
	}{
		{"010", 10}, {"0009", 9}, {"08080", 8080}, {"+010000", 10000}, {"000", 0},
		{"0x10", 16}, {"0O10", 8}, {"0b10", 2}, {"-010", -10}, {"9_844", 9844},
	} {
		f := flag.NewFlagSet("stream", flag.ContinueOnError)
		port := streamNumberFlag(f, "port", 9844, "")
		if *port != 9844 {
			t.Fatal("lost port default")
		}
		if err := f.Parse([]string{"--port=" + tc.text}); err != nil || *port != tc.want {
			t.Errorf("port %s: got %d, %v, want %d", tc.text, *port, err, tc.want)
		}
	}
}

func TestStreamPaddedRetentionKeepsTenLogs(t *testing.T) {
	f := flag.NewFlagSet("stream", flag.ContinueOnError)
	keep := streamNumberFlag(f, "log-retention", 0, "")
	if err := f.Parse([]string{"--log-retention", "010"}); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	start := time.Now().UTC()
	var oldest string
	for i := range 11 {
		log, path, err := diagnostics.CreateInDirectory(dir, diagnostics.DesktopCapture, start.Add(time.Duration(i)*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if err := log.Close("host_stopped"); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			oldest = path
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	worker := diagnostics.NewRetention(ctx, dir, *keep, func(err error) { t.Error(err) })
	for ctx.Err() == nil {
		if _, err := os.Stat(oldest); os.IsNotExist(err) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	worker.Wait()
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 10 {
		t.Fatalf("retention 010 kept %d logs, want 10, err=%v", len(files), err)
	}
}

func TestStreamPaddedPortAndRetentionBounds(t *testing.T) {
	// Pairing with a legacy invitation lifetime always stops before opening
	// any listener or state directory. Valid numbers reach that diagnostic.
	const valid = "--invitation-ttl applies only"
	for _, tc := range []struct{ port, logs, want string }{
		{"08080", "0019", valid},
		{"065535", "010000", valid},
		{"065536", "0", "--port"},
		{"9844", "010001", "--log-retention"},
		{"0", "10", "--port"},
		{"9844", "-1", "--log-retention"},
		{"0x2674", "0o12", valid},
		{"0b101010", "0X0A", valid},
	} {
		var diag bytes.Buffer
		code := run([]string{"stream", "--host", "192.168.1.2", "--paired", "--invitation-ttl", "1m",
			"--port", tc.port, "--log-retention", tc.logs}, io.Discard, &diag)
		if code != 2 || !strings.Contains(diag.String(), tc.want) {
			t.Errorf("port %s, logs %s: code %d, want %q in %.90q", tc.port, tc.logs, code, tc.want, diag.String())
		}
	}
}
