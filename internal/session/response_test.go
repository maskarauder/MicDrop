package session

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/rtc"
)

func TestTrickleStatusHTTP10HasExplicitLengthAcrossCandidateAcknowledgment(t *testing.T) {
	s, peer, token := newTrickleSession(t)
	peer.local = trickleDescription
	for i := 0; i < 6; i++ {
		peer.local += fmt.Sprintf("a=candidate:%d 1 udp 2122260223 2001:db8:1234:5678::%d 5000 typ host generation 0 ufrag host network-id 2 network-cost 10\r\n", i, i+1)
	}
	peer.status.MediaTransport = &rtc.MediaTransport{Version: 1, LocalCandidate: "host", RemoteCandidate: "host", CandidateProtocol: "udp", RelayProtocol: "not_applicable"}
	peer.status.ICEGathering = &rtc.ICEGathering{Result: "trickle", MediaSections: 1}
	server := httptest.NewTLSServer(s)
	defer server.Close()
	tlsConfig := server.Client().Transport.(*http.Transport).TLSClientConfig
	for _, ack := range []int{0, 6} {
		body := strings.Replace(iceStatus(), `"ack":0`, fmt.Sprintf(`"ack":%d`, ack), 1)
		conn, err := tls.Dial("tcp", server.Listener.Addr().String(), tlsConfig)
		if err != nil {
			t.Fatal(err)
		}
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		_, err = fmt.Fprintf(conn, "POST /status HTTP/1.0\r\nHost: paired.test\r\nConnection: close\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", token, len(body), body)
		if err != nil {
			conn.Close()
			t.Fatal(err)
		}
		response, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			conn.Close()
			t.Fatal(err)
		}
		payload, err := io.ReadAll(response.Body)
		response.Body.Close()
		conn.Close()
		if err != nil || response.StatusCode != http.StatusOK {
			t.Fatalf("status response failed: code=%d err=%v", response.StatusCode, err)
		}
		if ack == 0 && len(payload) <= 2048 {
			t.Fatal("fixture must exceed Go's automatic Content-Length buffer")
		}
		if response.ContentLength != int64(len(payload)) || len(response.TransferEncoding) != 0 {
			t.Fatalf("status must finish without transport EOF: Content-Length=%d body=%d", response.ContentLength, len(payload))
		}
		var reply struct {
			State string       `json:"state"`
			ICE   rtc.ICEDelta `json:"ice"`
		}
		if json.Unmarshal(payload, &reply) != nil || reply.State != "connected" || reply.ICE.Ack != 1 || len(reply.ICE.Candidates) != 6-ack || !reply.ICE.Complete || peer.added != 1 {
			t.Fatal("status or idempotent ICE acknowledgment changed")
		}
	}
}

func TestResponseEncodingFailureDoesNotSendSuccessOrPartialJSON(t *testing.T) {
	w := httptest.NewRecorder()
	respond(w, map[string]float64{"invalid": math.NaN()})
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "invalid") || strings.Contains(w.Body.String(), "NaN") {
		t.Fatal("encoding failure must be a generic error, not successful or partial JSON")
	}
}

// A phone can lose its network after sending a request, leaving the
// handler blocked in the underlying transport until the write deadline.
type stalledReply struct {
	*httptest.ResponseRecorder
	entered, release chan struct{}
}

func (w *stalledReply) Write(data []byte) (int, error) {
	close(w.entered)
	<-w.release
	return w.ResponseRecorder.Write(data)
}

func TestStalledReplyDoesNotDelayAudioShutdown(t *testing.T) {
	for _, action := range []string{"mute-and-stop", "watchdog", "stop-reply"} {
		t.Run(action, func(t *testing.T) {
			h, peer, _ := microphoneHost(t)
			now := time.Now()
			h.now = func() time.Time { return now }
			token, current := microphoneClaim(t, h)
			if microphoneCall(h, "phone", "/answer", token, `{"version":3,"sdp":"answer"}`).Code != 200 ||
				microphoneCall(h, "phone", "/microphone", token, `{"version":3,"muted":false}`).Code != 200 || peer.status.MicrophoneMuted {
				t.Fatal("microphone setup")
			}
			r := httptest.NewRequest("GET", "https://paired.test/status", nil)
			if action == "stop-reply" {
				r = httptest.NewRequest("POST", "https://paired.test/stop", strings.NewReader(`{}`))
			}
			r.Header.Set("X-Test-Verified-Identity", "phone")
			r.Header.Set("Authorization", "Bearer "+token)
			w := &stalledReply{httptest.NewRecorder(), make(chan struct{}), make(chan struct{})}
			done := make(chan struct{})
			go func() {
				defer close(done)
				h.ServeHTTP(w, r)
			}()
			defer func() {
				close(w.release)
				<-done
				if w.Code != http.StatusOK || !json.Valid(w.Body.Bytes()) || w.Header().Get("Content-Length") != fmt.Sprint(w.Body.Len()) {
					t.Errorf("stalled response changed: code %d, length %d", w.Code, w.Body.Len())
				}
			}()
			select {
			case <-w.entered:
			case <-done:
				t.Fatal("handler returned without writing a reply")
			case <-time.After(2 * time.Second):
				t.Fatal("reply never reached the writer")
			}
			reason := "receiver_stop"
			switch action {
			case "mute-and-stop":
				muted := make(chan error, 1)
				go func() { muted <- h.SetHostAudioMute("phone", true, false) }()
				select {
				case err := <-muted:
					if err != nil || !peer.status.MicrophoneMuted {
						t.Fatalf("mute failed: %v", err)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("desktop Mute waited for the status reply")
				}
				if microphoneCall(h, "phone", "/stop", token, `{}`).Code != 200 {
					t.Fatal("Stop failed")
				}
			case "watchdog":
				reason = "receiver_timeout"
				now = now.Add(current.server.heartbeatLimit() + time.Millisecond)
				if err := h.StartChecks(false, nil); err != nil {
					t.Fatal(err)
				}
			}
			waitSession(t, current)
			if peer.closes.Load() != 1 || current.server.EndReason() != reason {
				t.Fatal("audio was not released exactly once with the expected reason")
			}
			// A stalled response must not retain the slot or affect a reconnect.
			if w := microphoneCall(h, "phone", "/offer", "", `{"version":3}`); w.Code != 200 {
				t.Fatal("slot not released", w.Code)
			}
		})
	}
}
