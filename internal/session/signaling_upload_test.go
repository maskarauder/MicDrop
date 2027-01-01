// SPDX-License-Identifier: MPL-2.0
package session

import (
	"net/http"
	"testing"
	"time"
)

func TestAudioControlsDuringSignalingUpload(t *testing.T) {
	const answer = `{"version":3,"sdp":"test answer"}`
	for _, upload := range []struct {
		path, body        string
		answers, restarts int
	}{
		{"/answer", answer, 0, 0},
		{"/recover-offer", firstRestart, 1, 0},
		{"/recover-answer", restartAnswer, 1, 1},
	} {
		for _, action := range []string{"phone_stop", "host_stop", "watchdog", "mute"} {
			if action == "mute" && upload.path != "/recover-offer" {
				continue // Only a restart request can arrive with the cable still open.
			}
			t.Run(upload.path[1:]+"/"+action, func(t *testing.T) {
				h, _, _ := microphoneHost(t)
				now := time.Now()
				h.now = func() time.Time { return now }
				peer := &restartPeer{}
				peer.status.State, peer.status.MicrophoneMuted = "connected", true
				h.EnableMicrophoneReturn(func(time.Time, OfferOptions) (Resources, error) {
					return Resources{Peer: peer}, nil
				})
				token, current := microphoneClaim(t, h)
				post := func(path, body string) int {
					return microphoneCall(h, "phone", path, token, body).Code
				}
				if upload.answers != 0 && post("/answer", answer) != http.StatusOK {
					t.Fatal("initial answer")
				}
				if upload.restarts != 0 && post("/recover-offer", firstRestart) != http.StatusOK {
					t.Fatal("restart")
				}
				if action == "mute" && (post("/microphone", `{"version":3,"muted":false}`) != http.StatusOK || peer.status.MicrophoneMuted) {
					t.Fatal("microphone did not open")
				}

				s := current.server
				lastSeen := s.lastSeen
				finish := stallUpload(t, h, token, upload.path, upload.body)
				wantReason := "receiver_stop"
				if action == "watchdog" {
					switch upload.path {
					case "/answer":
						now = s.claimedAt.Add(s.setupLimit() + time.Second)
						wantReason = "pairing_timeout"
					case "/recover-offer":
						now = lastSeen.Add(s.heartbeatLimit() + time.Second)
						wantReason = "receiver_timeout"
					case "/recover-answer":
						now = s.disconnectedAt.Add(s.recoveryLimit())
						wantReason = "audio_session_lost"
					}
				} else if action == "host_stop" {
					wantReason = "host_stopped"
				}
				done := make(chan bool, 1)
				go func() {
					switch action {
					case "phone_stop":
						done <- post("/stop", "{}") == http.StatusOK
					case "host_stop":
						h.Close("host_stopped")
						done <- true
					case "watchdog":
						_, err := h.CheckAll()
						done <- err == nil
					case "mute":
						done <- h.SetHostAudioMute("phone", true, false) == nil
					}
				}()
				select {
				case ok := <-done:
					if !ok {
						t.Fatal("control failed")
					}
				case <-time.After(2 * time.Second):
					t.Error("audio control waited for the signaling body")
					finish()
					select {
					case <-done:
					case <-time.After(2 * time.Second):
						t.Fatal("audio control did not finish after the upload")
					}
					return
				}
				if action == "mute" {
					if !peer.status.MicrophoneMuted || finish() != http.StatusOK || !peer.status.MicrophoneMuted || peer.restarts != 1 {
						t.Fatal("desktop Mute did not survive the restart")
					}
					return
				}
				waitSession(t, current)
				if finish() != http.StatusGone || s.EndReason() != wantReason || s.lastSeen != lastSeen ||
					peer.answers != upload.answers || peer.restarts != upload.restarts {
					t.Fatalf("late upload changed the session, reason %q, answers %d, restarts %d", s.EndReason(), peer.answers, peer.restarts)
				}
			})
		}
	}
}
