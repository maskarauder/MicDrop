package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestPairingCommandsSurvivesOversizedLine(t *testing.T) {
	// Every real pairing invitation link exceeds 256 bytes (265-400+ bytes).
	// Accidentally pasting one into stdin must not permanently close CLI commands.
	oversizedLink := "micdrop://pair/v1/" + strings.Repeat("A", 300)
	hugeLine := strings.Repeat("B", 64*1024)
	input := strings.NewReader(
		oversizedLink + "\n" +
			"approve 0123456789ab\n" +
			hugeLine + "\r\n" +
			"quit\n",
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var got []string
	for line := range pairingCommands(ctx, input) {
		got = append(got, line)
	}

	var approved, quit bool
	for _, line := range got {
		switch line {
		case "approve 0123456789ab":
			approved = true
		case "quit":
			quit = true
		}
	}
	if !approved || !quit {
		t.Fatalf("commands after oversized stdin line were lost; got=%q", got)
	}
	if len(got) != 4 {
		t.Fatalf("got %d lines (%q), want 4 (two oversized fallbacks + approve + quit)", len(got), got)
	}
	var out, errBuf bytes.Buffer
	if pairingCommand(got[0], nil, nil, "", 0, &out, &errBuf) {
		t.Fatal("oversized line unexpectedly requested quit")
	}
	if !strings.Contains(out.String(), pairingHelp) {
		t.Fatalf("oversized line did not print pairing help: %q", out.String())
	}
}
