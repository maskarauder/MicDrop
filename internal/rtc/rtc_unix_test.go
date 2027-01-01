// SPDX-License-Identifier: MPL-2.0
//go:build (linux && amd64) || (darwin && arm64)

package rtc

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCandidateRTCPathsIncludeMacAppFrameworks(t *testing.T) {
	exe := filepath.Join(string(filepath.Separator), "MicDrop.app", "Contents", "MacOS", "MicDrop")
	paths := candidateRTCPaths(exe)
	beside := filepath.Join(filepath.Dir(exe), rtcSharedLibName())
	if len(paths) == 0 || paths[0] != beside {
		t.Fatalf("first candidate = %v, want %s", paths, beside)
	}
	if runtime.GOOS != "darwin" {
		if len(paths) != 1 {
			t.Fatalf("non-darwin candidates = %v", paths)
		}
		return
	}
	frameworks := filepath.Join(filepath.Dir(exe), "..", "Frameworks", rtcSharedLibName())
	frameworks = filepath.Clean(frameworks)
	if len(paths) != 2 || paths[1] != frameworks {
		t.Fatalf("darwin app candidates = %v, want Frameworks fallback %s", paths, frameworks)
	}
}

func TestTryRTCCandidatesFallsBackAfterUnloadableSibling(t *testing.T) {
	dir := t.TempDir()
	macos := filepath.Join(dir, "Contents", "MacOS")
	frameworks := filepath.Join(dir, "Contents", "Frameworks")
	if err := os.MkdirAll(macos, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(frameworks, 0o755); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(macos, rtcSharedLibName())
	good := filepath.Join(frameworks, rtcSharedLibName())
	if err := os.WriteFile(bad, []byte("not a dylib\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(good, []byte("placeholder\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var tried []string
	err := tryRTCCandidates([]string{bad, good}, func(candidate string) error {
		tried = append(tried, candidate)
		if candidate == bad {
			return errors.New("incompatible WebRTC shared library")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(tried) != 2 || tried[0] != bad || tried[1] != good {
		t.Fatalf("tried %v, want unloadable sibling then Frameworks", tried)
	}
}

func TestTryRTCCandidatesKeepsLastLoadError(t *testing.T) {
	dir := t.TempDir()
	only := filepath.Join(dir, rtcSharedLibName())
	if err := os.WriteFile(only, []byte("not a dylib\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := tryRTCCandidates([]string{only}, func(string) error {
		return errors.New("incompatible WebRTC ABI")
	})
	if err == nil || err.Error() != "incompatible WebRTC ABI" {
		t.Fatalf("got %v, want ABI error", err)
	}
}
