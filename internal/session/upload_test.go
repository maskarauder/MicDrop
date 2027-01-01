// SPDX-License-Identifier: MPL-2.0
package session

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type stalledBody struct {
	*strings.Reader
	entered, release chan struct{}
	once             sync.Once
}

func (b *stalledBody) Read(p []byte) (int, error) {
	b.once.Do(func() {
		close(b.entered)
		<-b.release
	})
	return b.Reader.Read(p)
}

// Park an authenticated request inside the JSON decoder, as during a Wi-Fi handoff.
func stallUpload(t *testing.T, h *Host, token, path, body string) func() int {
	t.Helper()
	b := &stalledBody{Reader: strings.NewReader(body), entered: make(chan struct{}), release: make(chan struct{})}
	r := httptest.NewRequest("POST", "https://paired.test"+path, b)
	r.Header.Set("X-Test-Verified-Identity", "phone")
	r.Header.Set("Authorization", "Bearer "+token)
	done := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		done <- w.Code
	}()
	finish := sync.OnceValue(func() int {
		close(b.release)
		select {
		case code := <-done:
			return code
		case <-time.After(2 * time.Second):
			t.Error("upload did not finish")
			return 0
		}
	})
	t.Cleanup(func() { finish() })
	select {
	case <-b.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("upload never started")
	}
	return finish
}

func uploadReport() string {
	body := strings.Replace(androidReport, `"version":1`, `"version":3`, 1)
	return strings.Replace(body, `"metrics":`, `"microphone":{"state":"running","route":"built-in microphone","sample_rate_hz":48000,"channels":1},"metrics":`, 1)
}

