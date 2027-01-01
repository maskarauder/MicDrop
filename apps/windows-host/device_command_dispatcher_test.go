// SPDX-License-Identifier: MPL-2.0

package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/maskarauder/MicDrop/internal/desktop"
	"github.com/maskarauder/MicDrop/internal/pairing"
	"github.com/maskarauder/MicDrop/internal/rtc"
	"github.com/maskarauder/MicDrop/internal/session"
)

const testDuplexOfferBody = `{"version":3,"microphone_return_version":1,"duplex_version":1}`

type dispatcherTestPeer struct {
	mu           sync.Mutex
	desktopMuted bool
	micMuted     bool
	desktopCalls []bool
	micCalls     []bool
	failCapture  bool
	failDesktop  bool
	failMic      bool
	statusCalls  atomic.Int32

	offerEntered  chan struct{}
	offerRelease  chan struct{}
	offerOnce     sync.Once
	statusEntered chan struct{}
	statusRelease chan struct{}
	statusOnce    sync.Once
	micEntered    chan struct{}
	micRelease    chan struct{}
	micOnce       sync.Once
	deskEntered   chan struct{}
	deskRelease   chan struct{}
	deskOnce      sync.Once
}

func newDispatcherTestPeer() *dispatcherTestPeer {
	return &dispatcherTestPeer{micMuted: true}
}

func (p *dispatcherTestPeer) Offer() (string, error) {
	p.mu.Lock()
	entered, release := p.offerEntered, p.offerRelease
	p.mu.Unlock()
	if entered != nil {
		p.offerOnce.Do(func() { close(entered) })
	}
	if release != nil {
		<-release
	}
	return "test offer", nil
}

func (p *dispatcherTestPeer) Answer(string) error { return nil }

