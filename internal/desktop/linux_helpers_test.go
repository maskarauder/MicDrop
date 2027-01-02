// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLinuxDesktopEntryQuotingAndValidation(t *testing.T) {
	for _, invalid := range []string{
		"",
		"/",
		"relative/micdrop-host",
		"/opt/../opt/micdrop-host",
		"/opt/micdrop\nhost",
		"/opt/micdrop\x00host",
		"/opt/" + strings.Repeat("a", 1030),
	} {
		if _, err := desktopEntryAutostart(invalid); err == nil {
			t.Fatalf("accepted invalid executable path %q", invalid)
		}
	}

	noPercentSpecial := `/home/alice/My Apps $1 "test" \ ` + "`bin`" + `/micdrop-host`
	noPercentData, err := desktopEntryLauncher(noPercentSpecial)
	if err != nil {
		t.Fatalf("desktopEntryLauncher failed: %v", err)
	}
	wantNoPercentExec := `Exec="/home/alice/My Apps \\$1 \\"test\\" \\\\ \\` + "`bin\\\\`" + `/micdrop-host" desktop` + "\n"
	if !strings.Contains(string(noPercentData), wantNoPercentExec) {
		t.Fatalf("unexpected Exec line in:\n%s\nwant substring:\n%s", string(noPercentData), wantNoPercentExec)
	}

	specialPath := `/home/alice/My Apps=1 $1 "test" \ 100% ` + "`bin`" + `/micdrop=host`
	data, err := desktopEntryAutostart(specialPath)
	if err != nil {
		t.Fatalf("desktopEntryAutostart failed: %v", err)
	}
	text := string(data)
	wantExec := `Exec=/bin/sh -c "exec \\"\\$@\\"" sh "/home/alice/My Apps=1 \\$1 \\"test\\" \\\\ 100%% \\` + "`bin\\\\`" + `/micdrop=host" desktop --background` + "\n"
	if !strings.Contains(text, wantExec) {
		t.Fatalf("unexpected Exec line in:\n%s\nwant substring:\n%s", text, wantExec)
	}
	if !strings.Contains(text, "Icon=audio-input-microphone\n") {
		t.Fatalf("missing themed microphone icon in:\n%s", text)
	}

	launcher, err := desktopEntryLauncher("/opt/MicDrop/micdrop-host")
	if err != nil {
		t.Fatalf("desktopEntryLauncher failed: %v", err)
	}
	if !strings.Contains(string(launcher), `Exec="/opt/MicDrop/micdrop-host" desktop`+"\n") {
		t.Fatalf("unexpected launcher entry:\n%s", string(launcher))
	}
}

func TestLinuxAutostartAndLauncherPersistence(t *testing.T) {
	configDir := filepath.Join(t.TempDir(), "config")
	dataDir := filepath.Join(t.TempDir(), "data")
	exePath := "/opt/MicDrop/micdrop-host"

	enabled, err := autostartEnabledAt(configDir, exePath)
	if err != nil || enabled {
		t.Fatalf("initial autostart = (%v, %v), want (false, nil)", enabled, err)
	}

	if err := setAutostartAt(configDir, exePath, true); err != nil {
		t.Fatalf("enable autostart failed: %v", err)
	}
	enabled, err = autostartEnabledAt(configDir, exePath)
	if err != nil || !enabled {
		t.Fatalf("enabled autostart = (%v, %v), want (true, nil)", enabled, err)
	}
	otherEnabled, err := autostartEnabledAt(configDir, "/usr/local/bin/micdrop-host")
	if err != nil || otherEnabled {
		t.Fatalf("mismatched path autostart = (%v, %v), want (false, nil)", otherEnabled, err)
	}

	if err := setAutostartAt(configDir, exePath, false); err != nil {
		t.Fatalf("disable autostart failed: %v", err)
	}
	enabled, err = autostartEnabledAt(configDir, exePath)
	if err != nil || enabled {
		t.Fatalf("disabled autostart = (%v, %v), want (false, nil)", enabled, err)
	}

	launcherFile, err := setLauncherAt(dataDir, exePath, true)
	if err != nil {
		t.Fatalf("install launcher failed: %v", err)
	}
	if _, err := os.Stat(launcherFile); err != nil {
		t.Fatalf("launcher file missing: %v", err)
	}
	if _, err := setLauncherAt(dataDir, "", false); err != nil {
		t.Fatalf("uninstall launcher failed: %v", err)
	}
	if _, err := os.Stat(launcherFile); !os.IsNotExist(err) {
		t.Fatalf("launcher file still exists: %v", err)
	}
}

func TestLinuxAutostartRewritesMissingExecutableAfterMove(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux autostart records Unix absolute paths")
	}
	configDir := filepath.Join(t.TempDir(), "config")
	original := filepath.Join(t.TempDir(), "opt 100%", "micdrop-host")
	moved := filepath.Join(t.TempDir(), "home", "micdrop-host")
	for _, exe := range []string{original, moved} {
		if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, []byte(exe), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := setAutostartAt(configDir, original, true); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(original); err != nil {
		t.Fatal(err)
	}
	if err := refreshMovedAutostartAt(configDir, moved); err != nil {
		t.Fatal(err)
	}
	enabled, err := autostartEnabledAt(configDir, moved)
	if err != nil || !enabled {
		t.Fatalf("moved autostart was not rewritten: enabled=%v err=%v", enabled, err)
	}
}

