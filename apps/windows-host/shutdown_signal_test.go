package main

import (
	"os"
	"runtime"
	"syscall"
	"testing"
)

func TestHostShutdownSignalsIncludeTermination(t *testing.T) {
	got := hostShutdownSignals()
	want := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if runtime.GOOS != "windows" {
		want = append(want, syscall.SIGHUP)
	}
	if len(got) != len(want) {
		t.Fatalf("hostShutdownSignals() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("hostShutdownSignals() = %v, want %v", got, want)
		}
	}
}
