//go:build unix

package main

import (
	"os"
	"syscall"
	"testing"
	"time"
)

func TestUnixTerminationCancelsHostShutdownContext(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			ctx, stop := notifyHostShutdown([]string{"stream"})
			defer stop()
			if err := syscall.Kill(os.Getpid(), sig); err != nil {
				t.Fatal(err)
			}
			select {
			case <-ctx.Done():
			case <-time.After(2 * time.Second):
				t.Fatalf("%s did not cancel the host shutdown context", sig)
			}
		})
	}
}
