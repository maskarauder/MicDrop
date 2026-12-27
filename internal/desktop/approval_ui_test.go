// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"strings"
	"time"
)

func checkFullPhoneListControls(emit func(Event), wait func(func() bool), read func(int) string, enabled func(int) bool, firstKey string) {
	phones := fullPhoneList()
	phones[0] = Phone{Name: "A phone", Key: firstKey}
	emit(Event{Kind: "phones", Phones: phones})
	emit(Event{Kind: "pending", Pending: Pending{ID: "new-phone", Key: strings.Repeat("f", 64), Name: "Phone"}})
	wait(func() bool {
		text := read(idPending)
		return strings.HasPrefix(text, PairingListFull) && strings.Contains(text, "new-phone") &&
			!enabled(idApprove) && enabled(idReject) && enabled(idRemove)
	})
	emit(Event{Kind: "invitation", Link: "micdrop://pair/v1/test-fixture-known", Expires: time.Now().Add(time.Minute)})
	emit(Event{Kind: "pending", Pending: Pending{ID: "known-phone", Key: firstKey, Name: "New name"}})
	wait(func() bool {
		text := read(idPending)
		return !strings.Contains(text, PairingListFull) && strings.Contains(text, "known-phone") &&
			enabled(idApprove) && enabled(idReject)
	})
	emit(Event{Kind: "invitation", Link: "micdrop://pair/v1/test-fixture-not-a-credential", Expires: time.Now().Add(time.Minute)})
	wait(func() bool {
		return read(idPending) == "No pending approval." && !enabled(idApprove) && !enabled(idReject)
	})
}