func (p *dispatcherTestPeer) Status() (rtc.Status, error) {
	p.statusCalls.Add(1)
	p.mu.Lock()
	entered, release := p.statusEntered, p.statusRelease
	p.mu.Unlock()
	if entered != nil {
		p.statusOnce.Do(func() { close(entered) })
	}
	if release != nil {
		<-release
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return rtc.Status{
		State:           "connected",
		Direction:       "duplex",
		CaptureFailed:   p.failCapture,
		DesktopMuted:    p.desktopMuted,
		MicrophoneMuted: p.micMuted,
	}, nil
}

func (p *dispatcherTestPeer) Close() {}

func (p *dispatcherTestPeer) SetDesktopMuted(muted bool) error {
	p.mu.Lock()
	entered, release := p.deskEntered, p.deskRelease
	p.mu.Unlock()
	if entered != nil {
		p.deskOnce.Do(func() { close(entered) })
	}
	if release != nil {
		<-release
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.desktopCalls = append(p.desktopCalls, muted)
	if p.failDesktop {
		return errors.New("desktop playback failed")
	}
	p.desktopMuted = muted
	return nil
}

func (p *dispatcherTestPeer) SetMicrophoneMuted(muted bool) error {
	p.mu.Lock()
	entered, release := p.micEntered, p.micRelease
	p.mu.Unlock()
	if entered != nil {
		p.micOnce.Do(func() { close(entered) })
	}
	if release != nil {
		<-release
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.micCalls = append(p.micCalls, muted)
	if p.failMic {
		return errors.New("microphone bridge failed")
	}
	p.micMuted = muted
	return nil
}

func (p *dispatcherTestPeer) state() (desktopMuted, micMuted bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.desktopMuted, p.micMuted
}

type dispatcherHarness struct {
	t          *testing.T
	keyA       string
	keyB       string
	manager    *pairing.Manager
	host       *session.Host
	controller *desktop.Controller
	ui         *desktopStream
	dispatcher *deviceCommandDispatcher

	mu    sync.Mutex
	peers map[string][]*dispatcherTestPeer
	next  map[string]*dispatcherTestPeer
}

func newDispatcherHarness(t *testing.T, peerA, peerB *dispatcherTestPeer) *dispatcherHarness {
	t.Helper()
	keyA := strings.Repeat("b", 64)
	keyB := strings.Repeat("d", 64)
	store := &resetTestStore{data: resetTestState(strings.Repeat("a", 64), keyA, keyB)}
	manager := resetTestManager(t, store)

	h := &dispatcherHarness{
		t:       t,
		keyA:    keyA,
		keyB:    keyB,
		manager: manager,
		peers:   make(map[string][]*dispatcherTestPeer),
		next:    map[string]*dispatcherTestPeer{keyA: peerA, keyB: peerB},
	}

	factory := func(_ time.Time, offer session.OfferOptions) (session.Resources, error) {
		begun := desktopSessionBegin(offer)
		h.ui.emit(begun)
		id := begun.Session
		h.mu.Lock()
		peer := h.next[offer.ClientKey]
		if peer == nil {
			peer = newDispatcherTestPeer()
		}
		h.next[offer.ClientKey] = nil
		h.peers[offer.ClientKey] = append(h.peers[offer.ClientKey], peer)
		h.mu.Unlock()
		return session.Resources{
			ID:   id,
			Peer: peer,
			End: func(reason string, _ error, finalStatus *rtc.Status) {
				for _, ev := range desktopSessionEnd(id, reason, nil, finalStatus) {
					h.ui.emit(ev)
				}
			},
		}, nil
	}

	control, err := session.NewPairedHost(resetTestAuthority{manager}, factory)
	if err != nil {
		t.Fatal(err)
	}
	control.EnableDuplex(factory)
	h.host = control

	ready := make(chan struct{})
	controller := desktop.NewController(desktop.Backend{
		Run: func(ctx context.Context, _ desktop.Settings, commands <-chan desktop.Command, emit func(desktop.Event)) error {
			ui := &desktopStream{Commands: commands, Emit: emit}
			h.ui = ui
			dispatcher := newDeviceCommandDispatcher(func(cmd desktop.Command) {
				if ctx.Err() == nil {
					ui.command(cmd, manager, control, "192.168.1.2", 9844, nil)
				}
			})
			h.dispatcher = dispatcher
			defer func() {
				dispatcher.StopAccepting()
				control.Close("host_stopped")
				dispatcher.Wait()
			}()
			emit(desktop.Event{Kind: "ready", Message: "ready"})
			ui.phones(manager)
			close(ready)
			for {
				select {
				case cmd, ok := <-commands:
					if !ok {
						return nil
					}
					ui.dispatchCommand(cmd, dispatcher, manager, control, "192.168.1.2", 9844, nil)
				case <-ctx.Done():
					return nil
				}
			}
		},
	})
	h.controller = controller
	if err := controller.Start(desktop.Defaults()); err != nil {
		t.Fatal(err)
	}
	<-ready
	return h
}

func (h *dispatcherHarness) stop() {
	<-h.controller.Stop()
}

func (h *dispatcherHarness) do(client, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "https://192.168.1.2"+path, strings.NewReader(body))
	r.Header.Set("X-Test-Key", client)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.host.ServeHTTP(w, r)
	return w
}

func (h *dispatcherHarness) connectDuplex(client string) string {
	h.t.Helper()
	w := h.do(client, "/offer", "", testDuplexOfferBody)
	var reply struct{ Session string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil {
		h.t.Fatalf("%s offer = %d %s", client, w.Code, w.Body.String())
	}
	if a := h.do(client, "/answer", reply.Session, `{"version":3,"sdp":"answer"}`); a.Code != 200 {
		h.t.Fatalf("%s answer = %d %s", client, a.Code, a.Body.String())
	}
	if m := h.do(client, "/microphone", reply.Session, `{"version":3,"muted":false}`); m.Code != 200 {
		h.t.Fatalf("%s mic unmute = %d %s", client, m.Code, m.Body.String())
	}
	return reply.Session
}

func (h *dispatcherHarness) triggerCheck(onClient func(string)) {
	h.t.Helper()
	if err := h.host.StartChecks(true, func(entry session.SessionStatus, phone *session.PhoneStatus) {
		status := entry.Status
		h.ui.emit(desktopSessionStatus(entry))
		if phone != nil {
			row := desktopPhoneState(phone, &status)
			h.ui.emit(desktop.Event{Kind: "phone_state", Session: entry.Session, PhoneKey: entry.Client, Connection: &row})
		}
		if onClient != nil {
			onClient(entry.Client)
		}
	}); err != nil {
		h.t.Fatalf("StartChecks: %v", err)
	}
}

// StartChecks can skip delivery while a prior callback is returning, even
// after its row or notification is visible. Keep ticking the watchdog within
// the original deadline. Only a delivery from this wait can satisfy it.
func (h *dispatcherHarness) waitForCheck(key, failure string) {
	h.t.Helper()
	checked := make(chan struct{}, 1)
	notify := func(client string) {
		if client == key {
			select {
			case checked <- struct{}{}:
			default:
			}
		}
	}
	deadline := time.NewTimer(2 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		h.triggerCheck(notify)
		select {
		case <-checked:
			return
		case <-deadline.C:
			h.t.Fatal(failure)
		case <-tick.C:
		}
	}
}

func (h *dispatcherHarness) row(key string) (desktop.DeviceConnection, bool) {
	for _, row := range h.controller.Snapshot().Connections {
		if row.Key == key {
			return row, true
		}
	}
	return desktop.DeviceConnection{}, false
}

func (h *dispatcherHarness) waitRow(key string, check func(desktop.DeviceConnection) bool) desktop.DeviceConnection {
	h.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		row, ok := h.row(key)
		if ok && check(row) {
			return row
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timed out waiting for row %s (last=%+v ok=%v)", key[:8], row, ok)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDispatcherIsolatesSlowPhoneInOffer(t *testing.T) {
	offerEntered := make(chan struct{})
	offerRelease := make(chan struct{})
	peerA := newDispatcherTestPeer()
	peerA.offerEntered = offerEntered
	peerA.offerRelease = offerRelease
	peerB := newDispatcherTestPeer()

	h := newDispatcherHarness(t, peerA, peerB)
	released := false
	defer func() {
		if !released {
			close(offerRelease)
		}
		h.stop()
	}()

	tokB := h.connectDuplex(h.keyB)
	h.triggerCheck(nil)
	h.waitRow(h.keyB, func(r desktop.DeviceConnection) bool { return r.State == "connected" })

	// Hold phone A inside Offer.
	offerDone := make(chan int, 1)
	go func() {
		offerDone <- h.do(h.keyA, "/offer", "", testDuplexOfferBody).Code
	}()
	select {
	case <-offerEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("phone A did not enter Offer")
	}
	h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool { return r.Session != 0 })

	// Submit A first, then B through the real dispatcher.
	if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyA, Audio: &desktop.DeviceAudioState{Deafened: true}}); err != nil {
		t.Fatal(err)
	}
	if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyB, Audio: &desktop.DeviceAudioState{Muted: true, Deafened: true}}); err != nil {
		t.Fatal(err)
	}

	// Phone B must complete mute, deafen, check, and stop BEFORE A is released.
	rowB := h.waitRow(h.keyB, func(r desktop.DeviceConnection) bool {
		return !r.HostAudioPending && r.HostMuted && r.HostDeafened
	})
	if label := desktop.DeviceRowLabel(rowB); !strings.HasSuffix(label, " [Muted] [Deafened]") {
		t.Fatalf("phone B label = %q", label)
	}
	if d, m := peerB.state(); !d || !m {
		t.Fatalf("peerB gates = (desktop=%v, mic=%v), want (true, true)", d, m)
	}

	// Phone A must still be pending (never optimistically [Deafened]).
	rowA, _ := h.row(h.keyA)
	if rowA.HostDeafened || !rowA.HostAudioPending {
		t.Fatalf("phone A should still be pending during Offer hold: %+v", rowA)
	}
	if label := desktop.DeviceRowLabel(rowA); !strings.Contains(label, "[Deafening…]") || strings.Contains(label, "[Deafened]") {
		t.Fatalf("phone A pending label = %q", label)
	}

	h.waitForCheck(h.keyB, "phone B check did not finish before phone A was released")

	if sw := h.do(h.keyB, "/stop", tokB, `{}`); sw.Code != 200 {
		t.Fatalf("phone B /stop = %d", sw.Code)
	}
	h.waitRow(h.keyB, func(r desktop.DeviceConnection) bool { return r.Session == 0 && r.State == "disconnected" })

	// Release phone A and verify its queued deafen completes on both peer and label.
	released = true
	close(offerRelease)
	if code := <-offerDone; code != 200 {
		t.Fatalf("phone A /offer = %d", code)
	}
	rowA = h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool {
		return !r.HostAudioPending && r.HostDeafened
	})
	if label := desktop.DeviceRowLabel(rowA); !strings.HasSuffix(label, " [Deafened]") {
		t.Fatalf("phone A final label = %q", label)
	}
	if d, _ := peerA.state(); !d {
		t.Fatal("peerA was not deafened after Offer release")
	}
}

