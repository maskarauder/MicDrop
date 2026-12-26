package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/maskarauder/MicDrop/internal/identity"
)

func TestInvalidProfileFlagsDoNotTouchDefaultRemoteSettings(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("requires host identity storage")
	}
	root := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "LOCALAPPDATA"} {
		t.Setenv(name, root)
	}
	dir, err := identity.DefaultDirectory()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		t.Fatal("default directory outside test profile")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, identity.RemoteFilename)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"remote", "forget", "--state-dir", ""}, "--state-dir"},
		{[]string{"remote", "forget", "--state-dir=relative"}, "--state-dir"},
		{[]string{"remote", "forget", "--config="}, "-config"},
		{[]string{"remote", "import"}, "--config"},
		{[]string{"remote", "status", "--config", "unused"}, "-config"},
		{[]string{"identity", "init", "--state-dir="}, "--state-dir"},
		{[]string{"identity", "status", "--state-dir", "relative"}, "--state-dir"},
		// A second invalid flag keeps a regressed stream from starting a listener.
		{[]string{"stream", "--host", "192.168.1.2", "--paired", "--state-dir=", "--invitation-ttl", "1m"}, "--state-dir"},
	} {
		if err := os.WriteFile(path, []byte("untouched"), 0600); err != nil {
			t.Fatal(err)
		}
		var out, diag bytes.Buffer
		code := run(tc.args, &out, &diag)
		data, err := os.ReadFile(path)
		if code != 2 || out.Len() != 0 || !strings.Contains(diag.String(), tc.want) || err != nil || string(data) != "untouched" {
			t.Errorf("%q: code=%d diagnostic=%q marker=%q", tc.args, code, diag.String(), data)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, identity.Filename)); !os.IsNotExist(err) {
		t.Fatal("invalid command created a default identity")
	}

	custom := t.TempDir()
	if run([]string{"remote", "forget", "--state-dir", custom}, io.Discard, io.Discard) != 0 {
		t.Fatal("valid absolute profile rejected")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "untouched" {
		t.Fatal("custom profile affected the default settings")
	}
	if run([]string{"remote", "forget"}, io.Discard, io.Discard) != 0 {
		t.Fatal("omitting the flag no longer selects the default profile")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("default profile marker was not removed")
	}
}

func TestIdentityCommandsValidateArguments(t *testing.T) {
	for _, args := range [][]string{{"identity"}, {"identity", "export"}, {"identity", "init", "extra"}, {"identity", "status", "--unknown"}} {
		if code := run(args, io.Discard, io.Discard); code != 2 {
			t.Fatalf("%v returned %d", args, code)
		}
	}
	supported := runtime.GOOS == "windows" || runtime.GOOS == "linux" || runtime.GOOS == "darwin"
	if !supported && run([]string{"identity", "init", "--state-dir", t.TempDir()}, io.Discard, io.Discard) != 1 {
		t.Fatal("unsupported platform initialized identity")
	}
}

func TestWindowsIdentityCommandsExposeOnlyPublicStatus(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("requires protected host identity storage")
	}
	directory := t.TempDir()
	var output, stderr bytes.Buffer
	args := func(action string) []string { return []string{"identity", action, "--state-dir", directory} }
	if run(args("status"), &output, &stderr) != 1 || output.Len() != 0 {
		t.Fatal("status created missing identity")
	}
	if !strings.Contains(stderr.String(), "identity init") || !strings.Contains(stderr.String(), "--state-dir") {
		t.Fatal("identity creation advice lost the custom directory")
	}
	var fingerprint string
	for index, action := range []string{"init", "status", "init"} {
		output.Reset()
		stderr.Reset()
		if run(args(action), &output, &stderr) != 0 {
			t.Fatal(stderr.String())
		}
		var report struct {
			Fingerprint string `json:"public_key_sha256"`
			Created     bool   `json:"created"`
			Pairing     bool   `json:"pairing_available"`
		}
		if json.Unmarshal(output.Bytes(), &report) != nil || len(report.Fingerprint) != 64 || report.Created != (index == 0) || !report.Pairing {
			t.Fatal("invalid public status", output.String())
		}
		if fingerprint == "" {
			fingerprint = report.Fingerprint
		}
		if fingerprint != report.Fingerprint || bytes.Contains(output.Bytes(), []byte("private_key")) {
			t.Fatal("identity changed or key exposed")
		}
	}
}
