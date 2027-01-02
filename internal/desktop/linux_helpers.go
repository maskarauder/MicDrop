// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"bytes"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const linuxDesktopEntryFilename = "micdrop.desktop"

// escapeDesktopString applies the outer Desktop Entry "string" value escaping
// layer (parsed first by GKeyFile before Exec token unquoting).
func escapeDesktopString(s string) string {
	return strings.ReplaceAll(s, `\`, `\\`)
}

// quoteDesktopExecArg applies inner Desktop Entry Exec token quoting and
// field-code escaping. Callers writing to a .desktop key must also apply
// escapeDesktopString to the complete Exec value.
func quoteDesktopExecArg(arg string) (string, error) {
	if arg == "" || !utf8.ValidString(arg) {
		return "", errors.New("desktop entry argument is invalid")
	}
	for _, r := range arg {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("desktop entry argument contains unsupported control characters")
		}
	}
	var out strings.Builder
	out.WriteByte('"')
	for _, r := range arg {
		switch r {
		case '"', '`', '$', '\\':
			out.WriteByte('\\')
			out.WriteRune(r)
		case '%':
			out.WriteString("%%")
		default:
			out.WriteRune(r)
		}
	}
	out.WriteByte('"')
	return out.String(), nil
}

func formatLinuxDesktopExec(exePath string, args ...string) (string, error) {
	if !path.IsAbs(exePath) || exePath == "/" || path.Clean(exePath) != exePath {
		return "", errors.New("startup requires an absolute application path")
	}
	if len(exePath) > 1024 || !utf8.ValidString(exePath) {
		return "", errors.New("the app path is invalid or too long for Linux desktop integration")
	}
	quotedExe, err := quoteDesktopExecArg(exePath)
	if err != nil {
		return "", err
	}
	var tokens []string
	if strings.ContainsRune(exePath, '%') {
		// GDesktopAppInfo checks argv[0] existence before expanding %% field codes.
		// Use /bin/sh rather than /usr/bin/env because POSIX/GNU env interprets an
		// initial argument containing '=' as a variable assignment.
		quotedScript, err := quoteDesktopExecArg(`exec "$@"`)
		if err != nil {
			return "", err
		}
		tokens = append(tokens, "/bin/sh", "-c", quotedScript, "sh")
	}
	tokens = append(tokens, quotedExe)
	tokens = append(tokens, args...)
	return escapeDesktopString(strings.Join(tokens, " ")), nil
}

func desktopEntryAutostart(exePath string) ([]byte, error) {
	execVal, err := formatLinuxDesktopExec(exePath, "desktop", "--background")
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString("[Desktop Entry]\n")
	buf.WriteString("Type=Application\n")
	buf.WriteString("Version=1.0\n")
	buf.WriteString("Name=MicDrop\n")
	buf.WriteString("Comment=Encrypted phone-to-desktop audio and microphone host\n")
	buf.WriteString("Icon=audio-input-microphone\n")
	buf.WriteString("Exec=" + execVal + "\n")
	buf.WriteString("Terminal=false\n")
	buf.WriteString("Categories=AudioVideo;Audio;Network;\n")
	buf.WriteString("StartupNotify=false\n")
	buf.WriteString("StartupWMClass=micdrop\n")
	buf.WriteString("X-GNOME-Autostart-enabled=true\n")
	return buf.Bytes(), nil
}

func desktopEntryLauncher(exePath string) ([]byte, error) {
	execVal, err := formatLinuxDesktopExec(exePath, "desktop")
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString("[Desktop Entry]\n")
	buf.WriteString("Type=Application\n")
	buf.WriteString("Version=1.0\n")
	buf.WriteString("Name=MicDrop\n")
	buf.WriteString("Comment=Encrypted phone-to-desktop audio and microphone host\n")
	buf.WriteString("Comment[es]=Host cifrado de audio y micrófono entre teléfono y escritorio\n")
	buf.WriteString("Comment[de]=Verschlüsselter Audio- und Mikrofon-Host zwischen Telefon und Desktop\n")
	buf.WriteString("Comment[ja]=スマートフォンとデスクトップ間の暗号化オーディオ・マイクホスト\n")
	buf.WriteString("Icon=audio-input-microphone\n")
	buf.WriteString("Exec=" + execVal + "\n")
	buf.WriteString("Terminal=false\n")
	buf.WriteString("Categories=AudioVideo;Audio;Network;\n")
	buf.WriteString("StartupNotify=true\n")
	buf.WriteString("StartupWMClass=micdrop\n")
	return buf.Bytes(), nil
}

func checkedDesktopDir(baseDir, subDir, label string) (string, string, error) {
	if !filepath.IsAbs(baseDir) {
		return "", "", errors.New(label + " base directory must be an absolute path")
	}
	if info, err := os.Lstat(baseDir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", "", errors.New(label + " base directory must not be a symbolic link")
	}
	dir := filepath.Join(baseDir, subDir)
	if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", "", errors.New(label + " directory must not be a symbolic link")
	}
	return dir, filepath.Join(dir, linuxDesktopEntryFilename), nil
}

