// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	qrcode "github.com/skip2/go-qrcode"
)

func TestLaunchAgentLifecycleAndSafety(t *testing.T) {
	agentsDir := filepath.Join(t.TempDir(), "Library", "LaunchAgents")
	exe := "/Applications/MicDrop & Co.app/Contents/MacOS/MicDrop"

	enabled, err := launchAgentEnabledAt(agentsDir, exe)
	if err != nil || enabled {
		t.Fatalf("expected disabled initially: enabled=%v err=%v", enabled, err)
	}
	if err := setLaunchAgentAt(agentsDir, exe, true); err != nil {
		t.Fatal(err)
	}
	enabled, err = launchAgentEnabledAt(agentsDir, exe)
	if err != nil || !enabled {
		t.Fatalf("expected enabled after set: enabled=%v err=%v", enabled, err)
	}
	raw, err := os.ReadFile(filepath.Join(agentsDir, launchAgentLabel+".plist"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "MicDrop &amp; Co.app") || !strings.Contains(string(raw), "--background") {
		t.Fatalf("unexpected plist XML:\n%s", string(raw))
	}
	// A different path does not match until the login item is rewritten.
	movedEnabled, err := launchAgentEnabledAt(agentsDir, "/Users/test/Desktop/MicDrop.app/Contents/MacOS/MicDrop")
	if err != nil || movedEnabled {
		t.Fatalf("expected false when executable moved: enabled=%v err=%v", movedEnabled, err)
	}
	if err := setLaunchAgentAt(agentsDir, exe, false); err != nil {
		t.Fatal(err)
	}
	enabled, err = launchAgentEnabledAt(agentsDir, exe)
	if err != nil || enabled {
		t.Fatalf("expected disabled after removal: enabled=%v err=%v", enabled, err)
	}
	// Disabling again is idempotent.
	if err := setLaunchAgentAt(agentsDir, exe, false); err != nil {
		t.Fatal(err)
	}
	// Relative, non-clean, root, Windows-style, and control-character paths must be rejected.
	for _, bad := range []string{"relative/MicDrop", "/", "/Applications/../tmp/MicDrop", `C:\MicDrop\MicDrop.exe`, "/Applications/MicDrop\nEvil", "/Applications/MicDrop\x00"} {
		if _, err := launchAgentPlist(bad); err == nil {
			t.Fatalf("accepted invalid executable path %q", bad)
		}
	}
}

func TestLaunchAgentRewritesMissingExecutableAfterMove(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS login startup records Unix absolute paths")
	}
	agentsDir := filepath.Join(t.TempDir(), "Library", "LaunchAgents")
	original := filepath.Join(t.TempDir(), "MicDrop & Co.app", "Contents", "MacOS", "MicDrop")
	moved := filepath.Join(t.TempDir(), "Desktop", "MicDrop & Co.app", "Contents", "MacOS", "MicDrop")
	if err := os.MkdirAll(filepath.Dir(original), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(original, []byte("original"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := setLaunchAgentAt(agentsDir, original, true); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(original); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(moved), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(moved, []byte("moved"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := refreshMovedLaunchAgentAt(agentsDir, moved); err != nil {
		t.Fatal(err)
	}
	enabled, err := launchAgentEnabledAt(agentsDir, moved)
	if err != nil || !enabled {
		t.Fatalf("moved login item was not rewritten: enabled=%v err=%v", enabled, err)
	}
	raw, err := os.ReadFile(filepath.Join(agentsDir, launchAgentLabel+".plist"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "MicDrop &amp; Co.app") || strings.Contains(string(raw), original) {
		t.Fatalf("rewritten plist still points at the old path:\n%s", raw)
	}
}

func TestLaunchAgentLeavesExistingCopyAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("macOS login startup records Unix absolute paths")
	}
	agentsDir := filepath.Join(t.TempDir(), "Library", "LaunchAgents")
	original := filepath.Join(t.TempDir(), "Applications", "MicDrop.app", "Contents", "MacOS", "MicDrop")
	copyPath := filepath.Join(t.TempDir(), "Desktop", "MicDrop.app", "Contents", "MacOS", "MicDrop")
	for _, exe := range []string{original, copyPath} {
		if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, []byte(exe), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := setLaunchAgentAt(agentsDir, original, true); err != nil {
		t.Fatal(err)
	}
	if err := refreshMovedLaunchAgentAt(agentsDir, copyPath); err != nil {
		t.Fatal(err)
	}
	enabled, err := launchAgentEnabledAt(agentsDir, original)
	if err != nil || !enabled {
		t.Fatalf("existing copy lost the login item: enabled=%v err=%v", enabled, err)
	}
	stolen, err := launchAgentEnabledAt(agentsDir, copyPath)
	if err != nil || stolen {
		t.Fatalf("second copy stole the login item: enabled=%v err=%v", stolen, err)
	}
}

func TestLaunchAgentLeavesUnrecognizedOrRelativeEntryAlone(t *testing.T) {
	agentsDir := filepath.Join(t.TempDir(), "Library", "LaunchAgents")
	if err := os.MkdirAll(agentsDir, 0700); err != nil {
		t.Fatal(err)
	}
	plistPath := filepath.Join(agentsDir, launchAgentLabel+".plist")
	for _, content := range []string{
		"not xml at all",
		`<?xml version="1.0"?><plist version="1.0"><dict><key>ProgramArguments</key><array><string>relative/MicDrop</string></array></dict></plist>`,
	} {
		if err := os.WriteFile(plistPath, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if err := refreshMovedLaunchAgentAt(agentsDir, "/Applications/MicDrop.app/Contents/MacOS/MicDrop"); err != nil {
			t.Fatalf("refreshMovedLaunchAgentAt failed for %q: %v", content, err)
		}
		got, err := os.ReadFile(plistPath)
		if err != nil || string(got) != content {
			t.Fatalf("unrecognized/relative plist was overwritten: got %q, want %q (err=%v)", string(got), content, err)
		}
	}
}

func TestLaunchAgentLeavesDisabledOrEditedEntryAloneWhenOldAppGone(t *testing.T) {
	agentsDir := filepath.Join(t.TempDir(), "Library", "LaunchAgents")
	if err := os.MkdirAll(agentsDir, 0700); err != nil {
		t.Fatal(err)
	}
	plistPath := filepath.Join(agentsDir, launchAgentLabel+".plist")
	missingOld := "/Applications/OldMicDrop.app/Contents/MacOS/MicDrop"
	moved := "/Applications/MicDrop.app/Contents/MacOS/MicDrop"
	base, err := launchAgentPlist(missingOld)
	if err != nil {
		t.Fatal(err)
	}
	baseText := string(base)
	cases := []struct {
		name    string
		content string
	}{
		{
			name:    "disabled RunAtLoad",
			content: strings.Replace(baseText, "<key>RunAtLoad</key>\n\t<true/>", "<key>RunAtLoad</key>\n\t<false/>", 1),
		},
		{
			name:    "alternate label",
			content: strings.Replace(baseText, launchAgentLabel, "com.example.custom", 1),
		},
		{
			name:    "custom arguments",
			content: strings.Replace(baseText, "<string>--background</string>", "<string>--background</string>\n\t\t<string>--custom</string>", 1),
		},
		{
			name:    "incomplete plist",
			content: `<?xml version="1.0"?><plist version="1.0"><dict><key>ProgramArguments</key><array><string>` + missingOld + `</string></array></dict></plist>`,
		},
		{
			name:    "extra key",
			content: strings.Replace(baseText, "</dict>", "\t<key>KeepAlive</key>\n\t<false/>\n</dict>", 1),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.content == baseText {
				t.Fatalf("test fixture %q did not modify generated plist", tc.name)
			}
			if err := os.WriteFile(plistPath, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			if err := refreshMovedLaunchAgentAt(agentsDir, moved); err != nil {
				t.Fatalf("refreshMovedLaunchAgentAt failed: %v", err)
			}
			got, err := os.ReadFile(plistPath)
			if err != nil || string(got) != tc.content {
				t.Fatalf("edited plist was overwritten:\ngot:\n%s\nwant:\n%s\nerr=%v", string(got), tc.content, err)
			}
		})
	}
}

func TestLaunchAgentRejectsSymlinkTarget(t *testing.T) {
	base := t.TempDir()
	agentsDir := filepath.Join(base, "LaunchAgents")
	if err := os.MkdirAll(agentsDir, 0700); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(base, "secret.txt")
	if err := os.WriteFile(secret, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	plistLink := filepath.Join(agentsDir, launchAgentLabel+".plist")
	if err := os.Symlink(secret, plistLink); err != nil {
		t.Skip("symlinks unavailable")
	}
	if err := setLaunchAgentAt(agentsDir, "/Applications/MicDrop.app/Contents/MacOS/MicDrop", true); err == nil {
		t.Fatal("overwrote symlink target")
	}
	if err := setLaunchAgentAt(agentsDir, "/Applications/MicDrop.app/Contents/MacOS/MicDrop", false); err == nil {
		t.Fatal("removed symlink plist")
	}
	got, err := os.ReadFile(secret)
	if err != nil || string(got) != "keep" {
		t.Fatalf("symlink target modified: %q %v", string(got), err)
	}
}

func TestRenderQRBitmapRGBA(t *testing.T) {
	code, err := qrcode.New("micdrop://pair/v1/test-fixture-not-a-credential", qrcode.Low)
	if err != nil {
		t.Fatal(err)
	}
	pixels, size := renderQRBitmapRGBA(code.Bitmap(), 520)
	if size != 520 || len(pixels) != 520*520*4 {
		t.Fatalf("unexpected QR RGBA buffer: size=%d len=%d", size, len(pixels))
	}
	// Top-left border pixel must be opaque white quiet zone.
	if pixels[0] != 255 || pixels[1] != 255 || pixels[2] != 255 || pixels[3] != 255 {
		t.Fatalf("quiet zone is not white: %v", pixels[:4])
	}
	hasBlack := false
	for i := 0; i < len(pixels); i += 4 {
		if pixels[i] == 0 && pixels[i+1] == 0 && pixels[i+2] == 0 && pixels[i+3] == 255 {
			hasBlack = true
			break
		}
	}
	if !hasBlack {
		t.Fatal("rendered QR code has no dark modules")
	}
	if nilPixels, nilSize := renderQRBitmapRGBA(nil, 520); nilPixels != nil || nilSize != 0 {
		t.Fatal("expected nil buffer for empty QR")
	}
}