func TestDispatcherIsolatesSlowPhoneInStatus(t *testing.T) {
	peerA := newDispatcherTestPeer()
	peerB := newDispatcherTestPeer()
	h := newDispatcherHarness(t, peerA, peerB)

	statusEntered := make(chan struct{})
	statusRelease := make(chan struct{})
	released := false
	defer func() {
		if !released {
			close(statusRelease)
		}
		h.stop()
	}()

	_ = h.connectDuplex(h.keyA)
	tokB := h.connectDuplex(h.keyB)
	h.triggerCheck(nil)
	h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool { return r.State == "connected" })
	h.waitRow(h.keyB, func(r desktop.DeviceConnection) bool { return r.State == "connected" })

	// Arm a Status hold on phone A and start a watchdog pass.
	peerA.mu.Lock()
	peerA.statusEntered = statusEntered
	peerA.statusRelease = statusRelease
	peerA.mu.Unlock()

	h.triggerCheck(nil)
	select {
	case <-statusEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("phone A did not enter Status")
	}
	h.waitForCheck(h.keyB, "phone B first check blocked by phone A Status")

	// Enqueue Mute on A (blocked behind A's Status lock) and Mute+Deafen on B.
	if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyA, Audio: &desktop.DeviceAudioState{Muted: true}}); err != nil {
		t.Fatal(err)
	}
	if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyB, Audio: &desktop.DeviceAudioState{Muted: true, Deafened: true}}); err != nil {
		t.Fatal(err)
	}

	// Phone B must complete Mute+Deafen, another check, and Stop BEFORE A is released.
	rowB := h.waitRow(h.keyB, func(r desktop.DeviceConnection) bool {
		return !r.HostAudioPending && r.HostMuted && r.HostDeafened
	})
	if label := desktop.DeviceRowLabel(rowB); !strings.HasSuffix(label, " [Muted] [Deafened]") {
		t.Fatalf("phone B label = %q", label)
	}
	if d, m := peerB.state(); !d || !m {
		t.Fatalf("peerB gates = (desktop=%v, mic=%v), want (true, true)", d, m)
	}
	rowA, _ := h.row(h.keyA)
	if rowA.HostMuted || !rowA.HostAudioPending {
		t.Fatalf("phone A should still be pending while held in Status: %+v", rowA)
	}
	if label := desktop.DeviceRowLabel(rowA); !strings.Contains(label, "[Muting…]") || strings.Contains(label, "[Muted]") {
		t.Fatalf("phone A pending label = %q", label)
	}

	h.waitForCheck(h.keyB, "phone B second check blocked by phone A Status")

	if sw := h.do(h.keyB, "/stop", tokB, `{}`); sw.Code != 200 {
		t.Fatalf("phone B /stop = %d", sw.Code)
	}
	h.waitRow(h.keyB, func(r desktop.DeviceConnection) bool { return r.Session == 0 && r.State == "disconnected" })

	// Release phone A and confirm its pending mute completes on both peer and label.
	released = true
	close(statusRelease)
	rowA = h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool {
		return !r.HostAudioPending && r.HostMuted
	})
	if label := desktop.DeviceRowLabel(rowA); !strings.HasSuffix(label, " [Muted]") {
		t.Fatalf("phone A final label = %q", label)
	}
	if _, m := peerA.state(); !m {
		t.Fatal("peerA microphone was not muted after Status release")
	}
}

