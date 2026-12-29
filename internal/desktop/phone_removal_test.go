// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"strings"
	"testing"
	"time"
)

func checkRemovalDuringDecision(emit func(Event), wait func(func() bool), read func(int) string, enabled func(int) bool, click func(int)) {
	emit(Event{Kind: "phones", Phones: []Phone{{Name: "A phone", Key: strings.Repeat("1", 64)}}})
	emit(Event{Kind: "pending", Pending: Pending{ID: "to-reject", Key: strings.Repeat("2", 64)}})
	wait(func() bool {
		return enabled(idRemove) && enabled(idReject) && strings.Contains(read(idQR), "to-reject")
	})
	click(idReject)
	wait(func() bool {
		return !enabled(idRemove) && !enabled(idPair) && !enabled(idApprove) && !enabled(idReject) &&
			strings.Contains(read(idPending), decisionWait)
	})
	emit(Event{Kind: "pairing_closed", Message: "Pairing request rejected."})
	wait(func() bool {
		return enabled(idRemove) && enabled(idPair) && strings.Contains(read(idQR), "Pair a phone")
	})
	click(idPair)
}

func TestPhoneRemovalWaitsForDecision(t *testing.T) {
	for _, action := range []string{"approve", "reject"} {
		t.Run(action, func(t *testing.T) {
			c, emit, commands := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Key: "saved"}}})
			emit(Event{Kind: "invitation", Link: "fixture", Expires: time.Now().Add(time.Minute)})
			emit(Event{Kind: "pending", Pending: Pending{ID: "visible", Key: "request"}})
			if err := c.Command(Command{Action: action, Value: "visible"}); err != nil {
				t.Fatal(err)
			}
			<-commands
			if err := c.Command(Command{Action: "revoke", Value: "saved"}); err == nil || len(commands) != 0 {
				t.Fatal("removal queued before the decision was confirmed")
			}
			emit(Event{Kind: "pairing_error", Pending: Pending{ID: "visible"}, Message: "try again"})
			if err := c.Command(Command{Action: "revoke", Value: "saved"}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPhoneRemovalQueueAndStop(t *testing.T) {
	c, emit, commands := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "saved"}, {Key: "other"}}})
	emit(Event{Kind: "invitation", Link: "fixture", Expires: time.Now().Add(time.Minute)})
	for range cap(commands) {
		if err := c.Command(Command{Action: "pair"}); err != nil {
			t.Fatal(err)
		}
	}
	revoke := Command{Action: "revoke", Value: "saved"}
	if c.Command(revoke) == nil || c.Snapshot().Link == "" || c.Snapshot().pairingBusy() {
		t.Fatal("full queue hid an active invitation")
	}
	for len(commands) > 0 {
		<-commands
	}
	if err := c.Command(revoke); err != nil {
		t.Fatal(err)
	}
	if err := c.Command(Command{Action: "device_audio", Value: "other", Audio: &DeviceAudioState{Muted: true}}); err != nil {
		t.Fatal("another phone's audio controls were blocked", err)
	}
	emit(Event{Kind: "pairing_failed"})
	<-c.Stop()
	if s := c.Snapshot(); !s.Failed || s.pairingBusy() || s.Message != pairingSaveFailure {
		t.Fatalf("failed removal hid the save error: %+v", s)
	}
}

func TestPhoneRemovalMissingKeyAfterExpiry(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "saved"}}})
	emit(Event{Kind: "invitation", Link: "fixture", Expires: time.Now().Add(time.Minute)})
	if err := c.Command(Command{Action: "revoke", Value: "saved"}); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.state.Expires = time.Now().Add(-time.Second)
	c.mu.Unlock()
	if s := c.Snapshot(); !s.pairingBusy() || s.Message != removalWait {
		t.Fatal("expiry offered a new invitation during removal")
	}
	emit(Event{Kind: "message", Message: "paired device not found"})
	if s := c.Snapshot(); !s.pairingBusy() || s.Message != "paired device not found" {
		t.Fatal("error cleared the wait before the host list arrived")
	}
	emit(Event{Kind: "phones"})
	if s := c.Snapshot(); s.pairingBusy() || s.Message != "paired device not found" {
		t.Fatal("the host list did not end removal with the error visible")
	}
}

func TestPhoneRemovalWaitsForList(t *testing.T) {
	for _, start := range []string{"code", "request"} {
		t.Run(start, func(t *testing.T) {
			c, emit, commands := testController(t, nil)
			phones := []Phone{{Key: "saved"}, {Key: "other"}}
			emit(Event{Kind: "phones", Phones: phones})
			emit(Event{Kind: "invitation", Link: "fixture", Expires: time.Now().Add(time.Minute)})
			request := Event{Kind: "pending", Pending: Pending{ID: "visible", Key: "request"}}
			if start == "request" {
				emit(request)
			}
			old := c.Snapshot()
			view := pairingView{link: old.Link, pending: old.Pending}
			if err := c.Command(Command{Action: "revoke", Value: "saved"}); err != nil {
				t.Fatal(err)
			}
			<-commands
			check := func() {
				t.Helper()
				s := c.Snapshot()
				if s.Link != "" || s.Pending.ID != "" || view.canCopy(s) || view.canDecide(s) ||
					!strings.Contains(s.pendingText("\n"), "remove") || len(c.Notices()) != 0 {
					t.Errorf("removal still offers a code or decision: %+v", s)
				}
			}
			check()
			emit(request) // A new scan, or a repeated event, before the host processes removal.
			emit(Event{Kind: "phones", Phones: phones})
			check()
			for _, cmd := range []Command{
				{Action: "pair"}, {Action: "approve", Value: "visible"}, {Action: "reject", Value: "visible"},
				{Action: "revoke", Value: "saved"}, {Action: "revoke", Value: "other"},
			} {
				if err := c.Command(cmd); err == nil {
					t.Fatalf("removal allowed conflicting %s", cmd.Action)
				}
			}
			if len(commands) != 0 {
				t.Fatal("unexpected commands")
			}
			emit(Event{Kind: "pairing_closed", Message: "Removed"})
			check()
			emit(Event{Kind: "phones", Phones: phones[1:]})
			if s := c.Snapshot(); len(s.Phones) != 1 || s.Message != "Removed" || s.pendingText("\n") != "No pending approval." {
				t.Fatalf("removal did not finish: %+v", s)
			}
			if err := c.Command(Command{Action: "pair"}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
