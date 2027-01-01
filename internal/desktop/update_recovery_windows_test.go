// SPDX-License-Identifier: MPL-2.0
//go:build windows

package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/maskarauder/MicDrop/internal/updater"
	"golang.org/x/sys/windows"
)

// failedInstall is a window without native controls whose host is running and
// whose installer blocks until the test lets it fail. The test goroutine plays
// the UI thread: it calls the window's own handlers and failedUpdate, the part
// of a tick that deals with a failed install.
type failedInstall struct {
	t        *testing.T
	u        *desktopWindow
	runs     chan Settings // Settings of every host run, in order.
	crash    chan error    // Makes the running host fail on its own.
	cleanup  chan struct{} // Closed to let a stopping host finish.
	outcomes chan error    // How the running install ends.
	resume   atomic.Bool   // What the installer heard about the host when setup was due.
	failure  error
}

func newFailedInstall(t *testing.T) *failedInstall {
	t.Helper()
	f := &failedInstall{t: t, runs: make(chan Settings, 8), crash: make(chan error), cleanup: make(chan struct{}),
		outcomes: make(chan error), failure: errors.New("installer signature did not match")}
	controller := NewController(Backend{Run: func(ctx context.Context, s Settings, _ <-chan Command, emit func(Event)) error {
		f.runs <- s
		emit(Event{Kind: "ready"})
		select {
		case err := <-f.crash:
			return err
		case <-ctx.Done():
		}
		<-f.cleanup
		return nil
	}})
	updates := offering(Backend{CanInstall: true, InstallUpdate: func(ctx context.Context, _ updater.Release, resumeHost func() bool, _ func(string)) error {
		select {
		case err := <-f.outcomes:
			f.resume.Store(resumeHost()) // The real installer asks as it starts setup.
			return err
		case <-ctx.Done(): // Exit cancels a running install.
			return ctx.Err()
		}
	}})
	f.u = &desktopWindow{controller: controller, updates: updates, settings: Defaults(), directory: t.TempDir()}
	t.Cleanup(func() {
		updates.Close()
		f.finishCleanup()
		select {
		case <-controller.Stop():
		case <-time.After(2 * time.Second):
			t.Error("host did not stop")
		}
	})
	if err := controller.Start(f.u.settings); err != nil {
		t.Fatal(err)
	}
	f.nextRun(f.u.settings.Port)
	return f
}

func (f *failedInstall) finishCleanup() {
	select {
	case <-f.cleanup:
	default:
		close(f.cleanup)
	}
}

func (f *failedInstall) phase() string { return f.u.controller.Snapshot().Phase }

