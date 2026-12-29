// Package desktop owns the desktop host's preferences and lifecycle.
// It does not process audio, store credentials, or authorize phone capture.
package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"
)

// DeviceAudioState stores independent server-side mute/deafen flags for one paired phone.
type DeviceAudioState struct {
	Muted    bool `json:"muted,omitempty"`
	Deafened bool `json:"deafened,omitempty"`
}

const maxSavedDeviceAudio = 64

// JSON can expand a byte in an endpoint or interface name to six bytes.
// Allow all three names, the address and 64 pairs of saved audio flags.
const maxSettingsBytes = 32 * 1024

type Settings struct {
	Version          int                         `json:"version"`
	Interface        string                      `json:"interface"`
	AddressHint      string                      `json:"address_hint"`
	Port             int                         `json:"port"`
	CaptureDevice    string                      `json:"capture_device"`
	MicrophoneDevice string                      `json:"microphone_device"`
	Remote           bool                        `json:"remote"`
	Notifications    bool                        `json:"notifications"`
	SaveLogs         bool                        `json:"save_logs"`
	LogRetention     int                         `json:"log_retention"`
	CheckUpdates     bool                        `json:"check_updates"`
	DeviceAudio      map[string]DeviceAudioState `json:"device_audio,omitempty"`
}

