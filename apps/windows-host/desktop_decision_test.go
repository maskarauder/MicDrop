// SPDX-License-Identifier: MPL-2.0

package main

import (
	"strings"
	"testing"

	"github.com/maskarauder/MicDrop/internal/desktop"
	"github.com/maskarauder/MicDrop/internal/pairing"
)

func TestDesktopPairingDecisionErrorNamesRequest(t *testing.T) {
	manager, err := pairing.New(&qrTestStore{}, strings.Repeat("a", 64), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"approve", "reject"} {
		var events []desktop.Event
		ui := desktopStream{Emit: func(e desktop.Event) { events = append(events, e) }}
		cmd := desktop.Command{Action: action, Value: "expired"}
		ui.command(cmd, manager, nil, "", 0, nil)
		if len(events) != 2 || events[0].Kind != "pairing_error" || events[0].Pending.ID != cmd.Value ||
			events[0].Message == "" || events[1].Kind != "phones" {
			t.Errorf("%s failed without a matching result: %+v", action, events)
		}
	}
}