func TestStalledStatusAllowsAudioShutdown(t *testing.T) {
	for _, action := range []string{"mute", "stop", "watchdog"} {
		t.Run(action, func(t *testing.T) {
			h, peer, _ := microphoneHost(t)
			now := time.Now()
			h.now = func() time.Time { return now }
			token, current := microphoneClaim(t, h)
			if microphoneCall(h, "phone", "/answer", token, `{"version":3,"sdp":"answer"}`).Code != 200 ||
				microphoneCall(h, "phone", "/microphone", token, `{"version":3,"muted":false}`).Code != 200 || peer.status.MicrophoneMuted {
				t.Fatal("microphone setup")
			}
			now = now.Add(current.server.heartbeatLimit() - time.Second)
			finish := stallUpload(t, h, token, "/status", uploadReport())
			switch action {
			case "mute":
				muted := make(chan error, 1)
				go func() { muted <- h.SetHostAudioMute("phone", true, false) }()
				select {
				case err := <-muted:
					if err != nil || !peer.status.MicrophoneMuted {
						t.Fatal("desktop Mute failed", err)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("desktop Mute waited for status body")
				}
				if finish() != http.StatusOK || !peer.status.MicrophoneMuted {
					t.Fatal("status upload changed the microphone")
				}
				return
			case "stop":
				stopped := make(chan int, 1)
				go func() { stopped <- microphoneCall(h, "phone", "/stop", token, `{}`).Code }()
				select {
				case code := <-stopped:
					if code != http.StatusOK {
						t.Fatal("Stop failed", code)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("Stop waited for status body")
				}
			case "watchdog":
				now = now.Add(2 * time.Second)
				if err := h.StartChecks(false, nil); err != nil {
					t.Fatal(err)
				}
			}
			waitSession(t, current)
			if w := microphoneCall(h, "phone", "/offer", "", `{"version":3}`); w.Code != 200 {
				t.Fatal("reconnect", w.Code)
			}
			if finish() != http.StatusGone || current.server.lastReport != 0 || peer.closes.Load() != 1 {
				t.Fatal("late upload reached a closed session")
			}
		})
	}
}

func TestStalledPhoneUnmuteYieldsToMuteAndStop(t *testing.T) {
	for _, action := range []string{"desktop_mute", "phone_stop"} {
		t.Run(action, func(t *testing.T) {
			h, peer, _ := microphoneHost(t)
			token, current := microphoneClaim(t, h)
			if microphoneCall(h, "phone", "/answer", token, `{"version":3,"sdp":"answer"}`).Code != http.StatusOK {
				t.Fatal("answer")
			}
			// While the phone's Unmute is still arriving, keep the cable closed.
			finish := stallUpload(t, h, token, "/microphone", `{"version":3,"muted":false}`)
			done := make(chan bool, 1)
			go func() {
				if action == "phone_stop" {
					done <- microphoneCall(h, "phone", "/stop", token, `{}`).Code == http.StatusOK
					return
				}
				result, err := h.ApplyHostAudioMute("phone", true, false)
				done <- err == nil && result.Active && result.Applied.Muted && !result.Stale
			}()
			var ok bool
			select {
			case ok = <-done:
			case <-time.After(2 * time.Second):
				t.Error("audio shutdown waited for the Unmute body")
				finish() // Inspect the actual gate changes even on failure.
				ok = <-done
			}
			if !ok {
				t.Fatal("audio shutdown failed")
			}
			want := http.StatusOK // Acknowledge the phone's request while enforcing desktop Mute.
			if action == "phone_stop" {
				waitSession(t, current)
				want = http.StatusGone
			}
			if got := finish(); got != want || slices.Contains(peer.controls, false) || !peer.status.MicrophoneMuted {
				t.Fatalf("late Unmute returned %d, want %d with the cable continuously muted, mute calls %v", got, want, peer.controls)
			}
		})
	}
}

func TestStalledPhoneControlsStayOrdered(t *testing.T) {
	for _, first := range []string{"/status", "/microphone", "/stop"} {
		t.Run(strings.TrimPrefix(first, "/"), func(t *testing.T) {
			h, peer, _ := microphoneHost(t)
			token, _ := microphoneClaim(t, h)
			if microphoneCall(h, "phone", "/answer", token, `{"version":3,"sdp":"answer"}`).Code != 200 {
				t.Fatal("answer")
			}
			body, next := `{"version":3,"muted":false}`, `{"version":3,"muted":true}`
			path := "/microphone"
			want := http.StatusOK
			switch first {
			case "/status":
				path, body = "/status", uploadReport()
				next = strings.Replace(body, `"sequence":1`, `"sequence":2`, 1)
			case "/stop":
				body, next, want = `{}`, body, http.StatusGone
			}
			finish := stallUpload(t, h, token, first, body)
			reply := make(chan int, 1)
			go func() { reply <- microphoneCall(h, "phone", path, token, next).Code }()
			select {
			case code := <-reply:
				t.Fatalf("later control overtook %s, got %d", first, code)
			case <-time.After(30 * time.Millisecond):
			}
			if finish() != http.StatusOK {
				t.Fatal("first request failed")
			}
			select {
			case got := <-reply:
				if got != want || !peer.status.MicrophoneMuted {
					t.Fatal("unexpected status or microphone state after the upload", got)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("later control never completed")
			}
		})
	}
}

func TestRevokeRetiresUploadingSessionBeforeAsyncCleanup(t *testing.T) {
	h, _, authority := phoneControlHost(t, nil)
	token, current := phoneControlClaim(t, h, "phone", true)
	finish := stallUpload(t, h, token, "/status", settingsBody(settingsSnapshot()))
	// Keep asynchronous teardown from taking the lock while we check that
	// Revoke invalidated this session before returning.
	current.server.mu.Lock()
	authority.revoked.Store(true)
	h.Revoke("phone")
	stillActive := current.server.hasSession("Bearer " + token)
	current.server.mu.Unlock()
	if stillActive || finish() != http.StatusGone {
		t.Fatal("revoked phone could finish a pending upload")
	}
	waitSession(t, current)
	control, _, _ := current.server.phoneSettings.View(time.Now())
	if current.server.EndReason() != "device_revoked" || control != nil {
		t.Fatal("late upload changed the revoked session")
	}
}
