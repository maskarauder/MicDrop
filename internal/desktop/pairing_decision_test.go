// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"strings"
	"testing"
	"time"
)

func TestPairingWaitsForDecisionResult(t *testing.T) {
	for _, action := range []string{"approve", "reject"} {
		t.Run(action, func(t *testing.T) {
			c, emit, commands := testController(t, nil)
			emit(Event{Kind: "phones"})
			emit(Event{Kind: "invitation", Link: "fixture", Expires: time.Now().Add(time.Minute)})
			request := Pending{ID: "first"}
			emit(Event{Kind: "pending", Pending: request})
			if err := c.Command(Command{Action: action, Value: request.ID}); err != nil {
				t.Fatal(err)
			}
			// Even after the worker picks it up, the decision is unresolved.
			if cmd := <-commands; cmd.Action != action || cmd.Value != request.ID {
				t.Fatal("wrong pairing decision", cmd)
			}
			state := c.Snapshot()
			view := pairingView{link: state.Link, pending: state.Pending}
			if len(c.Notices()) != 0 {
				t.Error("obsolete approval notification after a decision")
			}
			if view.canDecide(state) || !strings.Contains(state.Message, "Waiting") {
				t.Errorf("desktop still offers a decision: %q", state.Message)
			}
			_, qr := view.qrDisplay()
			if !strings.Contains(qr, request.ID) || strings.Contains(qr, "Reject") ||
				!strings.Contains(state.pendingText("\n"), "Waiting") ||
				strings.Contains((&desktopWindow{}).deviceMetrics(state, DeviceConnection{}, false), "Approve") {
				t.Error("pending controls still ask for another decision")
			}
			emit(Event{Kind: "message", Message: "Another phone disconnected."})
			for _, again := range []string{"approve", "reject", "pair"} {
				if c.Command(Command{Action: again, Value: request.ID}) == nil || len(commands) != 0 {
					t.Errorf("queued %s after %s before receiving a result", again, action)
				}
			}
			emit(Event{Kind: "pairing_closed", Message: "Decision complete."})
			if s := c.Snapshot(); s.Pending.ID != "" || s.Message != "Decision complete." {
				t.Fatal("decision result lost")
			}
		})
	}
}

func TestPairingDecisionRetry(t *testing.T) {
	c, emit, commands := testController(t, nil)
	request := Pending{ID: "current"}
	emit(Event{Kind: "invitation", Link: "fixture", Expires: time.Now().Add(time.Minute)})
	emit(Event{Kind: "pending", Pending: request})
	for range cap(commands) {
		if err := c.Command(Command{Action: "pair"}); err != nil {
			t.Fatal(err)
		}
	}
	approve := Command{Action: "approve", Value: request.ID}
	if c.Command(approve) == nil || c.Snapshot().Pending != request {
		t.Fatal("full queue should leave the decision available")
	}
	for len(commands) > 0 {
		<-commands
	}
	if err := c.Command(approve); err != nil {
		t.Fatal(err)
	}
	<-commands
	emit(Event{Kind: "pairing_error", Pending: Pending{ID: "old"}, Message: "Earlier failure."})
	if s := c.Snapshot(); !s.Pending.deciding || s.Message == "Earlier failure." {
		t.Fatal("an unrelated failure unlocked the current request")
	}
	emit(Event{Kind: "pairing_error", Pending: request, Message: PairingListFull})
	emit(Event{Kind: "phones", Phones: fullPhoneList()})
	if s := c.Snapshot(); s.Pending != request || !s.needsPairingSlot() || s.Message != PairingListFull {
		t.Fatal("failed approval should leave Reject available")
	}
	if err := c.Command(Command{Action: "reject", Value: request.ID}); err != nil {
		t.Fatal(err)
	}
}

func TestPairingDecisionExpiresInQueue(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "invitation", Link: "fixture", Expires: time.Now().Add(time.Minute)})
	request := Pending{ID: "first"}
	emit(Event{Kind: "pending", Pending: request})
	if err := c.Command(Command{Action: "approve", Value: request.ID}); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	c.state.Expires = time.Now().Add(-time.Second)
	c.mu.Unlock()
	emit(Event{Kind: "pairing_error", Pending: request, Message: "no matching live pairing request"})
	if s := c.Snapshot(); s.Pending.ID != "" || !strings.Contains(s.Message, "Pair a phone") {
		t.Fatalf("expired request lost recovery guidance: %q", s.Message)
	}
}