func TestDispatcherOfflineButtonStillWaitingWhenPhoneConnects(t *testing.T) {
	for _, button := range []desktop.AudioControl{desktop.MuteOnly, desktop.DeafenOnly} {
		name, tag := "mute", " [Muted]"
		if button == desktop.DeafenOnly {
			name, tag = "deafen", " [Deafened]"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a, b := newDispatcherTestPeer(), newDispatcherTestPeer()
				h := newDispatcherHarness(t, a, b)
				defer h.stop()
				// Pause A's worker before it changes the host preference. B can
				// still stream and accept its own commands in the meantime.
				resume := make(chan struct{})
				release := sync.OnceFunc(func() { close(resume) })
				defer release()
				execute := h.dispatcher.execute
				h.dispatcher.execute = func(cmd desktop.Command) {
					if cmd.Value == h.keyA {
						<-resume
					}
					execute(cmd)
				}
				h.connectDuplex(h.keyB)
				want := desktop.DeviceAudioState{Muted: button == desktop.MuteOnly, Deafened: button == desktop.DeafenOnly}
				if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyA, AudioOnly: button, Audio: &want}); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if row, _ := h.row(h.keyA); row.HostAudioPending || !strings.HasSuffix(desktop.DeviceRowLabel(row), tag) {
					t.Fatal("offline preference was not saved immediately")
				}
				h.connectDuplex(h.keyA)
				h.triggerCheck(nil)
				synctest.Wait()
				row, _ := h.row(h.keyA)
				if deafened, muted := a.state(); deafened || muted || row.State != "connected" {
					t.Fatal("expected an active peer with both gates open")
				}
				if label := desktop.DeviceRowLabel(row); strings.Contains(label, tag) || !row.HostAudioPending ||
					row.HostAudioMutePending != want.Muted || row.HostAudioDeafenPending != want.Deafened {
					t.Errorf("reported an unconfirmed offline change on a live phone: %q", label)
				}
				if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyB, Audio: &want}); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if deafened, muted := b.state(); deafened != want.Deafened || muted != want.Muted {
					t.Fatal("B was blocked by A's offline change")
				}
				release()
				synctest.Wait()
				row, _ = h.row(h.keyA)
				if deafened, muted := a.state(); deafened != want.Deafened || muted != want.Muted ||
					row.HostAudioPending || !strings.HasSuffix(desktop.DeviceRowLabel(row), tag) {
					t.Fatal("host confirmation did not match the live phone")
				}
			})
		})
	}
}

func TestDispatcherReconnectWhileReapplyingAudioControl(t *testing.T) {
	for _, tc := range []struct {
		name, tag string
		button    desktop.AudioControl
		saved     desktop.DeviceAudioState
	}{
		{"mute", "[Muted]", desktop.MuteOnly, desktop.DeviceAudioState{Muted: true}},
		{"deafen", "[Deafened]", desktop.DeafenOnly, desktop.DeviceAudioState{Deafened: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a, b := newDispatcherTestPeer(), newDispatcherTestPeer()
				h := newDispatcherHarness(t, a, b)
				defer h.stop()
				token := h.connectDuplex(h.keyA)
				h.connectDuplex(h.keyB)
				click := func(target desktop.DeviceAudioState) {
					t.Helper()
					if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyA, AudioOnly: tc.button, Audio: &target}); err != nil {
						t.Fatal(err)
					}
					synctest.Wait()
				}
				click(tc.saved)
				if row, _ := h.row(h.keyA); !strings.Contains(desktop.DeviceRowLabel(row), tc.tag) {
					t.Fatal("initial control was not confirmed")
				}
				// The first click is already in flight when the user reverses
				// it. Let it open the gate before the second click runs.
				open, reapply := make(chan struct{}), make(chan struct{})
				releaseOpen := sync.OnceFunc(func() { close(open) })
				releaseReapply := sync.OnceFunc(func() { close(reapply) })
				defer releaseOpen()
				defer releaseReapply()
				execute := h.dispatcher.execute
				h.dispatcher.execute = func(cmd desktop.Command) {
					if cmd.Value == h.keyA && cmd.Audio != nil {
						if *cmd.Audio == tc.saved {
							<-reapply
						} else {
							<-open
						}
					}
					execute(cmd)
				}
				click(desktop.DeviceAudioState{})
				click(tc.saved)
				releaseOpen()
				synctest.Wait()
				if w := h.do(h.keyA, "/stop", token, "{}"); w.Code != http.StatusOK {
					t.Fatal("stop", w.Code)
				}
				synctest.Wait()
				if row, _ := h.row(h.keyA); row.Session != 0 || row.HostAudioPending || !strings.Contains(desktop.DeviceRowLabel(row), tc.tag) {
					t.Fatal("offline phone lost its saved preference")
				}
				next := newDispatcherTestPeer()
				h.mu.Lock()
				h.next[h.keyA] = next
				h.mu.Unlock()
				h.connectDuplex(h.keyA)
				h.triggerCheck(nil)
				synctest.Wait()
				row, _ := h.row(h.keyA)
				if d, m := next.state(); d || m || row.State != "connected" {
					t.Fatal("replacement peer did not inherit open gates")
				}
				if label := desktop.DeviceRowLabel(row); strings.Contains(label, tc.tag) || !row.HostAudioPending ||
					row.HostAudioMutePending != tc.saved.Muted || row.HostAudioDeafenPending != tc.saved.Deafened {
					t.Errorf("replacement peer has open gates but the row says %q", label)
				}
				if other, _ := h.row(h.keyB); other.State != "connected" || other.HostAudioPending || other.HostMuted || other.HostDeafened {
					t.Fatal("reconnect changed the other phone's controls")
				}
				releaseReapply()
				synctest.Wait()
				row, _ = h.row(h.keyA)
				if d, m := next.state(); d != tc.saved.Deafened || m != tc.saved.Muted || row.HostAudioPending || !strings.Contains(desktop.DeviceRowLabel(row), tc.tag) {
					t.Fatal("replacement peer did not receive the confirmation")
				}
			})
		})
	}
}