func autostartPath(configDir string) (string, error) {
	_, entryPath, err := checkedDesktopDir(configDir, "autostart", "XDG autostart")
	return entryPath, err
}

func autostartEnabledAt(configDir, exePath string) (bool, error) {
	expected, err := desktopEntryAutostart(exePath)
	if err != nil {
		return false, err
	}
	entryPath, err := autostartPath(configDir)
	if err != nil {
		return false, err
	}
	info, err := os.Lstat(entryPath)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Size() > 16*1024 {
		return false, errors.New("invalid XDG autostart configuration file")
	}
	actual, err := os.ReadFile(entryPath)
	if err != nil {
		return false, err
	}
	return bytes.Equal(actual, expected), nil
}

func unescapeDesktopString(s string) string {
	return strings.ReplaceAll(s, `\\`, `\`)
}

func splitDesktopExec(execVal string) ([]string, error) {
	var tokens []string
	var current strings.Builder
	inQuote := false
	escaped := false
	for _, r := range execVal {
		if escaped {
			current.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if r == '"' {
			inQuote = !inQuote
			continue
		}
		if r == ' ' && !inQuote {
			if current.Len() > 0 {
				tokens = append(tokens, strings.ReplaceAll(current.String(), "%%", "%"))
				current.Reset()
			}
			continue
		}
		current.WriteRune(r)
	}
	if escaped || inQuote {
		return nil, errors.New("invalid XDG autostart configuration file")
	}
	if current.Len() > 0 {
		tokens = append(tokens, strings.ReplaceAll(current.String(), "%%", "%"))
	}
	return tokens, nil
}

func linuxAutostartExecutable(content []byte) (string, error) {
	for _, line := range strings.Split(string(content), "\n") {
		if !strings.HasPrefix(line, "Exec=") {
			continue
		}
		tokens, err := splitDesktopExec(unescapeDesktopString(strings.TrimPrefix(line, "Exec=")))
		if err != nil {
			return "", err
		}
		if len(tokens) >= 5 && tokens[0] == "/bin/sh" && tokens[1] == "-c" && tokens[3] == "sh" {
			return tokens[4], nil
		}
		if len(tokens) == 0 || tokens[0] == "" {
			return "", errors.New("invalid XDG autostart configuration file")
		}
		return tokens[0], nil
	}
	return "", errors.New("invalid XDG autostart configuration file")
}

// refreshMovedAutostartAt rewrites an XDG autostart entry whose recorded
// executable is gone after the user moves micdrop-host. A remaining copy keeps
// the existing entry.
func refreshMovedAutostartAt(configDir, exePath string) error {
	enabled, err := autostartEnabledAt(configDir, exePath)
	if err != nil || enabled {
		return err
	}
	entryPath, err := autostartPath(configDir)
	if err != nil {
		return err
	}
	info, err := os.Lstat(entryPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 16*1024 {
		return errors.New("invalid XDG autostart configuration file")
	}
	raw, err := os.ReadFile(entryPath)
	if err != nil {
		return err
	}
	recorded, err := linuxAutostartExecutable(raw)
	if err != nil || !path.IsAbs(recorded) {
		// Leave unrecognized or relative desktop entries untouched; autostartEnabledAt will report false.
		return nil
	}
	// A moved copy may only refresh an unchanged entry created by MicDrop.
	// Preserve disabled or edited entries even when the old copy is gone.
	expected, err := desktopEntryAutostart(recorded)
	if err != nil || !bytes.Equal(raw, expected) {
		return nil
	}
	if recorded == exePath {
		return nil
	}
	if _, err := os.Stat(recorded); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return setAutostartAt(configDir, exePath, true)
}

func writeDesktopEntryAt(dir, entryPath string, content []byte, yes bool, label string) error {
	if info, err := os.Lstat(entryPath); err == nil && !info.Mode().IsRegular() {
		return errors.New(label + " configuration must be a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !yes {
		err := os.Remove(entryPath)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".micdrop-desktop-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_ = tmp.Chmod(0600)
	writeErr := error(nil)
	if _, err := tmp.Write(content); err != nil {
		writeErr = err
	}
	syncErr := tmp.Sync()
	closeErr := tmp.Close()
	if writeErr != nil {
		return writeErr
	}
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), entryPath)
}

func setAutostartAt(configDir, exePath string, yes bool) error {
	dir, entryPath, err := checkedDesktopDir(configDir, "autostart", "XDG autostart")
	if err != nil {
		return err
	}
	var content []byte
	if yes {
		content, err = desktopEntryAutostart(exePath)
		if err != nil {
			return err
		}
	}
	return writeDesktopEntryAt(dir, entryPath, content, yes, "XDG autostart")
}

func setLauncherAt(dataDir, exePath string, yes bool) (string, error) {
	dir, entryPath, err := checkedDesktopDir(dataDir, "applications", "XDG applications")
	if err != nil {
		return "", err
	}
	var content []byte
	if yes {
		content, err = desktopEntryLauncher(exePath)
		if err != nil {
			return "", err
		}
	}
	if err := writeDesktopEntryAt(dir, entryPath, content, yes, "XDG desktop launcher"); err != nil {
		return "", err
	}
	return entryPath, nil
}
