// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"strings"
	"testing"
	"time"
)

func checkFirstPhoneHints(t *testing.T, emit func(Event), wait func(func() bool), read func(int) string, click func(int)) {
	t.Helper()
	// A first host run sends ready, then its empty approval list.
	const ready = "LAN control: 192.168.1.41:9844"
	emit(Event{Kind: "ready", Message: ready})
	emit(Event{Kind: "phones"})
	wait(func() bool { return read(idMessage) == ready && read(idDeviceMetrics) != "" })
	check := func(parts ...string) {
		t.Helper()
		hint := read(idDeviceMetrics)
		for _, part := range parts {
			if !strings.Contains(hint, part) {
				t.Errorf("empty device list shows %q, want %q", hint, part)
				return
			}
		}
	}
	check("Phones", "Pair a phone", "Play desktop audio")
	click(idPhones)
	click(idPair)
	wait(func() bool { return read(idExpiry) != "Pairing is closed." })
	// The header and footer stay visible alongside the public store codes.
	// Neither should send a user to scan those codes inside MicDrop.
	click(idGetApp)
	check("Scan", "Phones", "paste", "Connect")
	checkStoreStep := func(want string) {
		t.Helper()
		step := read(idStoreNext)
		if !strings.Contains(step, want) || strings.Contains(step, "Pair a phone") {
			t.Errorf("Get phone app shows %q during an invitation, want %q without a replacement prompt", step, want)
		}
	}
	checkStoreStep("private code")
	if prompt := read(idMessage); !strings.Contains(prompt, "Phones") || !strings.Contains(prompt, "MicDrop") {
		t.Errorf("pairing prompt on Get phone app does not identify the private QR: %q", prompt)
	}
	click(idPhones)
	emit(Event{Kind: "pending", Pending: Pending{ID: "first-request", Name: "Test phone", Key: strings.Repeat("3", 64)}})
	wait(func() bool { return strings.Contains(read(idPending), "first-request") })
	check("request IDs", "Approve only", "Reject")
	click(idGetApp)
	checkStoreStep("request IDs")
	emit(Event{Kind: "invitation", Link: "micdrop://pair/v1/test-fixture-known", Expires: time.Now().Add(time.Minute)})
	wait(func() bool { return read(idPending) == "No pending approval." })
	check("Scan", "Phones", "Connect")
	checkStoreStep("private code")
	// The public codes stay available while the next step follows capacity.
	// Keep the first phone selected for the next part of the native fixture.
	phones := fullPhoneList()
	phones[0] = Phone{Name: "A phone", Key: strings.Repeat("1", 64)}
	emit(Event{Kind: "phones", Phones: phones})
	wait(func() bool { return strings.Contains(read(idStoreNext), "16 saved") })
	checkStoreStep("16 saved")
	for i, p := range phones[:4] {
		id := uint64(i + 40)
		emit(Event{Kind: "session_begin", Session: id, PhoneKey: p.Key})
		emit(Event{Kind: "session_status", Session: id, State: "connected"})
	}
	wait(func() bool { return strings.Contains(read(idStoreNext), "4 streams") })
	checkStoreStep("4 streams")
	for i := range phones[:4] {
		emit(Event{Kind: "session_end", Session: uint64(i + 40), Message: "receiver_stop"})
	}
	wait(func() bool { return strings.Contains(read(idStoreNext), "16 saved") })
	checkStoreStep("16 saved")
	// Start the approval checks below with a fresh scan prompt. The last
	// session's Stop message otherwise takes precedence in the footer.
	emit(Event{Kind: "invitation", Link: "micdrop://pair/v1/test-next-request", Expires: time.Now().Add(time.Minute)})
	wait(func() bool { return read(idMessage) == invitationPrompt })
	click(idPhones)
}

func checkFullPhoneListControls(emit func(Event), wait func(func() bool), read func(int) string, enabled func(int) bool, firstKey string) {
	wait(func() bool { return enabled(idCopy) && read(idQR) == "" })
	phones := fullPhoneList()
	phones[0] = Phone{Name: "A phone", Key: firstKey}
	emit(Event{Kind: "phones", Phones: phones})
	emit(Event{Kind: "pending", Pending: Pending{ID: "new-phone", Key: strings.Repeat("f", 64), Name: "Phone"}})
	wait(func() bool {
		text := read(idPending)
		return strings.HasPrefix(text, PairingListFull) && strings.Contains(text, "new-phone") &&
			!enabled(idApprove) && enabled(idReject) && enabled(idRemove) &&
			!enabled(idCopy) && strings.Contains(read(idQR), "new-phone") && read(idMessage) == PairingListFull
	})
	emit(Event{Kind: "invitation", Link: "micdrop://pair/v1/test-fixture-known", Expires: time.Now().Add(time.Minute)})
	emit(Event{Kind: "pending", Pending: Pending{ID: "known-phone", Key: firstKey, Name: "New name"}})
	wait(func() bool {
		text := read(idPending)
		return !strings.Contains(text, PairingListFull) && strings.Contains(text, "known-phone") &&
			enabled(idApprove) && enabled(idReject) && !enabled(idCopy) &&
			strings.Contains(read(idQR), "known-phone") && strings.Contains(read(idMessage), "Reject")
	})
	emit(Event{Kind: "pairing_closed", Message: "Pairing request rejected."})
	wait(func() bool {
		return !enabled(idCopy) && !enabled(idApprove) && !enabled(idReject) &&
			strings.Contains(read(idQR), "Pair a phone") && !strings.Contains(read(idQR), "known-phone")
	})
	emit(Event{Kind: "invitation", Link: "micdrop://pair/v1/test-fixture-not-a-credential", Expires: time.Now().Add(time.Minute)})
	wait(func() bool {
		return read(idPending) == "No pending approval." && !enabled(idApprove) && !enabled(idReject) &&
			enabled(idCopy) && read(idQR) == ""
	})
}