func TestDispatcherRapidToggleCoalescingAndPhoneConsent(t *testing.T) {
	peerA := newDispatcherTestPeer()
	peerB := newDispatcherTestPeer()
	h := newDispatcherHarness(t, peerA, peerB)
	defer h.stop()

	tokA := h.connectDuplex(h.keyA)
	_ = h.connectDuplex(h.keyB)
	h.triggerCheck(nil)
	h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool { return r.State == "connected" })
	h.waitRow(h.keyB, func(r desktop.DeviceConnection) bool { return r.State == "connected" })

	// Hold the first microphone mute in flight while sending rapid Mute->Unmute->Mute->Unmute.
	micEntered := make(chan struct{})
	micRelease := make(chan struct{})
	peerA.mu.Lock()
	peerA.micEntered = micEntered
	peerA.micRelease = micRelease
	peerA.mu.Unlock()

	if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyA, Audio: &desktop.DeviceAudioState{Muted: true}}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-micEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("first mute did not reach peerA")
	}

	for _, muted := range []bool{false, true, false} {
		if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyA, Audio: &desktop.DeviceAudioState{Muted: muted}}); err != nil {
			t.Fatal(err)
		}
	}
	rowA, _ := h.row(h.keyA)
	if !rowA.HostAudioPending || rowA.HostMuted {
		t.Fatalf("expected pending unconfirmed state during rapid toggles: %+v", rowA)
	}
	if label := desktop.DeviceRowLabel(rowA); !strings.Contains(label, "[Updating…]") || strings.Contains(label, "[Muted]") {
		t.Fatalf("rapid toggle pending label = %q", label)
	}

	close(micRelease)
	rowA = h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool { return !r.HostAudioPending })
	if rowA.HostMuted || rowA.HostDeafened {
		t.Fatalf("phone A did not settle on latest rapid toggle (unmuted): %+v", rowA)
	}
	if label := desktop.DeviceRowLabel(rowA); strings.Contains(label, "[Muted]") || strings.Contains(label, "[Updating…]") {
		t.Fatalf("unexpected settled label for phone A: %q", label)
	}
	if d, m := peerA.state(); d || m {
		t.Fatalf("peerA gates = (%v, %v), want (false, false)", d, m)
	}

	// Phone B remained completely unchanged in both peer gates and desktop label.
	rowB, _ := h.row(h.keyB)
	if rowB.HostMuted || rowB.HostDeafened || rowB.HostAudioPending {
		t.Fatalf("unchanged phone B was affected: %+v", rowB)
	}
	if label := desktop.DeviceRowLabel(rowB); strings.Contains(label, "[") {
		t.Fatalf("unchanged phone B label got unexpected tag: %q", label)
	}
	if d, m := peerB.state(); d || m {
		t.Fatalf("unchanged peerB gates = (%v, %v), want (false, false)", d, m)
	}

	// Phone-side microphone consent stays authoritative across host mute/unmute.
	if mw := h.do(h.keyA, "/microphone", tokA, `{"version":3,"muted":true}`); mw.Code != 200 {
		t.Fatalf("phone A self-mute = %d", mw.Code)
	}
	if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyA, Audio: &desktop.DeviceAudioState{Muted: true}}); err != nil {
		t.Fatal(err)
	}
	h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool { return !r.HostAudioPending && r.HostMuted })
	if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyA, Audio: &desktop.DeviceAudioState{Muted: false}}); err != nil {
		t.Fatal(err)
	}
	rowA = h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool { return !r.HostAudioPending && !r.HostMuted })
	if strings.Contains(desktop.DeviceRowLabel(rowA), "[Muted]") {
		t.Fatalf("host unmute label still showed [Muted]: %q", desktop.DeviceRowLabel(rowA))
	}
	if _, m := peerA.state(); !m {
		t.Fatal("host unmute bypassed phone-side microphone consent")
	}
}

func TestDispatcherSecondButtonCannotRetryFailedFirstButton(t *testing.T) {
	for _, tc := range []struct {
		name          string
		first, second desktop.AudioControl
		start, queued desktop.DeviceAudioState
	}{
		{"unmute then deafen", desktop.MuteOnly, desktop.DeafenOnly, desktop.DeviceAudioState{Muted: true}, desktop.DeviceAudioState{Deafened: true}},
		{"undeafen then mute", desktop.DeafenOnly, desktop.MuteOnly, desktop.DeviceAudioState{Deafened: true}, desktop.DeviceAudioState{Muted: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := newDispatcherTestPeer(), newDispatcherTestPeer()
			h := newDispatcherHarness(t, a, b)
			defer h.stop()
			h.connectDuplex(h.keyA)
			h.connectDuplex(h.keyB)
			h.triggerCheck(nil)
			for _, key := range []string{h.keyA, h.keyB} {
				h.waitRow(key, func(r desktop.DeviceConnection) bool { return r.State == "connected" })
			}
			send := func(button desktop.AudioControl, target desktop.DeviceAudioState) {
				t.Helper()
				if err := h.controller.Command(desktop.Command{
					Action: "device_audio", Value: h.keyA, Audio: &target, AudioOnly: button,
				}); err != nil {
					t.Fatal(err)
				}
			}
			send(tc.first, tc.start)
			h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool {
				return !r.HostAudioPending && r.HostMuted == tc.start.Muted && r.HostDeafened == tc.start.Deafened
			})
			entered, release := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			a.mu.Lock()
			if tc.first == desktop.MuteOnly {
				a.micEntered, a.micRelease, a.failMic = entered, release, true
			} else {
				a.deskEntered, a.deskRelease, a.failDesktop = entered, release, true
			}
			a.mu.Unlock()
			send(tc.first, desktop.DeviceAudioState{})
			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("first button did not reach the peer")
			}
			// The first button is still pending when the second click
			// reads the row. Its failure will end just this session.
			send(tc.second, tc.queued)
			unblock()
			row := h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool {
				return r.Session == 0 && !r.HostAudioPending &&
					((tc.queued.Muted && r.HostMuted) || (tc.queued.Deafened && r.HostDeafened))
			})
			pref := h.host.HostAudioMute(h.keyA)
			if !pref.Muted || !pref.Deafened || !row.HostMuted || !row.HostDeafened {
				t.Fatalf("queued button retried failed change: saved=%+v row=%v/%v", pref, row.HostMuted, row.HostDeafened)
			}
			if other, _ := h.row(h.keyB); other.State != "connected" || other.HostMuted || other.HostDeafened {
				t.Fatal("second phone was affected")
			}
		})
	}
}

