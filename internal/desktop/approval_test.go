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
