// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/session"
	qrcode "github.com/skip2/go-qrcode"
)

func TestStoreStepFollowsCurrentPairing(t *testing.T) {
	const secret = "private-test-value"
	for _, tc := range []struct {
		state Snapshot
		want  string
	}{
		{Snapshot{Phase: "starting"}, "Wait"},
		{Snapshot{Phase: "stopping"}, "Wait"},
		{Snapshot{Phase: "ready"}, "Phones → Pair a phone"},
		{Snapshot{Phase: "ready", Phones: []Phone{{Name: secret}}}, "Reconnect"},
		{Snapshot{Phase: "ready", Phones: []Phone{{Name: secret}}, SessionState: "paused"}, "Resume on your phone"},
		{Snapshot{Phase: "ready", Phones: []Phone{{Name: secret}}, SessionState: "interrupted"}, "Resume on your phone"},
		{Snapshot{Phase: "ready", Link: secret, Phones: []Phone{{Name: secret}}, SessionState: "paused"}, "private code"},
		{Snapshot{Phase: "ready", Phones: []Phone{{Name: secret}}, Session: 1}, "For a new phone"},
		{Snapshot{Phase: "ready", Link: secret, Phones: []Phone{{Name: secret}}}, "private code"},
		{Snapshot{Phase: "ready", Link: secret, Pending: Pending{ID: secret}}, "request IDs"},
	} {
		step := tc.state.storeStep(false)
		if !strings.Contains(step, tc.want) || strings.Contains(step, secret) ||
			(tc.state.Link != "" && strings.Contains(step, "Pair a phone")) {
			t.Errorf("store step %q for %q, want %q", step, tc.state.Phase, tc.want)
		}
	}
}

func TestStoreStepWhilePairingIsBusy(t *testing.T) {
	c, emit, _ := testController(t, nil)
	check := func(want string) {
		t.Helper()
		s := c.Snapshot()
		if got := s.storeStep(false); !s.pairingBusy() || got != want {
			t.Errorf("Get phone app shows %q, want %q", got, want)
		}
	}
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "saved"}}})
	emit(Event{Kind: "invitation", Link: "private-link", Expires: time.Now().Add(time.Minute)})
	emit(Event{Kind: "pending", Pending: Pending{ID: "private-request", Key: "new"}})
	if err := c.Command(Command{Action: "approve", Value: "private-request"}); err != nil {
		t.Fatal(err)
	}
	check(decisionWait)
	emit(Event{Kind: "pairing_closed"})
	if err := c.Command(Command{Action: "revoke", Value: "saved"}); err != nil {
		t.Fatal(err)
	}
	check(removalWait)
	emit(Event{Kind: "pairing_closed"})
	check(removalWait) // Closing the code does not confirm removal.
	emit(Event{Kind: "phones"})
	if got := c.Snapshot().storeStep(false); !strings.Contains(got, "Pair a phone") {
		t.Fatalf("Pair a phone guidance did not return after removal: %q", got)
	}
}

func TestStoreStepWhileStartIsUnavailable(t *testing.T) {
	s := Snapshot{Phase: "stopped"}
	if step := s.storeStep(true); !strings.Contains(step, "Wait") || strings.Contains(step, "Start") {
		t.Fatalf("Get phone app suggested a disabled action: %q", step)
	}
	// A check can finish or be canceled without a new controller revision.
	if step := s.storeStep(false); step != storeNext {
		t.Fatalf("the Start hint did not return: %q", step)
	}
	// Startup can bring the host online during the initial device refresh.
	for _, phase := range []string{"starting", "ready", "stopping"} {
		s.Phase = phase
		if got, want := s.storeStep(true), s.storeStep(false); got != want {
			t.Errorf("busy window hid %s guidance: %q, want %q", phase, got, want)
		}
	}
}

func TestStoreStepBeforeStart(t *testing.T) {
	for _, phones := range [][]Phone{nil, {{Name: "saved"}}} {
		step := Snapshot{Phase: "stopped", Phones: phones}.storeStep(false)
		if !strings.Contains(step, "Connection") || !strings.Contains(step, "LAN adapter") ||
			!strings.Contains(step, "Start host") || strings.Contains(step, "Pair a phone") {
			t.Errorf("before Start with %d saved phones, got %q", len(phones), step)
		}
	}
	s := Snapshot{Phase: "stopped", Failed: true}
	if step := s.storeStep(false); !strings.Contains(step, "retry Start host") {
		t.Errorf("no recovery step after a failed start: %q", step)
	}
	if step := s.storeStep(true); !strings.Contains(step, "Wait") || strings.Contains(step, "Start") {
		t.Errorf("offered to retry during a refresh: %q", step)
	}
}

