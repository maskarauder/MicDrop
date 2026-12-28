// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/pairing"
)

func fullPhoneList() []Phone {
	phones := make([]Phone, pairing.MaxDevices)
	for i := range phones {
		phones[i] = Phone{Name: "Phone", Key: fmt.Sprintf("%064x", i+1)}
	}
	return phones
}

func TestFullPhoneListAllowsRejectAndExistingKeysOnly(t *testing.T) {
	c, emit, commands := testController(t, nil)
	phones := fullPhoneList()
	emit(Event{Kind: "phones", Phones: phones})
	request := func(id, key string) {
		emit(Event{Kind: "invitation", Link: "test-" + id, Expires: time.Now().Add(time.Minute)})
		emit(Event{Kind: "pending", Pending: Pending{ID: id, Name: "Phone", Key: key}})
	}
	newKey := strings.Repeat("0", 62) + "ff" // Shares the displayed prefix with every saved key.
	request("new", newKey)
	err := c.Command(Command{Action: "approve", Value: "new"})
	if err == nil || !strings.Contains(err.Error(), "Remove phone") || !strings.Contains(err.Error(), "Pair a phone") {
		t.Fatalf("full phone list offered no desktop recovery before dispatch: %v", err)
	}
	if len(commands) != 0 || len(c.Snapshot().Phones) != len(phones) {
		t.Fatal("blocked approval changed the phone list or reached the backend")
	}
	notices := c.Notices()
	if len(notices) != 1 || !strings.Contains(notices[0].Message, "full") || strings.Contains(notices[0].Message, newKey) {
		t.Fatal("wrong notice for a full list", notices)
	}
	send := func(action, id string) {
		t.Helper()
		if err := c.Command(Command{Action: action, Value: id}); err != nil {
			t.Fatal(err)
		}
		if got := <-commands; got.Action != action || got.Value != id {
			t.Fatalf("unexpected command: %+v", got)
		}
	}
	send("reject", "new")
	emit(Event{Kind: "pairing_closed"})
	request("known", phones[len(phones)-1].Key)
	send("approve", "known")
	emit(Event{Kind: "pairing_closed"})
	emit(Event{Kind: "phones", Phones: phones[1:]})
	request("room", newKey)
	send("approve", "room")
}

func TestPendingRequestReplacesScanGuidanceOnly(t *testing.T) {
	c, emit, _ := testController(t, nil)
	invite := Event{Kind: "invitation", Link: "private-test-link", Expires: time.Now().Add(time.Minute)}
	pending := Event{Kind: "pending", Pending: Pending{ID: "abc123def456", Name: "Test phone", Key: "test-key"}}
	emit(invite)
	emit(pending)
	s := c.Snapshot()
	if s.Status != "Check request ID" || !strings.Contains(s.Message, "Reject") ||
		!strings.HasPrefix(s.pendingText("\n"), "Request ID: "+pending.Pending.ID+"\n") {
		t.Fatal("stale scan instructions or missing comparison guidance")
	}
	emit(Event{Kind: "phones", Phones: fullPhoneList()})
	if c.Snapshot().Message != PairingListFull {
		t.Fatal("approval offered while the list was full")
	}
	emit(Event{Kind: "message", Message: "Could not save."})
	if c.Snapshot().Message != "Could not save." {
		t.Fatal("pending prompt hid a newer error")
	}
	emit(Event{Kind: "pairing_closed", Message: "Pairing request rejected."})
	if got := c.Snapshot(); got.Status != "Ready for a paired phone" || got.Message != "Pairing request rejected." {
		t.Fatal("pending guidance remained after rejection")
	}

	emit(Event{Kind: "phones", Phones: []Phone{{Key: "listener"}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "listener"})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	emit(invite)
	emit(pending)
	if got := c.Snapshot(); got.Status != "Phone connected" || !strings.Contains(got.Message, "Approve") {
		t.Fatal("pairing another phone hid the active session or approval instructions")
	}
	emit(invite)
	if got := c.Snapshot(); got.Pending.ID != "" || got.Message != invitationPrompt || got.Status != "Phone connected" {
		t.Fatal("replacement code did not restore scanning")
	}
}