func TestDispatcherPreservesConfirmedMuteWhenHostStopsDuringDeafen(t *testing.T) {
	a, b := newDispatcherTestPeer(), newDispatcherTestPeer()
	h := newDispatcherHarness(t, a, b)
	defer h.stop()
	h.connectDuplex(h.keyA)
	h.connectDuplex(h.keyB)
	h.triggerCheck(nil)
	for _, key := range []string{h.keyA, h.keyB} {
		h.waitRow(key, func(r desktop.DeviceConnection) bool { return r.State == "connected" })
	}
	mic, releaseMic := make(chan struct{}), make(chan struct{})
	desk, releaseDesk := make(chan struct{}), make(chan struct{})
	unblockMic := sync.OnceFunc(func() { close(releaseMic) })
	unblockDesk := sync.OnceFunc(func() { close(releaseDesk) })
	defer unblockMic()
	defer unblockDesk()
	a.mu.Lock()
	a.micEntered, a.micRelease = mic, releaseMic
	a.mu.Unlock()
	send := func(button desktop.AudioControl, target desktop.DeviceAudioState) {
		t.Helper()
		if err := h.controller.Command(desktop.Command{
			Action: "device_audio", Value: h.keyA, Audio: &target, AudioOnly: button,
		}); err != nil {
			t.Fatal(err)
		}
	}
	send(desktop.MuteOnly, desktop.DeviceAudioState{Muted: true})
	select {
	case <-mic:
	case <-time.After(2 * time.Second):
		t.Fatal("Mute did not reach the first peer")
	}
	a.mu.Lock()
	a.deskEntered, a.deskRelease = desk, releaseDesk
	a.mu.Unlock()
	send(desktop.DeafenOnly, desktop.DeviceAudioState{Muted: true, Deafened: true})
	unblockMic()
	select {
	case <-desk:
	case <-time.After(2 * time.Second):
		t.Fatal("Deafen did not reach the first peer")
	}
	// Starting the second native call proves the first reply reached the controller.
	if row, _ := h.row(h.keyA); !row.HostMuted || row.HostDeafened || !row.HostAudioDeafenPending || row.HostAudioMutePending {
		t.Errorf("Mute should already be confirmed: %+v", row)
	}
	if other, _ := h.row(h.keyB); other.HostMuted || other.HostDeafened || other.HostAudioPending {
		t.Error("the other phone changed")
	}
	done := h.controller.Stop()
	unblockDesk()
	<-done
	if row, _ := h.row(h.keyA); !row.HostMuted || row.HostDeafened || row.HostAudioPending {
		t.Fatalf("Stop lost a confirmed Mute or kept an unconfirmed Deafen: %+v", row)
	}
}

func TestDispatcherCoalescesOnlyTheButtonsPressed(t *testing.T) {
	// Hold a settings command so the worker has not begun either click.
	for _, tc := range []struct {
		first, second, want desktop.AudioControl
		values              desktop.DeviceAudioState
	}{
		{desktop.MuteOnly, desktop.DeafenOnly, desktop.BothControls, desktop.DeviceAudioState{Muted: true}},
		{desktop.DeafenOnly, desktop.MuteOnly, desktop.BothControls, desktop.DeviceAudioState{Deafened: true}},
		{desktop.MuteOnly, desktop.MuteOnly, desktop.MuteOnly, desktop.DeviceAudioState{}},
		{desktop.DeafenOnly, desktop.DeafenOnly, desktop.DeafenOnly, desktop.DeviceAudioState{}},
		{desktop.BothControls, desktop.MuteOnly, desktop.BothControls, desktop.DeviceAudioState{Deafened: true}},
		{desktop.MuteOnly, desktop.BothControls, desktop.BothControls, desktop.DeviceAudioState{}},
	} {
		started, release := make(chan struct{}), make(chan struct{})
		var sent []desktop.Command
		d := newDeviceCommandDispatcher(func(c desktop.Command) {
			if c.Action == "phone_settings" {
				close(started)
				<-release
				return
			}
			sent = append(sent, c)
		})
		d.Submit(desktop.Command{Action: "phone_settings", Value: "a"})
		<-started
		first := desktop.DeviceAudioState{Muted: true, Deafened: true}
		second := desktop.DeviceAudioState{}
		d.Submit(desktop.Command{Action: "device_audio", Value: "a", RequestID: 1, AudioOnly: tc.first, Audio: &first})
		d.Submit(desktop.Command{Action: "device_audio", Value: "a", RequestID: 2, AudioOnly: tc.second, Audio: &second})
		close(release)
		d.Wait()
		if len(sent) != 1 || sent[0].RequestID != 2 || sent[0].AudioOnly != tc.want {
			t.Fatalf("buttons %v then %v coalesced to %+v", tc.first, tc.second, sent)
		}
		if *sent[0].Audio != tc.values || !first.Muted || !first.Deafened || second != (desktop.DeviceAudioState{}) {
			t.Fatalf("coalesced values = %+v, want %+v, inputs=%+v/%+v", *sent[0].Audio, tc.values, first, second)
		}
	}
}

