// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"strings"
	"testing"

	"github.com/maskarauder/MicDrop/internal/phonecontrol"
)

func TestPhoneEditorFirstReportAfterReselection(t *testing.T) {
	editor := phoneSettingsEditor{session: 9}
	row := DeviceConnection{Session: 9, Settings: controlSnapshot()}
	if !editor.canLoadFirstReport(row) {
		t.Fatal("a fresh session's first report must load")
	}
	row.SettingsCommandID = strings.Repeat("b", 32)
	if editor.canLoadFirstReport(row) {
		t.Fatal("no acknowledgment bypassed Reload")
	}
	row.Settings.Ack = &phonecontrol.Ack{ID: strings.Repeat("a", 32), Status: "applied"}
	if editor.canLoadFirstReport(row) {
		t.Fatal("a previous acknowledgment bypassed Reload")
	}
	row.Settings.Ack.ID = row.SettingsCommandID
	for _, status := range []string{"applied", "rejected"} {
		row.Settings.Ack.Status = status
		if !editor.canLoadFirstReport(row) {
			t.Fatalf("a confirmed %s edit did not load", status)
		}
	}
	editor.stale = true
	if editor.canLoadFirstReport(row) {
		t.Fatal("a subsequent report bypassed Reload after an observed timeout")
	}
}