func (f *failedInstall) await(what string, ok func() bool) {
	f.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			f.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// nextRun waits for the host to start again and checks the port it was given.
func (f *failedInstall) nextRun(port int) {
	f.t.Helper()
	select {
	case s := <-f.runs:
		if s.Port != port {
			f.t.Fatalf("host started on port %d, want %d", s.Port, port)
		}
	case <-time.After(2 * time.Second):
		f.t.Fatalf("host did not start on port %d", port)
	}
	f.await("the host to be ready", func() bool { return f.phase() == "ready" })
}

// confirmInstall is what the Install update handler does once the user has
// answered Yes.
func (f *failedInstall) confirmInstall() {
	f.t.Helper()
	if err := f.u.installUpdate(testUpdateRelease()); err != nil {
		f.t.Fatal("the install did not start", err)
	}
}

// A phone can start between the last idle snapshot and stopping the host.
// Replay that order synchronously with the real controller and no installer.
func TestInstallGuardAtHostStop(t *testing.T) {
	for _, stage := range []string{"connecting", "connected", "unlisted", "withdrawn"} {
		t.Run(stage, func(t *testing.T) {
			f := newFailedInstall(t)
			c := f.u.controller
			rel := *f.u.updates.Snapshot().Available
			before := c.Snapshot()
			if before.HasActiveSession() || before.Phase != "ready" {
				t.Fatal("expected idle host before confirmation")
			}
			want := errActivePhone
			if stage == "withdrawn" {
				rel.Version = "0.1.1"
				want = errUpdateChanged
			} else {
				if stage == "unlisted" {
					c.publish(1, Event{Kind: "phones"})
				}
				c.publish(1, Event{Kind: "session_begin", Session: 5, PhoneKey: "phone"})
				if stage == "connected" {
					c.publish(1, Event{Kind: "session_status", Session: 5, State: stage})
				}
			}
			if err := f.u.installUpdate(rel); !errors.Is(err, want) {
				t.Fatalf("install = %v, want %v", err, want)
			}
			got := c.Snapshot()
			if got.Phase != "ready" || got.HasActiveSession() != (stage != "withdrawn") ||
				f.u.updates.Snapshot().Installing || f.u.resumeHost.Load() != nil {
				t.Fatalf("install interrupted %s: phase=%s session=%t installing=%t", stage, got.Phase, got.HasActiveSession(), f.u.updates.Snapshot().Installing)
			}
		})
	}
}

func (f *failedInstall) stopped() {
	f.t.Helper()
	f.finishCleanup()
	f.await("the host to stop", func() bool { return f.phase() == "stopped" })
}

// settled lets a stopping host finish; a host the user started again stays up.
func (f *failedInstall) settled() {
	f.t.Helper()
	f.finishCleanup()
	f.await("the host to settle", func() bool { return f.phase() != "stopping" })
}

// failInstall ends the running install with err, if one is still running.
func (f *failedInstall) failInstall(err error) {
	f.t.Helper()
	if f.u.updates.Snapshot().Installing {
		select {
		case f.outcomes <- err:
		case <-f.u.updates.ctx.Done(): // Exit cancelled it.
		}
	}
	f.await("the install to end", func() bool { return !f.u.updates.Snapshot().Installing })
}

// noRun fails if the host starts although nothing asked it to.
func (f *failedInstall) noRun() {
	f.t.Helper()
	for range 3 {
		if err := f.u.failedUpdate(); err != nil {
			f.t.Fatalf("the failure was reported twice: %v", err)
		}
	}
	select {
	case s := <-f.runs:
		f.t.Fatalf("host started again on port %d", s.Port)
	case <-time.After(50 * time.Millisecond):
	}
	if f.u.resumeHost.Load() != nil && !f.u.closing {
		f.t.Fatal("a restart is still pending")
	}
}

// Mute and Deafen can be pressed while the host is stopped for an install.
// They are saved at once and are no reason to leave the host stopped after a
// failure, and the host that comes back keeps them.
func TestFailedInstallKeepsMuteAndDeafenFromTheMeantime(t *testing.T) {
	muted, deafened := strings.Repeat("a1", 32), strings.Repeat("b2", 32)
	f := newFailedInstall(t)
	f.confirmInstall()
	f.stopped()
	// What toggleDeviceAudio does while the host is stopped.
	for key, audio := range map[string]DeviceAudioState{muted: {Muted: true}, deafened: {Deafened: true}} {
		next := f.u.settings.Clone()
		next.SetDeviceAudio(key, audio)
		if err := SaveSettings(f.u.directory, next); err != nil {
			t.Fatal(err)
		}
		f.u.settings = next
		f.u.controller.SyncDeviceAudio(key, audio)
	}
	f.failInstall(f.failure)
	if !f.resume.Load() {
		t.Fatal("Mute and Deafen canceled setup's restart")
	}
	if err := f.u.failedUpdate(); !errors.Is(err, f.failure) {
		t.Fatalf("the failure was not reported: %v", err)
	}
	select {
	case s := <-f.runs:
		if !s.DeviceAudio[muted].Muted || !s.DeviceAudio[deafened].Deafened || len(s.DeviceAudio) != 2 {
			t.Fatalf("the host came back with mute and deafen %+v", s.DeviceAudio)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the host did not come back")
	}
	f.await("the host to be ready", func() bool { return f.phase() == "ready" })
	f.noRun()
}

func TestConfirmedDeviceAudioPersistsBeforeTickOnStopExitCrashAndUpdate(t *testing.T) {
	phoneKey := strings.Repeat("c3", 32)
	makeFixture := func(t *testing.T) (*failedInstall, func(Event), chan Command) {
		t.Helper()
		cmds := make(chan Command, 8)
		var emitFn atomic.Pointer[func(Event)]
		f := &failedInstall{
			t:        t,
			runs:     make(chan Settings, 8),
			crash:    make(chan error, 1),
			cleanup:  make(chan struct{}),
			outcomes: make(chan error, 1),
			failure:  errors.New("installer failed"),
		}
		controller := NewController(Backend{Run: func(ctx context.Context, s Settings, ch <-chan Command, send func(Event)) error {
			emitFn.Store(&send)
			f.runs <- s
			send(Event{Kind: "ready"})
			send(Event{Kind: "phones", Phones: []Phone{{Key: phoneKey, Name: "Phone"}}})
			send(Event{Kind: "session_begin", Session: 1, PhoneKey: phoneKey})
			send(Event{Kind: "session_status", Session: 1, State: "connected"})
			for {
				select {
				case cmd := <-ch:
					cmds <- cmd
				case err := <-f.crash:
					return err
				case <-ctx.Done():
					<-f.cleanup
					return nil
				}
			}
		}})
		updates := offering(Backend{CanInstall: true, InstallUpdate: func(ctx context.Context, _ updater.Release, resumeHost func() bool, _ func(string)) error {
			select {
			case err := <-f.outcomes:
				f.resume.Store(resumeHost())
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		}})
		f.u = &desktopWindow{controller: controller, updates: updates, settings: Defaults(), directory: t.TempDir()}
		t.Cleanup(func() {
			updates.Close()
			f.finishCleanup()
			select {
			case <-controller.Stop():
			case <-time.After(2 * time.Second):
				t.Error("host did not stop")
			}
		})
		if err := controller.Start(f.u.settings); err != nil {
			t.Fatal(err)
		}
		f.nextRun(f.u.settings.Port)
		f.await("phone connected", func() bool {
			snap := controller.Snapshot()
			return snap.Phase == "ready" && snap.PhonesLoaded && len(snap.Connections) == 1 && snap.Connections[0].Session == 1
		})
		emit := func(e Event) { (*emitFn.Load())(e) }
		return f, emit, cmds
	}

	confirmLiveAudio := func(t *testing.T, f *failedInstall, emit func(Event), cmds chan Command, audio DeviceAudioState) {
		t.Helper()
		a := audio
		if err := f.u.controller.Command(Command{Action: "device_audio", Value: phoneKey, Audio: &a}); err != nil {
			t.Fatal(err)
		}
		cmd := <-cmds
		emit(Event{Kind: "device_audio", PhoneKey: phoneKey, RequestID: cmd.RequestID, Audio: &a})
		f.await("device_audio confirmed in controller", func() bool {
			for _, row := range f.u.controller.Snapshot().Connections {
				if row.Key == phoneKey {
					return !row.HostAudioPending && row.HostMuted == audio.Muted && row.HostDeafened == audio.Deafened
				}
			}
			return false
		})
	}

	t.Run("stop_before_tick", func(t *testing.T) {
		f, emit, cmds := makeFixture(t)
		want := DeviceAudioState{Muted: true}
		confirmLiveAudio(t, f, emit, cmds, want)
		// Call action(idStop) without any intermediate tick().
		f.u.action(idStop)
		f.finishCleanup()
		f.stopped()
		saved, err := LoadSettings(f.u.directory)
		if err != nil {
			t.Fatal(err)
		}
		if saved.DeviceAudio[phoneKey] != want || f.u.settings.DeviceAudio[phoneKey] != want {
			t.Fatalf("after immediate Stop: disk=%+v mem=%+v, want %+v", saved.DeviceAudio[phoneKey], f.u.settings.DeviceAudio[phoneKey], want)
		}
	})

	t.Run("exit_before_tick", func(t *testing.T) {
		f, emit, cmds := makeFixture(t)
		want := DeviceAudioState{Deafened: true}
		confirmLiveAudio(t, f, emit, cmds, want)
		f.u.action(idExit)
		f.finishCleanup()
		f.stopped()
		saved, err := LoadSettings(f.u.directory)
		if err != nil {
			t.Fatal(err)
		}
		if saved.DeviceAudio[phoneKey] != want || f.u.settings.DeviceAudio[phoneKey] != want {
			t.Fatalf("after immediate Exit: disk=%+v mem=%+v, want %+v", saved.DeviceAudio[phoneKey], f.u.settings.DeviceAudio[phoneKey], want)
		}
	})

	t.Run("stop_for_update_before_tick", func(t *testing.T) {
		f, emit, cmds := makeFixture(t)
		want := DeviceAudioState{Muted: true, Deafened: true}
		confirmLiveAudio(t, f, emit, cmds, want)
		emit(Event{Kind: "session_end", Session: 1, Message: "receiver_stop"})
		f.confirmInstall()
		f.finishCleanup()
		f.stopped()
		f.failInstall(f.failure)
		if err := f.u.failedUpdate(); !errors.Is(err, f.failure) {
			t.Fatalf("failedUpdate = %v, want %v", err, f.failure)
		}
		select {
		case s := <-f.runs:
			if s.DeviceAudio[phoneKey] != want {
				t.Fatalf("restarted host after failed update got %+v, want %+v", s.DeviceAudio[phoneKey], want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("host did not restart after failed update")
		}
	})

	t.Run("settings_unwritable_during_failed_install", func(t *testing.T) {
		f, emit, cmds := makeFixture(t)
		// A non-regular destination reliably blocks replacement, even as root.
		path := filepath.Join(f.u.directory, "desktop-v1.json")
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		want := DeviceAudioState{Muted: true, Deafened: true}
		confirmLiveAudio(t, f, emit, cmds, want)
		emit(Event{Kind: "session_end", Session: 1, Message: "receiver_stop"})
		f.confirmInstall()
		f.stopped()
		f.failInstall(f.failure)
		if err := f.u.failedUpdate(); !errors.Is(err, f.failure) {
			t.Fatalf("failedUpdate = %v, want %v", err, f.failure)
		}
		select {
		case s := <-f.runs:
			if got := s.DeviceAudio[phoneKey]; got != want {
				t.Fatalf("failed update restarted with stale audio %+v, want %+v", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("host did not restart after failed update")
		}
	})

	t.Run("host_crash_before_tick", func(t *testing.T) {
		f, emit, cmds := makeFixture(t)
		want := DeviceAudioState{Muted: true}
		confirmLiveAudio(t, f, emit, cmds, want)
		f.crash <- errors.New("unexpected host exit")
		f.stopped()
		f.u.syncConfirmedDeviceAudio(f.u.controller.Snapshot())
		saved, err := LoadSettings(f.u.directory)
		if err != nil {
			t.Fatal(err)
		}
		if saved.DeviceAudio[phoneKey] != want || f.u.settings.DeviceAudio[phoneKey] != want {
			t.Fatalf("after unexpected host exit: disk=%+v mem=%+v, want %+v", saved.DeviceAudio[phoneKey], f.u.settings.DeviceAudio[phoneKey], want)
		}
	})
}

// A host stopped for Install update comes back when the installer never
// starts, but a Stop, Start, Save or Exit after the install began is the newer
// choice. TestFailedInstallLeavesAStopThatWasUnderWay has the Stop before it.
func TestFailedInstallPutsTheHostBackUnlessTheUserMovedOn(t *testing.T) {
	const saved = 9876
	original := Defaults().Port
	for _, tc := range []struct {
		name  string
		then  func(f *failedInstall)
		phase string // After the failure has been dealt with.
		quiet bool   // The window is closing: nothing is shown.
	}{
		{name: "nothing else happened", then: func(*failedInstall) {}, phase: "ready"},
		{name: "Stop", then: func(f *failedInstall) { f.u.action(idStop) }, phase: "stopped"},
		{name: "Save with another port", then: func(f *failedInstall) {
			f.stopped()
			s := f.u.settings
			s.Port = saved
			if err := f.u.saveSettings(s); err != nil {
				f.t.Fatal(err)
			}
		}, phase: "stopped"},
		{name: "Save without a change", then: func(f *failedInstall) {
			f.stopped()
			if err := f.u.saveSettings(f.u.settings); err != nil {
				f.t.Fatal(err)
			}
		}, phase: "stopped"},
		{name: "Save, Start and Stop", then: func(f *failedInstall) {
			f.stopped()
			s := f.u.settings
			s.Port = saved
			if err := f.u.saveSettings(s); err != nil {
				f.t.Fatal(err)
			}
			if err := f.u.controller.Start(f.u.settings); err != nil {
				f.t.Fatal(err)
			}
			f.nextRun(saved)
			f.u.action(idStop)
			f.stopped()
		}, phase: "stopped"},
		{name: "Start", then: func(f *failedInstall) {
			f.stopped()
			if err := f.u.saveSettings(f.u.settings); err != nil {
				f.t.Fatal(err)
			}
			if err := f.u.controller.Start(f.u.settings); err != nil {
				f.t.Fatal(err)
			}
			f.nextRun(original)
		}, phase: "ready"},
		{name: "Start, and that host fails on its own", then: func(f *failedInstall) {
			f.stopped()
			if err := f.u.saveSettings(f.u.settings); err != nil {
				f.t.Fatal(err)
			}
			if err := f.u.controller.Start(f.u.settings); err != nil {
				f.t.Fatal(err)
			}
			f.nextRun(original)
			f.crash <- errors.New("audio device lost")
			f.await("the host to fail", func() bool { return f.phase() == "stopped" })
		}, phase: "stopped"},
		{name: "Exit while the failure waits for the old host", then: func(f *failedInstall) {
			f.failInstall(f.failure)
			if err := f.u.failedUpdate(); err != nil {
				f.t.Fatalf("the failure was reported while the old host was cleaning up: %v", err)
			}
			f.u.action(idExit)
		}, phase: "stopped", quiet: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFailedInstall(t)
			f.confirmInstall()
			tc.then(f)
			f.settled()
			f.failInstall(f.failure)
			err := f.u.failedUpdate()
			if tc.quiet {
				if err != nil {
					t.Fatalf("a closing window reported %v", err)
				}
			} else if !errors.Is(err, f.failure) {
				t.Fatalf("the failure was not reported: %v", err)
			}
			if tc.name == "nothing else happened" {
				// The host is on its way back before the error is shown.
				if f.phase() == "stopped" {
					t.Fatal("the error came before the restart")
				}
				f.nextRun(original)
			}
			f.noRun()
			if got := f.phase(); got != tc.phase {
				t.Fatalf("host is %s, want %s", got, tc.phase)
			}
		})
	}
}

func TestFailedInstallLeavesAStopThatWasUnderWay(t *testing.T) {
	f := newFailedInstall(t)
	f.u.action(idStop)
	if f.phase() != "stopping" {
		t.Fatal("the host finished stopping too early for this test")
	}
	f.confirmInstall()
	f.stopped()
	f.failInstall(f.failure)
	if err := f.u.failedUpdate(); !errors.Is(err, f.failure) {
		t.Fatalf("the failure was not reported: %v", err)
	}
	f.noRun()
	if f.phase() != "stopped" {
		t.Fatal("the user's Stop was undone")
	}
}

// An update that goes through is told to offer the host back where a failed one
// would put it back: the install stopped a running host, and no Stop or Save
// has come since. A host that was started during the download counts as well,
// because setup is about to close that one.
func TestSetupHearsWhetherTheUpdateInterruptsARunningHost(t *testing.T) {
	stop := func(f *failedInstall) {
		f.u.action(idStop)
		f.stopped()
	}
	save := func(f *failedInstall) {
		f.stopped()
		if err := f.u.saveSettings(f.u.settings); err != nil {
			f.t.Fatal(err)
		}
	}
	start := func(f *failedInstall) {
		save(f) // As the Start button does.
		if err := f.u.controller.Start(f.u.settings); err != nil {
			f.t.Fatal(err)
		}
		f.nextRun(f.u.settings.Port)
	}
	for _, tc := range []struct {
		name   string
		before func(f *failedInstall) // Before Install update is confirmed.
		during func(f *failedInstall) // While the installer downloads.
		want   bool
	}{
		{name: "the host was running", want: true},
		{name: "the host was stopped", before: stop, want: false},
		{name: "a Stop was under way", before: func(f *failedInstall) { f.u.action(idStop) }, want: false},
		{name: "Stop during the download", during: stop, want: false},
		{name: "Save during the download", during: save, want: false},
		{name: "Start during the download", during: start, want: true},
		{name: "Start and Stop during the download", during: func(f *failedInstall) { start(f); stop(f) }, want: false},
		{name: "stopped, then Start during the download", before: stop, during: start, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFailedInstall(t)
			if tc.before != nil {
				tc.before(f)
			}
			f.confirmInstall()
			if tc.during != nil {
				tc.during(f)
			}
			f.settled()
			f.failInstall(nil) // Downloaded and verified: setup starts.
			if got := f.resume.Load(); got != tc.want {
				t.Fatalf("setup heard %v about bringing the host back, want %v", got, tc.want)
			}
		})
	}
}

// A failure that has not been shown yet is out of date once the user starts
// another install: it must neither be shown nor put the host back while that
// install is running. The host is still owed its restart if that one fails.
func TestFailedInstallYieldsToTheNextInstall(t *testing.T) {
	f := newFailedInstall(t)
	f.confirmInstall()
	f.failInstall(errors.New("download interrupted"))
	if err := f.u.failedUpdate(); err != nil {
		t.Fatalf("the failure was reported while the old host was cleaning up: %v", err)
	}
	f.confirmInstall()
	f.stopped()
	for range 3 {
		if err := f.u.failedUpdate(); err != nil {
			t.Fatalf("the earlier failure was reported during the next install: %v", err)
		}
	}
	select {
	case s := <-f.runs:
		t.Fatalf("host started on port %d during the next install", s.Port)
	case <-time.After(50 * time.Millisecond):
	}
	f.failInstall(f.failure)
	if err := f.u.failedUpdate(); !errors.Is(err, f.failure) {
		t.Fatalf("the next install's failure was not reported: %v", err)
	}
	f.nextRun(Defaults().Port)
	f.noRun()
}

// The restart waits for the old host's cleanup, for an open dialog and for a
// background job; the error waits with it, so it cannot hold the restart up.
func TestFailedInstallWaitsBeforeItPutsTheHostBack(t *testing.T) {
	for _, hold := range []string{"cleanup", "dialog", "job"} {
		t.Run(hold, func(t *testing.T) {
			f := newFailedInstall(t)
			f.confirmInstall()
			switch hold {
			case "dialog":
				f.stopped()
				f.u.modal = true
			case "job":
				f.stopped()
				f.u.busy = true
			}
			f.failInstall(f.failure)
			for range 3 {
				if err := f.u.failedUpdate(); err != nil {
					t.Fatalf("the failure was reported during the %s: %v", hold, err)
				}
			}
			select {
			case s := <-f.runs:
				t.Fatalf("host started on port %d during the %s", s.Port, hold)
			case <-time.After(50 * time.Millisecond):
			}
			f.u.modal, f.u.busy = false, false
			f.stopped()
			if err := f.u.failedUpdate(); !errors.Is(err, f.failure) {
				t.Fatalf("the failure was not reported after the %s: %v", hold, err)
			}
			f.nextRun(Defaults().Port)
			f.noRun()
		})
	}
}

// installWindow is a real window with its host running and an update on offer.
// Its tests answer the message boxes the way a user would.
type installWindow struct {
	t         *testing.T
	directory string
	hwnd      uintptr
	runs      chan Settings // Settings of every host run, in order.
	outcomes  chan error    // How the running install ends.
	installs  atomic.Int32  // Installs that reached the installer.
	resume    atomic.Bool   // Would setup offer to restart the host?
	stayOpen  atomic.Bool   // Setup stays open to the end of the test, whatever MicDrop does.
	done      chan struct{} // Closed when the test ends.
	withdrawn atomic.Bool   // The next check finds nothing newer.
	finished  chan error    // The window's message loop has ended.
	first     Settings      // What the host was started with.
	failure   error
}

const (
	boxYes     = 6 // IDYES
	boxDismiss = 2 // Windows files the only button of an OK box under IDCANCEL.
)

func newInstallWindow(t *testing.T) *installWindow {
	t.Helper()
	return installWindowWithDevices(t, func() ([]AudioDevice, error) {
		return []AudioDevice{{ID: "speaker", Name: "Speakers (test fixture)", Default: true}}, nil
	})
}

func installWindowWithDevices(t *testing.T, devices func() ([]AudioDevice, error)) *installWindow {
	t.Helper()
	prevDelay := updateAutoCheckDelay
	updateAutoCheckDelay = 0
	t.Cleanup(func() { updateAutoCheckDelay = prevDelay })

	w := &installWindow{t: t, runs: make(chan Settings, 8), outcomes: make(chan error), finished: make(chan error, 1),
		done: make(chan struct{}), failure: errors.New("installer signature did not match (test fixture)")}
	t.Cleanup(func() { close(w.done) })
	// runWindow builds every child before starting the backend. Publish
	// its own HWND through the first w.runs send, without a desktop-wide
	// FindWindow search or another write when the host restarts.
	publishWindow := sync.OnceFunc(func() { w.hwnd = activeWindow.hwnd })
	backend := Backend{
		Run: func(ctx context.Context, s Settings, _ <-chan Command, emit func(Event)) error {
			publishWindow()
			emit(Event{Kind: "ready", Message: "LAN control ready (test host)"})
			w.runs <- s
			<-ctx.Done()
			return nil
		},
		Networks:     testLAN,
		Devices:      devices,
		RemoteStatus: func() (string, error) { return "No remote configuration imported", errors.New("private fixture") },
		CanInstall:   true,
		CheckUpdate: func(context.Context, bool) (*updater.Release, error) {
			if w.withdrawn.Load() {
				return nil, nil
			}
			release := testUpdateRelease()
			return &release, nil
		},
		InstallUpdate: func(ctx context.Context, _ updater.Release, resumeHost func() bool, _ func(string)) error {
			w.installs.Add(1)
			if w.stayOpen.Load() {
				<-w.done
				return nil
			}
			select {
			case err := <-w.outcomes:
				w.resume.Store(resumeHost())
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}
	directory := t.TempDir()
	w.directory = directory
	settings := Defaults()
	settings.Interface = "Test LAN"
	settings.Notifications = false
	if err := SaveSettings(directory, settings); err != nil {
		t.Fatal(err)
	}
	class := fmt.Sprintf("MicDrop.Desktop.InstallTest.%d.%d", os.Getpid(), time.Now().UnixNano())
	go func() { w.finished <- runWindow(backend, directory, true, class) }()
	w.first = w.nextRun()
	t.Cleanup(func() {
		// The exit test has already destroyed the window. Avoid sending
		// cleanup messages to a different owner of the recycled handle.
		for i := 0; i < 20 && w.windowClass() == class; i++ {
			d, _ := w.dialog()
			if d == 0 {
				break
			}
			for _, button := range []uintptr{7, 2, 1} { // No, Cancel, OK
				postMessage.Call(d, 0x111, button, 0)
			}
			time.Sleep(50 * time.Millisecond)
		}
		if w.windowClass() == class {
			postMessage.Call(w.hwnd, 0x111, uintptr(idExit), 0)
		}
		select {
		case err := <-w.finished:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("install test desktop Exit did not finish cleanup")
		}
	})
	if got := w.windowClass(); got != class {
		t.Fatalf("install test window %#x has class %q, want %q", w.hwnd, got, class)
	}
	send(w.hwnd, wmShow, 0, 0)
	w.status("Ready for a paired phone")
	return w
}

func (w *installWindow) nextRun() Settings {
	w.t.Helper()
	select {
	case s := <-w.runs:
		return s
	case err := <-w.finished:
		w.t.Fatalf("install test window closed: %v", err)
	case <-time.After(10 * time.Second):
		w.t.Fatal("the host did not start")
	}
	return Settings{}
}

// noRun fails if the host starts although the window gave it no reason to.
func (w *installWindow) noRun(why string) {
	w.t.Helper()
	select {
	case s := <-w.runs:
		w.t.Fatalf("host came back on port %d although %s", s.Port, why)
	case <-time.After(300 * time.Millisecond):
	}
}

// dialog returns the message box that the window has open and its text.
func (w *installWindow) dialog() (uintptr, string) {
	findWindowEx, getWindow := user32.NewProc("FindWindowExW"), user32.NewProc("GetWindow")
	box, label := wide("#32770"), wide("Static")
	defer runtime.KeepAlive(box)
	defer runtime.KeepAlive(label)
	for d := uintptr(0); ; {
		d, _, _ = findWindowEx.Call(0, d, uintptr(unsafe.Pointer(box)), 0)
		if d == 0 {
			return 0, ""
		}
		if owner, _, _ := getWindow.Call(d, 4); owner != w.hwnd { // GW_OWNER
			continue
		}
		var text strings.Builder
		for c := uintptr(0); ; {
			c, _, _ = findWindowEx.Call(d, c, uintptr(unsafe.Pointer(label)), 0)
			if c == 0 {
				return d, text.String()
			}
			text.WriteString(textAt(c))
		}
	}
}

func (w *installWindow) windowClass() string {
	var name [256]uint16
	user32.NewProc("GetClassNameW").Call(w.hwnd, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	return windows.UTF16ToString(name[:])
}

func (w *installWindow) child(id int) uintptr {
	w.t.Helper()
	h, _, err := user32.NewProc("GetDlgItem").Call(w.hwnd, uintptr(id))
	if h == 0 {
		w.t.Fatalf("missing native control %d in window %#x (class %q): GetDlgItem: %v", id, w.hwnd, w.windowClass(), err)
	}
	return h
}

func (w *installWindow) wait(what string, condition func() bool) {
	w.t.Helper()
	end := time.Now().Add(5 * time.Second)
	for !condition() {
		if time.Now().After(end) {
			_, open := w.dialog()
			w.t.Fatalf("timed out waiting for %s (status %q, open message box %q)", what, textAt(w.child(idStatus)), open)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (w *installWindow) status(want string) {
	w.t.Helper()
	w.wait("the status "+want, func() bool { return textAt(w.child(idStatus)) == want })
}

// box waits for the message box whose text contains want.
func (w *installWindow) box(want string) uintptr {
	w.t.Helper()
	var d uintptr
	w.wait("a message box saying "+want, func() bool {
		var text string
		d, text = w.dialog()
		return d != 0 && strings.Contains(text, want)
	})
	return d
}

// press presses a button of a message box and waits for the box to close.
func (w *installWindow) press(d, button uintptr) {
	w.t.Helper()
	postMessage.Call(d, 0x111, button, 0)
	w.wait("that message box to close", func() bool {
		open, _ := w.dialog()
		return open != d
	})
}

// askToInstall presses Install update and returns the question it asks.
func (w *installWindow) askToInstall() uintptr {
	w.t.Helper()
	w.wait("the Install update button", func() bool {
		enabled, _, _ := user32.NewProc("IsWindowEnabled").Call(w.child(idUpdateBannerAction))
		return enabled != 0 && textAt(w.child(idUpdateBannerAction)) == "Install update"
	})
	postMessage.Call(w.hwnd, 0x111, uintptr(idUpdateBannerAction), 0)
	return w.box("Download and install MicDrop")
}

// failInstall makes the running install fail.
func (w *installWindow) failInstall() {
	w.t.Helper()
	select {
	case w.outcomes <- w.failure:
	case <-time.After(5 * time.Second):
		w.t.Fatal("no install was running")
	}
}

// Even before the next timer tick, setup must have the same answer about
// restarting as a failed update would get from the controls.
func TestWindowsSetupFollowsUnsavedEdits(t *testing.T) {
	u := newWindowsTestWindow(t)
	u.tray, u.trayStatus = true, u.controller.Snapshot().Status
	defer func() { u.tray = false }()
	networks, _ := testLAN()
	u.inventory(uiResult{shown: u.settings, networks: networks, devices: []AudioDevice{{ID: "speaker", Name: "Speakers"}}})
	shown, err := u.preferences()
	if err != nil {
		t.Fatal(err)
	}
	u.resumeHost.Store(&stoppedHost{settings: u.settings.Clone(), shown: shown, valid: true})
	want := func(resume bool) {
		t.Helper()
		if got := u.resumeAfterUpdate(); got != resume {
			t.Fatalf("setup would resume = %v, want %v", got, resume)
		}
	}
	want(true)
	port := u.controls[idPort].handle
	setText(port, "")
	want(false)
	setText(port, strconv.Itoa(shown.Port))
	want(true)
	retention := u.controls[idLogRetention].handle
	setText(retention, "3")
	want(false)
	setText(retention, strconv.Itoa(shown.LogRetention))
	want(true)
	for _, id := range []int{idCapture, idMicrophone, idNetwork} {
		combo := u.controls[id].handle
		for _, row := range []uintptr{1, 0} {
			send(combo, 0x14E, row, 0) // CB_SETCURSEL alone does not send CBN_SELCHANGE.
			send(u.hwnd, 0x111, uintptr(id)|1<<16, combo)
			want(row == 0)
		}
	}
	for _, id := range []int{idRemote, idNotifications, idSaveLogs, idCheckUpdates} {
		box := u.controls[id].handle
		for _, resume := range []bool{false, true} {
			check(box, !checked(box))
			send(u.hwnd, 0x111, uintptr(id), box) // BN_CLICKED
			want(resume)
		}
	}
	setText(port, "")
	u.action(idStop) // Stay off wins even if the draft is later restored.
	setText(port, strconv.Itoa(shown.Port))
	want(false)
}

// The same recovery in a real window: the host is back while the error is
// still on screen, and an edit that was never saved keeps the host stopped, so
// that the window never shows a port that the host is not using.
func TestWindowsFailedInstallRecovery(t *testing.T) {
	w := newInstallWindow(t)
	w.press(w.askToInstall(), boxYes)
	w.failInstall()
	// The error box is still open when the host is back.
	if again := w.nextRun(); !again.Equal(w.first) {
		t.Fatalf("host came back with %+v, want %+v", again, w.first)
	}
	if !w.resume.Load() {
		t.Fatal("setup would not offer to resume the unchanged host")
	}
	w.press(w.box(w.failure.Error()), boxDismiss)
	w.status("Ready for a paired phone")

	// The port was edited but never saved: once to another port, once to
	// something that could not be saved at all.
	for _, typed := range []string{strconv.Itoa(w.first.Port + 1), ""} {
		w.press(w.askToInstall(), boxYes)
		w.status("Stopped")
		w.wait("an editable port", func() bool {
			style, _, _ := user32.NewProc("GetWindowLongPtrW").Call(w.child(idPort), ^uintptr(15)) // GWL_STYLE
			return style&0x800 == 0                                                                // ES_READONLY
		})
		setText(w.child(idPort), typed)
		w.failInstall()
		w.press(w.box(w.failure.Error()), boxDismiss)
		if w.resume.Load() {
			t.Fatalf("setup would offer to resume the old host with the port showing %q", typed)
		}
		w.noRun(fmt.Sprintf("the window shows the port %q", typed))
		if got := textAt(w.child(idStatus)); got != "Stopped" {
			t.Fatalf("status = %q with the port showing %q, want Stopped", got, typed)
		}
		if got := textAt(w.child(idPort)); got != typed {
			t.Fatalf("the unsaved port %q became %q", typed, got)
		}
		setText(w.child(idPort), strconv.Itoa(w.first.Port))
		send(w.hwnd, 0x111, uintptr(idStart), 0)
		if again := w.nextRun(); again.Port != w.first.Port {
			t.Fatalf("Start ran the host on port %d, want %d", again.Port, w.first.Port)
		}
		w.status("Ready for a paired phone")
	}
}

// Exercise the native button. Sending WM_COMMAND straight to the window would
// also reach the handler when Stop is disabled and the user cannot press it.
func TestWindowsStayStoppedDuringUpdate(t *testing.T) {
	w := newInstallWindow(t)
	w.press(w.askToInstall(), boxYes)
	w.status("Stopped")
	start, stop := w.child(idStart), w.child(idStop)
	w.wait("a pending update with Start available", func() bool {
		return w.installs.Load() == 1 && themeEnabled(start)
	})
	if !themeEnabled(stop) {
		t.Fatal("Stop is disabled while an update restart is pending")
	}
	if got := textAt(stop); got != "S&tay off" {
		t.Fatalf("Stop caption = %q, want Stay off with Alt+T", got)
	}
	send(stop, 0xF5, 0, 0) // BM_CLICK
	if themeEnabled(stop) || textAt(stop) != "S&top host" || !themeEnabled(start) {
		t.Fatal("canceling the restart should restore the ordinary stopped controls")
	}
	w.failInstall()
	w.press(w.box(w.failure.Error()), boxDismiss)
	if w.resume.Load() {
		t.Fatal("setup would offer to resume after Stay off")
	}
	w.noRun("the user chose Stay off")
	if saved, err := LoadSettings(w.directory); err != nil || !saved.Equal(w.first) {
		t.Fatalf("Stay off changed the saved settings: %+v, %v", saved, err)
	}

	send(start, 0xF5, 0, 0)
	w.nextRun()
	w.status("Ready for a paired phone")
	send(stop, 0xF5, 0, 0)
	w.status("Stopped")
	if themeEnabled(stop) {
		t.Fatal("a normal Stop should leave no restart to cancel")
	}
}

// A check can end while Install update is asking its question. If the release
// in the question is no longer on offer by the time the answer is Yes, nothing
// is installed, the host keeps running, and the window says why.
func TestWindowsInstallUpdateOfferWithdrawnWhileAsking(t *testing.T) {
	w := newInstallWindow(t)
	question := w.askToInstall()
	w.withdrawn.Store(true)
	activeWindow.updates.runCheck(true)
	w.press(question, boxYes)
	w.press(w.box("changed while you were deciding"), boxDismiss)
	w.noRun("nothing stopped it")
	if got := textAt(w.child(idStatus)); got != "Ready for a paired phone" {
		t.Fatalf("status = %q, want the host still running", got)
	}
	if n := w.installs.Load(); n != 0 {
		t.Fatalf("%d installs reached the installer", n)
	}
}

// Setup asks a running MicDrop to exit, with the Exit command, before it
// replaces any file. That has to work while Install update is still waiting
// for setup, even for a wait that never ends.
func TestWindowsExitDoesNotWaitForSetup(t *testing.T) {
	w := newInstallWindow(t)
	w.stayOpen.Store(true)
	w.press(w.askToInstall(), boxYes)
	w.wait("setup to be open", func() bool { return w.installs.Load() == 1 })
	postMessage.Call(w.hwnd, 0x111, uintptr(idExit), 0)
	select {
	case err := <-w.finished:
		if err != nil {
			t.Fatal(err)
		}
		w.finished <- nil // The fixture's cleanup waits for the window too.
	case <-time.After(5 * time.Second):
		t.Fatal("Exit did not close MicDrop while setup was open")
	}
}