func TestDispatcherPeerFailureReconnectRevokeAndShutdown(t *testing.T) {
	t.Run("peer_failure_and_unchanged_second_phone", func(t *testing.T) {
		peerA := newDispatcherTestPeer()
		peerB := newDispatcherTestPeer()
		h := newDispatcherHarness(t, peerA, peerB)
		defer h.stop()

		_ = h.connectDuplex(h.keyA)
		_ = h.connectDuplex(h.keyB)
		h.triggerCheck(nil)
		h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool { return r.State == "connected" })
		h.waitRow(h.keyB, func(r desktop.DeviceConnection) bool { return r.State == "connected" })

		peerA.mu.Lock()
		peerA.failDesktop = true
		peerA.mu.Unlock()

		if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyA, Audio: &desktop.DeviceAudioState{Muted: true, Deafened: true}}); err != nil {
			t.Fatal(err)
		}
		rowA := h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool { return !r.HostAudioPending && r.HostMuted })
		if rowA.HostDeafened {
			t.Fatalf("failed deafen stayed true on rowA: %+v", rowA)
		}
		if label := desktop.DeviceRowLabel(rowA); !strings.Contains(label, "[Muted]") || strings.Contains(label, "[Deafened]") {
			t.Fatalf("rowA failure label = %q", label)
		}
		if d, m := peerA.state(); d || !m {
			t.Fatalf("peerA gates = (%v, %v), want (false, true)", d, m)
		}
		// Wait for the failed session to finish cleanup and verify phone B stays healthy.
		h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool { return r.Session == 0 })
		rowB, _ := h.row(h.keyB)
		if rowB.State != "connected" || rowB.HostMuted || rowB.HostDeafened || rowB.HostAudioPending {
			t.Fatalf("phone B was disturbed by phone A failure: %+v", rowB)
		}
		if d, m := peerB.state(); d || m {
			t.Fatalf("peerB gates = (%v, %v), want (false, false)", d, m)
		}
	})

	t.Run("stop_and_reconnect_with_outstanding_command", func(t *testing.T) {
		offerEntered := make(chan struct{})
		offerRelease := make(chan struct{})
		peerA1 := newDispatcherTestPeer()
		peerA1.offerEntered = offerEntered
		peerA1.offerRelease = offerRelease
		peerB := newDispatcherTestPeer()
		h := newDispatcherHarness(t, peerA1, peerB)
		released := false
		defer func() {
			if !released {
				close(offerRelease)
			}
			h.stop()
		}()

		offerResp := make(chan *httptest.ResponseRecorder, 1)
		go func() {
			offerResp <- h.do(h.keyA, "/offer", "", testDuplexOfferBody)
		}()
		select {
		case <-offerEntered:
		case <-time.After(2 * time.Second):
			t.Fatal("phone A did not enter Offer")
		}
		h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool { return r.Session != 0 })

		// Queue Mute while A is in Offer, then release, Stop, and reconnect A.
		if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyA, Audio: &desktop.DeviceAudioState{Muted: true}}); err != nil {
			t.Fatal(err)
		}
		released = true
		close(offerRelease)
		w := <-offerResp
		var reply struct{ Session string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil {
			t.Fatalf("phone A offer = %d %s", w.Code, w.Body.String())
		}
		if sw := h.do(h.keyA, "/stop", reply.Session, `{}`); sw.Code != 200 {
			t.Fatalf("phone A /stop = %d", sw.Code)
		}
		h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool { return r.Session == 0 && !r.HostAudioPending })

		peerA2 := newDispatcherTestPeer()
		h.mu.Lock()
		h.next[h.keyA] = peerA2
		h.mu.Unlock()
		_ = h.connectDuplex(h.keyA)
		h.triggerCheck(nil)
		rowA := h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool {
			return r.State == "connected" && !r.HostAudioPending && r.HostMuted
		})
		if label := desktop.DeviceRowLabel(rowA); !strings.HasSuffix(label, " [Muted]") {
			t.Fatalf("reconnected phone A label = %q", label)
		}
		if _, m := peerA2.state(); !m {
			t.Fatal("reconnected peerA2 did not inherit host mute")
		}
	})

	t.Run("revoke_with_outstanding_work_and_bounded_shutdown", func(t *testing.T) {
		offerEntered := make(chan struct{})
		offerRelease := make(chan struct{})
		peerA := newDispatcherTestPeer()
		peerA.offerEntered = offerEntered
		peerA.offerRelease = offerRelease
		peerB := newDispatcherTestPeer()
		h := newDispatcherHarness(t, peerA, peerB)
		released := false
		defer func() {
			if !released {
				close(offerRelease)
			}
			h.stop()
		}()

		_ = h.connectDuplex(h.keyB)
		h.triggerCheck(nil)
		h.waitRow(h.keyB, func(r desktop.DeviceConnection) bool { return r.State == "connected" })

		offerDone := make(chan int, 1)
		go func() {
			offerDone <- h.do(h.keyA, "/offer", "", testDuplexOfferBody).Code
		}()
		select {
		case <-offerEntered:
		case <-time.After(2 * time.Second):
			t.Fatal("phone A did not enter Offer")
		}
		h.waitRow(h.keyA, func(r desktop.DeviceConnection) bool { return r.Session != 0 })

		// Queue multiple commands on A, then revoke A while A is still blocked in Offer.
		if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyA, Audio: &desktop.DeviceAudioState{Muted: true}}); err != nil {
			t.Fatal(err)
		}
		if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyA, Audio: &desktop.DeviceAudioState{Muted: true, Deafened: true}}); err != nil {
			t.Fatal(err)
		}
		if err := h.controller.Command(desktop.Command{Action: "revoke", Value: h.keyA}); err != nil {
			t.Fatal(err)
		}

		// Phone A disappears from paired phones and Phone B remains responsive before A releases.
		deadline := time.Now().Add(3 * time.Second)
		for {
			if _, ok := h.row(h.keyA); !ok {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("revoked phone A was not removed from controller")
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err := h.controller.Command(desktop.Command{Action: "device_audio", Value: h.keyB, Audio: &desktop.DeviceAudioState{Deafened: true}}); err != nil {
			t.Fatal(err)
		}
		h.waitRow(h.keyB, func(r desktop.DeviceConnection) bool { return !r.HostAudioPending && r.HostDeafened })
		if d, _ := peerB.state(); !d {
			t.Fatal("phone B was not deafened after revoking phone A")
		}

		released = true
		close(offerRelease)
		<-offerDone
	})

	t.Run("dispatcher_coalesces_queued_device_audio_and_preserves_order", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		var mu sync.Mutex
		var seen []uint64
		d := newDeviceCommandDispatcher(func(cmd desktop.Command) {
			mu.Lock()
			seen = append(seen, cmd.RequestID)
			first := len(seen) == 1
			mu.Unlock()
			if first {
				close(started)
				<-release
			}
		})
		if !d.Submit(desktop.Command{Action: "device_audio", Value: "a", RequestID: 1}) {
			t.Fatal("submit 1 failed")
		}
		<-started
		// Rapid unstarted device_audio commands coalesce to the newest RequestID.
		for _, id := range []uint64{2, 3, 4} {
			if !d.Submit(desktop.Command{Action: "device_audio", Value: "a", RequestID: id}) {
				t.Fatalf("submit %d failed", id)
			}
		}
		// Interleaved phone_settings preserves FIFO order and prevents coalescing across it.
		if !d.Submit(desktop.Command{Action: "phone_settings", Value: "a", RequestID: 10}) {
			t.Fatal("submit settings failed")
		}
		if !d.Submit(desktop.Command{Action: "device_audio", Value: "a", RequestID: 5}) {
			t.Fatal("submit 5 failed")
		}
		if !d.Submit(desktop.Command{Action: "device_audio", Value: "a", RequestID: 6}) {
			t.Fatal("submit 6 failed")
		}
		close(release)
		d.Wait()
		mu.Lock()
		defer mu.Unlock()
		want := []uint64{1, 4, 10, 6}
		if len(seen) != len(want) {
			t.Fatalf("executed order = %v, want %v", seen, want)
		}
		for i := range want {
			if seen[i] != want[i] {
				t.Fatalf("executed order = %v, want %v", seen, want)
			}
		}
	})

	t.Run("dispatcher_close_drops_queued_work_and_waits_for_inflight", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		var executed atomic.Int32
		d := newDeviceCommandDispatcher(func(cmd desktop.Command) {
			if executed.Add(1) == 1 {
				close(started)
				<-release
			}
		})
		if !d.Submit(desktop.Command{Action: "device_audio", Value: "a", RequestID: 1}) {
			t.Fatal("first submit failed")
		}
		<-started
		// Queue additional work for "a" (must be dropped on StopAccepting).
		if !d.Submit(desktop.Command{Action: "phone_settings", Value: "a"}) {
			t.Fatal("queued submit failed")
		}
		d.StopAccepting()
		if d.Submit(desktop.Command{Action: "device_audio", Value: "b", RequestID: 2}) {
			t.Fatal("submit succeeded after StopAccepting")
		}
		waitDone := make(chan struct{})
		go func() {
			d.Wait()
			close(waitDone)
		}()
		select {
		case <-waitDone:
			t.Fatal("Wait returned before in-flight worker exited")
		case <-time.After(30 * time.Millisecond):
		}
		close(release)
		select {
		case <-waitDone:
		case <-time.After(2 * time.Second):
			t.Fatal("Wait did not return after in-flight worker exited")
		}
		if got := executed.Load(); got != 1 {
			t.Fatalf("executed = %d, want 1 (queued item should have been dropped)", got)
		}
	})

	t.Run("stale_device_audio_result_emits_no_event", func(t *testing.T) {
		peerA := newDispatcherTestPeer()
		peerB := newDispatcherTestPeer()
		h := newDispatcherHarness(t, peerA, peerB)

		_ = h.connectDuplex(h.keyA)

		micEntered := make(chan struct{})
		micRelease := make(chan struct{})
		peerA.mu.Lock()
		peerA.micEntered = micEntered
		peerA.micRelease = micRelease
		peerA.mu.Unlock()

		var emittedMu sync.Mutex
		var emitted []desktop.Event
		stream := &desktopStream{Emit: func(e desktop.Event) {
			emittedMu.Lock()
			emitted = append(emitted, e)
			emittedMu.Unlock()
		}}

		cmdDone := make(chan struct{})
		go func() {
			defer close(cmdDone)
			stream.command(
				desktop.Command{Action: "device_audio", Value: h.keyA, RequestID: 1, Audio: &desktop.DeviceAudioState{Muted: true}},
				h.manager, h.host, "127.0.0.1", 9844, nil,
			)
		}()
		select {
		case <-micEntered:
		case <-time.After(2 * time.Second):
			t.Fatal("device_audio worker did not enter SetMicrophoneMuted")
		}

		if err := h.manager.Revoke(h.keyA); err != nil {
			close(micRelease)
			t.Fatal(err)
		}
		revokeDone := make(chan struct{})
		go func() {
			h.host.Revoke(h.keyA)
			close(revokeDone)
		}()
		deadline := time.Now().Add(2 * time.Second)
		for h.host.HostAudioMute(h.keyA).Muted {
			if time.Now().After(deadline) {
				close(micRelease)
				t.Fatal("Revoke did not clear phone A before releasing mic lock")
			}
			time.Sleep(5 * time.Millisecond)
		}

		close(micRelease)
		<-revokeDone
		select {
		case <-cmdDone:
		case <-time.After(2 * time.Second):
			t.Fatal("device_audio command did not finish after micRelease")
		}

		emittedMu.Lock()
		defer emittedMu.Unlock()
		for _, ev := range emitted {
			if ev.Kind == "device_audio" {
				t.Fatalf("stale pre-revoke device_audio emitted event: %+v", ev)
			}
		}
	})
}
