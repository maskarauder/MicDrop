package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maskarauder/MicDrop/internal/desktop"
	"github.com/maskarauder/MicDrop/internal/i18n"
	"github.com/maskarauder/MicDrop/internal/pairing"
	"github.com/maskarauder/MicDrop/internal/session"
	"github.com/maskarauder/MicDrop/internal/updater"
	windowsaudio "github.com/maskarauder/MicDrop/native/platform/windows"
)

type desktopStream struct {
	Commands    <-chan desktop.Command
	Emit        func(desktop.Event)
	DeviceAudio map[string]session.HostAudioState
	Interface   string
}

func (d *desktopStream) emit(event desktop.Event) {
	if d != nil {
		d.Emit(event)
	}
}
func (d *desktopStream) phones(manager *pairing.Manager) {
	if d == nil {
		return
	}
	var phones []desktop.Phone
	for _, p := range manager.Devices() {
		phones = append(phones, desktop.Phone{Name: p.Label, Key: p.Fingerprint})
	}
	d.emit(desktop.Event{Kind: "phones", Phones: phones})
}
func (d *desktopStream) dispatchCommand(command desktop.Command, dispatcher *deviceCommandDispatcher, manager *pairing.Manager, control *session.Host, host string, port int, format func(string) string) {
	if dispatcher != nil {
		switch command.Action {
		case "device_audio", "phone_settings":
			dispatcher.Submit(command)
			return
		case "revoke":
			dispatcher.Cancel(command.Value)
		}
	}
	d.command(command, manager, control, host, port, format)
}
func (d *desktopStream) command(command desktop.Command, manager *pairing.Manager, control *session.Host, host string, port int, format func(string) string) {
	var err error
	switch command.Action {
	case "phone_settings":
		var id string
		if command.Settings == nil {
			err = errors.New(i18n.T("errors.no_settings_changes"))
		} else {
			id, err = control.QueuePhoneSettings(command.Value, command.Session, *command.Settings)
		}
		if err != nil {
			d.emit(desktop.Event{Kind: "phone_settings_error", PhoneKey: command.Value, Session: command.Session, Message: err.Error()})
		} else {
			d.emit(desktop.Event{Kind: "phone_settings_queued", PhoneKey: command.Value, Session: command.Session, SettingsCommandID: id})
		}
		return
	case "device_audio":
		if command.Value == "" || command.Audio == nil {
			err = errors.New("no device audio state was supplied")
			d.emit(desktop.Event{Kind: "device_audio", PhoneKey: command.Value, RequestID: command.RequestID, Message: err.Error()})
			return
		}
		muted, deafened := &command.Audio.Muted, &command.Audio.Deafened
		switch command.AudioOnly {
		case desktop.MuteOnly:
			deafened = nil
		case desktop.DeafenOnly:
			muted = nil
		}
		res, applyErr := control.UpdateHostAudio(command.Value, muted, deafened)
		if res.Stale {
			return
		}
		synced := desktop.DeviceAudioState{Muted: res.Applied.Muted, Deafened: res.Applied.Deafened}
		if applyErr != nil {
			d.emit(desktop.Event{Kind: "device_audio", PhoneKey: command.Value, RequestID: command.RequestID, Audio: &synced, Message: applyErr.Error()})
			return
		}
		d.emit(desktop.Event{Kind: "device_audio", PhoneKey: command.Value, RequestID: command.RequestID, Audio: &synced})
		return
	case "pair":
		var invitation pairing.Invitation
		var windowID uint64
		invitation, windowID, err = manager.OpenIfCurrent(host, port, command.WindowID, command.Value)
		if errors.Is(err, pairing.ErrRequest) {
			return // A newer code or phone request already has its own UI update.
		}
		if err == nil {
			link := invitation.Link()
			if format != nil {
				link = format(link)
			}
			d.emit(desktop.Event{Kind: "invitation", Link: link, Expires: time.Unix(invitation.ExpiresAt, 0), WindowID: windowID})
		}
	case "approve":
		err = manager.Approve(command.Value)
		if errors.Is(err, pairing.ErrDeviceLimit) {
			// The manager is authoritative if the displayed list was stale.
			err = errors.New(i18n.T("phones.list_full"))
		} else if err == nil {
			d.emit(desktop.Event{Kind: "pairing_closed", Message: i18n.T("phones.approved")})
		}
	case "reject":
		err = manager.Reject(command.Value)
		if err == nil {
			d.emit(desktop.Event{Kind: "pairing_closed", Message: i18n.T("phones.rejected")})
		}
	case "revoke":
		err = manager.Revoke(command.Value)
		control.Revoke(command.Value) // Persistence failure also fails closed.
		if err == nil {
			d.emit(desktop.Event{Kind: "pairing_closed", Message: i18n.T("phones.removed")})
		}
	default:
		err = errors.New("unknown desktop operation")
	}
	// A grant write can fail during verification after file replacement.
	// The manager has disabled all authorization and its old list may no
	// longer describe the disk. Do not publish that list as a saved result.
	if (command.Action == "approve" || command.Action == "revoke") && errors.Is(err, pairing.ErrState) {
		d.emit(desktop.Event{Kind: "pairing_failed"})
		return
	}
	if err != nil {
		event := desktop.Event{Kind: "message", Message: err.Error()}
		if command.Action == "approve" || command.Action == "reject" {
			event.Kind, event.Pending.ID = "pairing_error", command.Value
		}
		d.emit(event)
	}
	d.phones(manager)
}