func TestStoreStepDistinguishesSavedPhonesFromActiveStreams(t *testing.T) {
	c, emit, _ := testController(t, nil)
	phones := fullPhoneList()
	check := func(want string) {
		t.Helper()
		step := c.Snapshot().storeStep(false)
		if !strings.Contains(step, want) || strings.Contains(step, "private-fixture") {
			t.Errorf("Get phone app shows %q, want %q without private details", step, want)
		}
	}
	emit(Event{Kind: "phones", Phones: phones})
	check("16 saved")
	emit(Event{Kind: "invitation", Link: "private-fixture", Expires: time.Now().Add(time.Minute)})
	check("16 saved")
	emit(Event{Kind: "pending", Pending: Pending{ID: "private-fixture-new", Key: "new"}})
	check("list full")
	emit(Event{Kind: "pairing_closed"})
	emit(Event{Kind: "invitation", Link: "private-fixture", Expires: time.Now().Add(time.Minute)})
	emit(Event{Kind: "pending", Pending: Pending{ID: "private-fixture-known", Key: phones[0].Key}})
	check("request IDs")
	emit(Event{Kind: "pairing_closed"})
	emit(Event{Kind: "phones", Phones: phones[:session.MaxConcurrentSessions+1]})
	for i, phone := range phones[:session.MaxConcurrentSessions] {
		id := uint64(i + 1)
		emit(Event{Kind: "session_begin", Session: id, PhoneKey: phone.Key})
		if i == session.MaxConcurrentSessions-1 {
			check("4 streams")
		} else {
			check("For a new phone")
		}
		emit(Event{Kind: "session_status", Session: id, State: "connected"})
	}
	check("4 streams")
	emit(Event{Kind: "session_status", Session: 1, State: "disconnected"})
	check("4 streams")
	emit(Event{Kind: "invitation", Link: "private-fixture", Expires: time.Now().Add(time.Minute)})
	check("4 streams")
	emit(Event{Kind: "pending", Pending: Pending{ID: "private-fixture-next", Key: "new"}})
	check("request IDs")
	emit(Event{Kind: "pairing_closed"})
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
	check("For a new phone")
}

func TestPhoneStoreCodes(t *testing.T) {
	expected := map[int]struct {
		button int
		url    string
	}{
		idPlayQR:  {idPlayStore, "https://play.google.com/store/apps/details?id=com.maskarauder.micdrop"},
		idAppleQR: {idAppleStore, "https://apps.apple.com/us/app/micdrop-audio/id6834570593"},
	}
	for _, card := range storeCards {
		target, ok := expected[card.qr]
		if !ok || card.button != target.button || storeURL(card.button) != target.url {
			t.Fatalf("store card does not match the official destination: %+v", card)
		}
		code, err := qrcode.New(target.url, qrcode.Medium)
		if err != nil || !reflect.DeepEqual(card.bitmap(), code.Bitmap()) {
			t.Fatalf("wrong QR for %s", card.title)
		}
		pixels, size := renderStoreQR(card.bitmap())
		if size != 368 || len(pixels) != size*size*4 {
			t.Fatalf("bad store QR dimensions for %s", card.title)
		}
		for y := 0; y < size; y += 2 {
			for x := 0; x < size; x += 2 {
				i := 4 * (y*size + x)
				if pixels[i] != pixels[i+4] || pixels[i] != pixels[i+size*4] || pixels[i] != pixels[i+size*4+4] {
					t.Fatalf("half pixel at (%d,%d) in %s", x, y, card.title)
				}
			}
		}
		delete(expected, card.qr)
	}
	if len(expected) != 0 {
		t.Fatalf("missing store code: %v", expected)
	}
	for _, id := range []int{idGetApp, idQR, idPair, idCopy, idApprove, idPlayQR, idAppleQR, 0} {
		if storeURL(id) != "" {
			t.Fatalf("unexpected store action on control %d", id)
		}
	}
}