func isValidDeviceKey(key string) bool {
	if len(key) != 64 {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func normalizeDeviceAudio(src map[string]DeviceAudioState) map[string]DeviceAudioState {
	var out map[string]DeviceAudioState
	for key, state := range src {
		if !state.Muted && !state.Deafened {
			continue
		}
		if out == nil {
			out = make(map[string]DeviceAudioState, len(src))
		}
		out[key] = state
	}
	return out
}

// Clone returns a copy whose DeviceAudio map is independent of the receiver.
func (s Settings) Clone() Settings {
	s.DeviceAudio = normalizeDeviceAudio(s.DeviceAudio)
	return s
}

// Equal reports whether two Settings hold the same persisted configuration,
// treating nil, empty, and all-false DeviceAudio maps as equivalent.
func (s Settings) Equal(other Settings) bool {
	return s.Version == other.Version &&
		s.Interface == other.Interface &&
		s.AddressHint == other.AddressHint &&
		s.Port == other.Port &&
		s.CaptureDevice == other.CaptureDevice &&
		s.MicrophoneDevice == other.MicrophoneDevice &&
		s.Remote == other.Remote &&
		s.Notifications == other.Notifications &&
		s.SaveLogs == other.SaveLogs &&
		s.LogRetention == other.LogRetention &&
		s.CheckUpdates == other.CheckUpdates &&
		maps.Equal(normalizeDeviceAudio(s.DeviceAudio), normalizeDeviceAudio(other.DeviceAudio))
}

// SetDeviceAudio updates one paired phone's persisted mute/deafen state,
// omitting entries when both flags are false.
func (s *Settings) SetDeviceAudio(key string, state DeviceAudioState) {
	if !state.Muted && !state.Deafened {
		delete(s.DeviceAudio, key)
		if len(s.DeviceAudio) == 0 {
			s.DeviceAudio = nil
		}
		return
	}
	if s.DeviceAudio == nil {
		s.DeviceAudio = make(map[string]DeviceAudioState)
	}
	s.DeviceAudio[key] = state
}

func Defaults() Settings {
	return Settings{Version: 1, Port: 9844, Notifications: true, SaveLogs: true, CheckUpdates: true}
}

func userDataRootForOS(goos string) (string, error) {
	if goos == "windows" {
		return os.UserCacheDir() // %LOCALAPPDATA% on Windows, not the executable directory.
	}
	return os.UserConfigDir() // ~/Library/Application Support on macOS; $XDG_CONFIG_HOME (~/.config) on Linux.
}

func Directory() (string, error) {
	base, err := userDataRootForOS(runtime.GOOS)
	if err != nil || base == "" || !filepath.IsAbs(base) {
		return "", errors.New("user data directory is unavailable")
	}
	return filepath.Join(base, "MicDrop"), nil
}

func validLogRetention(limit int) bool {
	return limit >= 0 && limit <= 10000
}

func parseLogRetention(text string) (int, error) {
	limit, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || !validLogRetention(limit) {
		return 0, errors.New("enter a connection log limit from 0 to 10000; 0 keeps all")
	}
	return limit, nil
}

func (s Settings) Validate() error {
	if s.Version != 1 {
		return errors.New("unsupported desktop settings version; the existing file was not replaced")
	}
	if s.Port < 1 || s.Port > 65535 {
		return errors.New("LAN port must be between 1 and 65535")
	}
	if !validLogRetention(s.LogRetention) {
		return errors.New("keep between 1 and 10000 connection logs, or use 0 to keep all")
	}
	for _, text := range []string{s.Interface, s.AddressHint, s.CaptureDevice, s.MicrophoneDevice} {
		if len(text) > 1023 || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
			return errors.New("invalid desktop setting")
		}
	}
	if s.AddressHint != "" {
		ip := net.ParseIP(s.AddressHint)
		if ip == nil || ip.To4() == nil || !ip.IsPrivate() {
			return errors.New("select a private IPv4 network address")
		}
	}
	if len(s.DeviceAudio) > maxSavedDeviceAudio {
		return errors.New("too many saved device audio entries")
	}
	for key := range s.DeviceAudio {
		if !isValidDeviceKey(key) {
			return errors.New("invalid saved device audio key")
		}
	}
	return nil
}

func LoadSettings(directory string) (Settings, error) {
	root, err := os.OpenRoot(directory)
	if errors.Is(err, os.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Settings{}, err
	}
	defer root.Close()
	info, err := root.Lstat("desktop-v1.json")
	if errors.Is(err, os.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Settings{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSettingsBytes {
		return Settings{}, errors.New("invalid desktop settings file")
	}
	file, err := root.Open("desktop-v1.json")
	if errors.Is(err, os.ErrNotExist) {
		return Defaults(), nil
	}
	if err != nil {
		return Settings{}, err
	}
	defer file.Close()
	finfo, err := file.Stat()
	if err != nil || !finfo.Mode().IsRegular() || finfo.Size() > maxSettingsBytes {
		return Settings{}, errors.New("invalid desktop settings file")
	}
	s := Settings{SaveLogs: true, CheckUpdates: true} // Only new fields get migration defaults.
	input := &io.LimitedReader{R: file, N: maxSettingsBytes + 1}
	decoder := json.NewDecoder(input)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&s); err != nil {
		return Settings{}, fmt.Errorf("cannot read desktop settings: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF || input.N == 0 {
		return Settings{}, errors.New("invalid trailing desktop settings")
	}
	if err := s.Validate(); err != nil {
		return Settings{}, err
	}
	return s.Clone(), nil
}

func SaveSettings(directory string, s Settings) error {
	s = s.Clone()
	if err := s.Validate(); err != nil {
		return err
	}
	if !filepath.IsAbs(directory) {
		return errors.New("desktop settings require an absolute directory")
	}
	// Never replace working preferences with a file this app cannot reload.
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > maxSettingsBytes {
		return errors.New("desktop settings exceed the file size limit")
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	path := filepath.Join(directory, "desktop-v1.json")
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return errors.New("desktop settings must be a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := os.CreateTemp(directory, ".desktop-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	syncErr := file.Sync()
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	return replaceSettings(file.Name(), path)
}

type Network struct{ Interface, Address string }

func (n Network) Label() string { return n.Interface + " — " + n.Address }

func Networks() ([]Network, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var result []Network
	for _, adapter := range interfaces {
		if adapter.Flags&net.FlagUp == 0 || adapter.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := adapter.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			ip, _, err := net.ParseCIDR(address.String())
			if err == nil && ip.To4() != nil && ip.IsPrivate() {
				result = append(result, Network{adapter.Name, ip.String()})
			}
		}
	}
	return result, nil
}

// ResolveNetwork follows DHCP changes on the explicitly selected adapter only.
// A missing adapter or ambiguous replacement never selects a VPN/VM interface.
func ResolveNetwork(s Settings, networks []Network) (Network, error) {
	if s.Interface == "" {
		return Network{}, errors.New("No network adapter selected. In Connection, click Refresh network and choose your LAN adapter.")
	}
	var matches []Network
	for _, n := range networks {
		if n.Interface != s.Interface {
			continue
		}
		if n.Address == s.AddressHint {
			return n, nil
		}
		matches = append(matches, n)
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return Network{}, errors.New("The adapter has several addresses. In Connection, click Refresh network and choose its LAN address.")
	}
	return Network{}, errors.New("The network adapter is unavailable. Reconnect it, then click Refresh network in Connection.")
}

type AudioDevice struct {
	ID, Name string
	Default  bool
}

type audioSelectionError struct {
	cause, whileRunning string
}

func (e *audioSelectionError) Error() string { return e.cause }

// SessionSetupMessage is for the desktop after a phone fails to connect.
// Audio controls are locked while the host serves other phones. The last
// error remains visible after Stop and Refresh, even if a device came back.
// Startup checks and the CLI use the ordinary error instead.
func SessionSetupMessage(err error) string {
	var selection *audioSelectionError
	if errors.As(err, &selection) {
		return selection.whileRunning
	}
	return err.Error()
}

func ValidateDevices(s Settings, devices []AudioDevice) error {
	_, err := resolveDevices(s, devices, true, true)
	return err
}

// ResolveSessionCapture requires only the endpoints this offer will open.
// Other phones may still use either endpoint, so always check for feedback
// against both selections, including the current default.
func ResolveSessionCapture(s Settings, devices []AudioDevice, loopback, microphoneReturn bool) (string, error) {
	id, err := resolveDevices(s, devices, loopback, microphoneReturn)
	if !loopback {
		return s.CaptureDevice, err
	}
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", &audioSelectionError{
			cause:        "no default audio output is available; select an output and reconnect",
			whileRunning: "No default output was found. Set one on this computer, then reconnect.",
		}
	}
	return id, nil
}

func (s Settings) feedbackLoop(capture string) bool {
	return s.MicrophoneDevice != "" && capture == s.MicrophoneDevice
}

func resolveDevices(s Settings, devices []AudioDevice, loopback, microphoneReturn bool) (string, error) {
	for _, selection := range []struct {
		id, name, label string
		required        bool
	}{
		{s.CaptureDevice, "desktop audio output", "Desktop audio source", loopback},
		{s.MicrophoneDevice, "microphone return destination", "Phone microphone destination", microphoneReturn},
	} {
		if !selection.required || selection.id == "" {
			continue
		}
		found := false
		for _, d := range devices {
			if d.ID == selection.id {
				found = true
				break
			}
		}
		if !found {
			return "", &audioSelectionError{
				cause:        fmt.Sprintf("the selected %s is unavailable; refresh and explicitly select a replacement", selection.name),
				whileRunning: selection.label + " was missing. Restore it or Stop host (if running) → Audio → Refresh devices.",
			}
		}
	}
	capture := s.CaptureDevice
	if capture == "" {
		for _, d := range devices {
			if d.Default {
				capture = d.ID
				break
			}
		}
	}
	if s.feedbackLoop(capture) {
		hint := "To avoid feedback, Stop host if running, then choose different devices in Audio."
		if s.CaptureDevice == "" {
			hint = "To avoid feedback, change this computer’s default output, then reconnect from the phone."
		}
		return "", &audioSelectionError{
			cause:        "desktop capture and microphone return must use different endpoints to avoid a feedback loop",
			whileRunning: hint,
		}
	}
	if len(s.DeviceAudio) > maxSavedDeviceAudio {
		return "", errors.New("too many saved device audio entries")
	}
	for key := range s.DeviceAudio {
		if !isValidDeviceKey(key) {
			return "", errors.New("invalid saved device audio key")
		}
	}
	return capture, nil
}