func TestLinuxAutostartLeavesExistingCopyAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Linux autostart records Unix absolute paths")
	}
	configDir := filepath.Join(t.TempDir(), "config")
	original := filepath.Join(t.TempDir(), "opt", "micdrop-host")
	copyPath := filepath.Join(t.TempDir(), "home", "micdrop-host")
	for _, exe := range []string{original, copyPath} {
		if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, []byte(exe), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := setAutostartAt(configDir, original, true); err != nil {
		t.Fatal(err)
	}
	if err := refreshMovedAutostartAt(configDir, copyPath); err != nil {
		t.Fatal(err)
	}
	enabled, err := autostartEnabledAt(configDir, original)
	if err != nil || !enabled {
		t.Fatalf("existing copy lost autostart: enabled=%v err=%v", enabled, err)
	}
}

func TestLinuxAutostartLeavesUnrecognizedOrRelativeEntryAlone(t *testing.T) {
	configDir := filepath.Join(t.TempDir(), "config")
	autostartDir := filepath.Join(configDir, "autostart")
	if err := os.MkdirAll(autostartDir, 0700); err != nil {
		t.Fatal(err)
	}
	entryPath := filepath.Join(autostartDir, linuxDesktopEntryFilename)
	for _, content := range []string{
		"[Desktop Entry]\nName=Custom\n",
		"[Desktop Entry]\nExec=relative/micdrop-host desktop --background\n",
	} {
		if err := os.WriteFile(entryPath, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if err := refreshMovedAutostartAt(configDir, "/opt/MicDrop/micdrop-host"); err != nil {
			t.Fatalf("refreshMovedAutostartAt failed for %q: %v", content, err)
		}
		got, err := os.ReadFile(entryPath)
		if err != nil || string(got) != content {
			t.Fatalf("unrecognized/relative autostart entry was overwritten: got %q, want %q (err=%v)", string(got), content, err)
		}
	}
}

func TestLinuxAutostartLeavesDisabledOrEditedEntryAloneWhenOldBinaryGone(t *testing.T) {
	configDir := filepath.Join(t.TempDir(), "config")
	autostartDir := filepath.Join(configDir, "autostart")
	if err := os.MkdirAll(autostartDir, 0700); err != nil {
		t.Fatal(err)
	}
	entryPath := filepath.Join(autostartDir, linuxDesktopEntryFilename)
	missingOld := "/opt/old MicDrop 100%/micdrop-host"
	moved := "/opt/MicDrop/micdrop-host"
	base, err := desktopEntryAutostart(missingOld)
	if err != nil {
		t.Fatal(err)
	}
	baseText := string(base)
	cases := []struct {
		name    string
		content string
	}{
		{
			name:    "disabled autostart",
			content: strings.Replace(baseText, "X-GNOME-Autostart-enabled=true", "X-GNOME-Autostart-enabled=false", 1),
		},
		{
			name:    "hidden entry",
			content: baseText + "Hidden=true\n",
		},
		{
			name:    "custom arguments",
			content: strings.Replace(baseText, "--background", "--background --custom", 1),
		},
		{
			name:    "different app name",
			content: strings.Replace(baseText, "Name=MicDrop", "Name=MicDrop Custom", 1),
		},
		{
			name:    "environment restriction",
			content: baseText + "OnlyShowIn=GNOME;\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.content == baseText {
				t.Fatalf("test fixture %q did not modify generated desktop entry", tc.name)
			}
			if err := os.WriteFile(entryPath, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			if err := refreshMovedAutostartAt(configDir, moved); err != nil {
				t.Fatalf("refreshMovedAutostartAt failed: %v", err)
			}
			got, err := os.ReadFile(entryPath)
			if err != nil || string(got) != tc.content {
				t.Fatalf("edited autostart entry was overwritten:\ngot:\n%s\nwant:\n%s\nerr=%v", string(got), tc.content, err)
			}
		})
	}
}

func TestLinuxAutostartParsesPercentWrappedExec(t *testing.T) {
	exe := `/tmp/MicDrop 100%/micdrop-host`
	data, err := desktopEntryAutostart(exe)
	if err != nil {
		t.Fatal(err)
	}
	got, err := linuxAutostartExecutable(data)
	if err != nil || got != exe {
		t.Fatalf("parsed %q, want %q (%v)", got, exe, err)
	}
	special := `/home/alice/My Apps=1 $1 "test" \ 100% ` + "`bin`" + `/micdrop=host`
	specialData, err := desktopEntryAutostart(special)
	if err != nil {
		t.Fatal(err)
	}
	got, err = linuxAutostartExecutable(specialData)
	if err != nil || got != special {
		t.Fatalf("parsed special path %q, want %q (%v)", got, special, err)
	}
}