func runDesktop(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("desktop", flag.ContinueOnError)
	flags.SetOutput(stderr)
	background := flags.Bool("background", false, "start the saved host in the notification area")
	installLauncher := flags.Bool("install-launcher", false, "install XDG application launcher entry (Linux)")
	uninstallLauncher := flags.Bool("uninstall-launcher", false, "remove XDG application launcher entry (Linux)")
	if flags.Parse(args) != nil || flags.NArg() != 0 {
		return 2
	}
	if (*installLauncher && *uninstallLauncher) || ((*installLauncher || *uninstallLauncher) && *background) {
		fmt.Fprintln(stderr, "desktop --install-launcher, --uninstall-launcher, and --background cannot be combined")
		return 2
	}
	if *installLauncher {
		path, err := desktop.InstallLauncher()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "Installed desktop launcher %s\n", path)
		return 0
	}
	if *uninstallLauncher {
		path, err := desktop.UninstallLauncher()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		fmt.Fprintf(stdout, "Removed desktop launcher %s\n", path)
		return 0
	}
	directory, err := desktop.Directory()
	if err == nil {
		err = desktop.Run(desktopBackend(directory), directory, *background)
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		desktop.ShowError(err)
		return 1
	}
	return 0
}

func desktopAudioDevices() ([]desktop.AudioDevice, error) {
	devices, err := windowsaudio.Devices()
	if err != nil {
		return nil, err
	}
	result := make([]desktop.AudioDevice, 0, len(devices))
	for _, d := range devices {
		result = append(result, desktop.AudioDevice{ID: d.ID, Name: d.Name, Default: d.DefaultMultimedia})
	}
	return result, nil
}

func checkDesktopRoutes(ctx context.Context, settings desktop.Settings,
	listNetworks func() ([]desktop.Network, error), listDevices func() ([]desktop.AudioDevice, error)) (desktop.Network, error) {
	if err := ctx.Err(); err != nil {
		return desktop.Network{}, err
	}
	networks, err := listNetworks()
	// Inventories are synchronous. If Stop arrived during a call, let the
	// host finish shutting down without entering the next native operation.
	if stopped := ctx.Err(); stopped != nil {
		return desktop.Network{}, stopped
	}
	if err != nil {
		return desktop.Network{}, err
	}
	network, err := desktop.ResolveNetwork(settings, networks)
	if err != nil {
		return desktop.Network{}, err
	}
	devices, err := listDevices()
	if stopped := ctx.Err(); stopped != nil {
		return desktop.Network{}, stopped
	}
	if err != nil {
		return desktop.Network{}, err
	}
	if err = desktop.ValidateDevices(settings, devices); err != nil {
		return desktop.Network{}, err
	}
	return network, nil
}

func desktopBackend(directory string) desktop.Backend {
	updateClient := updater.NewClient(directory)
	return desktop.Backend{
		CheckUpdate:   updateClient.Check,
		InstallUpdate: updateClient.DownloadAndInstall,
		CanInstall:    updater.CanInstall(),
		Run: func(ctx context.Context, settings desktop.Settings, commands <-chan desktop.Command, emit func(desktop.Event)) error {
			network, err := checkDesktopRoutes(ctx, settings, desktop.Networks, desktopAudioDevices)
			if err != nil {
				return err
			}
			args := []string{"--paired", "--host", network.Address, "--port", strconv.Itoa(settings.Port), "--log-dir", filepath.Join(directory, "logs")}
			args = append(args, "--log-retention", strconv.Itoa(settings.LogRetention))
			if !settings.SaveLogs {
				args = append(args, "--no-log")
			}
			if settings.CaptureDevice != "" {
				args = append(args, "--device", settings.CaptureDevice)
			}
			if settings.MicrophoneDevice != "" {
				args = append(args, "--microphone-device", settings.MicrophoneDevice)
			}
			if settings.Remote {
				args = append(args, "--remote")
			}
			var initialAudio map[string]session.HostAudioState
			if len(settings.DeviceAudio) > 0 {
				initialAudio = make(map[string]session.HostAudioState, len(settings.DeviceAudio))
				for key, audio := range settings.DeviceAudio {
					if audio.Muted || audio.Deafened {
						initialAudio[key] = session.HostAudioState{Muted: audio.Muted, Deafened: audio.Deafened}
					}
				}
			}
			output := &desktopErrors{}
			code := runStreamControlled(ctx, args, io.Discard, output, &desktopStream{
				Commands: commands, Emit: emit, DeviceAudio: initialAudio, Interface: network.Interface,
			})
			if code != 0 {
				return errors.New(i18n.Tf("errors.host_stopped", "err", strings.TrimSpace(output.String())))
			}
			return nil
		},
		Devices: desktopAudioDevices,
		RemoteStatus: func() (string, error) {
			c, err := loadRemote("")
			if err != nil {
				return i18n.T("connection.no_remote"), err
			}
			suffix := ""
			if c.ForceRelay {
				suffix = i18n.T("connection.force_relay_suffix")
			}
			return c.URL + suffix, nil
		},
		ImportRemote: func(path string) error {
			output := &desktopErrors{}
			if runRemote([]string{"import", "--config", path}, io.Discard, output) != 0 {
				return errors.New(strings.TrimSpace(output.String()))
			}
			return nil
		},
		ForgetRemote: func() error {
			output := &desktopErrors{}
			if runRemote([]string{"forget"}, io.Discard, output) != 0 {
				return errors.New(strings.TrimSpace(output.String()))
			}
			return nil
		},
	}
}

// The UI displays bounded stderr only. stdout contains private invitations and
// goes to io.Discard; a GUI must never scrape console text to drive authorization.
type desktopErrors struct {
	mu   sync.Mutex
	text string
}

func (e *desktopErrors) Write(p []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.text += string(p)
	if len(e.text) > 8192 {
		e.text = e.text[len(e.text)-8192:]
	}
	return len(p), nil
}

func (e *desktopErrors) String() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.text
}
