package rtc

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func iceSDP(user string, count int) string {
	s := "v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=mid:0\r\na=ice-ufrag:" + user + "\r\n"
	for i := 0; i < count; i++ {
		s += fmt.Sprintf("a=candidate:%d 1 udp 123 192.0.2.1 %d typ host\r\n", i, 5000+i)
	}
	return s
}

func TestTricklePreservesOrderingAndRetriesLostAcknowledgment(t *testing.T) {
	a, b := &ICEExchange{}, &ICEExchange{}
	a.RemoteSections, _, _ = ParseICE(iceSDP("phone", 0))
	b.RemoteSections, _, _ = ParseICE(iceSDP("host", 0))
	if a.Observe(iceSDP("host", 35), true) != nil || b.Observe(iceSDP("phone", 2), true) != nil {
		t.Fatal("snapshot")
	}
	appliedA, appliedB := 0, 0
	applyA := func(ICECandidate) error { appliedA++; return nil }
	applyB := func(ICECandidate) error { appliedB++; return nil }
	first := a.Delta()
	if len(first.Candidates) != 16 || first.Complete {
		t.Fatal("unbounded/premature batch")
	}
	if b.Accept(first, applyB) != nil || b.Accept(first, applyB) != nil || appliedB != 16 {
		t.Fatal("lost response replay")
	}
	for i := 0; i < 4; i++ {
		if a.Accept(b.Delta(), applyA) != nil || b.Accept(a.Delta(), applyB) != nil {
			t.Fatal("exchange")
		}
	}
	if appliedA != 2 || appliedB != 35 || a.Ack != 35 || b.Ack != 2 || !a.RemoteComplete || !b.RemoteComplete {
		t.Fatal("incomplete exchange")
	}
}

func TestTrickleRejectsStaleConflictingAndUnboundedCandidatesBeforeNativeWork(t *testing.T) {
	sections, cs, _ := ParseICE(iceSDP("phone", 1))
	for _, mutate := range []func(*ICEDelta){
		func(d *ICEDelta) { d.Version = 2 }, func(d *ICEDelta) { d.Generation = 1 }, func(d *ICEDelta) { d.Offset = 1 },
		func(d *ICEDelta) { d.Ack = 1 }, func(d *ICEDelta) { d.Candidates[0].Ufrag = "old" },
		func(d *ICEDelta) { d.Candidates[0].MID = "wrong" }, func(d *ICEDelta) { d.Candidates[0].Index = 1 },
		func(d *ICEDelta) { d.Candidates[0].Candidate += " ufrag old" },
		func(d *ICEDelta) { d.Candidates[0].Candidate += "\r\na=private" },
		func(d *ICEDelta) { d.Candidates[0].Candidate = strings.Repeat("x", 2049) },
		func(d *ICEDelta) {
			for len(d.Candidates) <= ICEBatchSize {
				d.Candidates = append(d.Candidates, cs[0])
			}
		},
	} {
		x := &ICEExchange{RemoteSections: sections}
		d := ICEDelta{Version: 1, Candidates: append([]ICECandidate(nil), cs...)}
		mutate(&d)
		n := 0
		if x.Accept(d, func(ICECandidate) error { n++; return nil }) == nil || n != 0 {
			t.Fatal("invalid batch reached native")
		}
	}
	x := &ICEExchange{RemoteSections: sections, RelayOnly: true}
	if x.Accept(ICEDelta{Version: 1, Candidates: cs}, func(ICECandidate) error { t.Fatal("direct escaped forced relay"); return nil }) == nil {
		t.Fatal("relay")
	}
	if err := (&ICEExchange{RelayOnly: true}).SetRemote(iceSDP("phone", 1)); err == nil {
		t.Fatal("direct answer candidate escaped forced relay")
	}
	relaySDP := strings.ReplaceAll(iceSDP("phone", 1), "typ host", "typ relay")
	if err := (&ICEExchange{RelayOnly: true}).SetRemote(relaySDP); err != nil {
		t.Fatalf("valid relay answer rejected: %v", err)
	}
}

func TestTrickleCompletionAndGenerationCannotBeReopened(t *testing.T) {
	x := &ICEExchange{}
	if x.Observe(iceSDP("host", 1), true) != nil || x.Observe(iceSDP("host", 1), true) != nil {
		t.Fatal("complete snapshot")
	}
	if x.Observe(iceSDP("host", 2), true) == nil || x.Observe(iceSDP("new", 1), true) == nil {
		t.Fatal("reopened local generation")
	}
	x.RemoteSections, _, _ = ParseICE(iceSDP("phone", 0))
	if x.Accept(ICEDelta{Version: 1, Complete: true}, func(ICECandidate) error { return nil }) != nil {
		t.Fatal("empty complete")
	}
	_, cs, _ := ParseICE(iceSDP("phone", 1))
	if x.Accept(ICEDelta{Version: 1, Candidates: cs}, func(ICECandidate) error { t.Fatal("after end"); return nil }) == nil {
		t.Fatal("reopened remote generation")
	}
}

func TestTrickleAnswerCandidatesAreRetainedAndCounted(t *testing.T) {
	x := &ICEExchange{}
	if err := x.SetRemote(iceSDP("phone", 2)); err != nil {
		t.Fatal(err)
	}
	if len(x.Remote) != 2 || x.RemoteSections == nil {
		t.Fatalf("answer candidates were not retained: remote=%d sections=%d", len(x.Remote), len(x.RemoteSections))
	}
	applied := 0
	_, cs, err := ParseICE(iceSDP("phone", 2))
	if err != nil {
		t.Fatal(err)
	}
	if err := x.Accept(ICEDelta{Version: 1, Candidates: cs, Complete: true}, func(ICECandidate) error {
		applied++
		return nil
	}); err != nil || applied != 0 || len(x.Remote) != 2 {
		t.Fatalf("replayed answer candidates reached native: err=%v applied=%d remote=%d", err, applied, len(x.Remote))
	}

	full := &ICEExchange{}
	if err := full.SetRemote(iceSDP("phone", MaxICECandidates)); err != nil {
		t.Fatal(err)
	}
	if len(full.Remote) != MaxICECandidates {
		t.Fatalf("full answer retained %d candidates", len(full.Remote))
	}
	extra := ICECandidate{MID: "0", Index: 0, Ufrag: "phone", Candidate: "candidate:extra 1 udp 123 192.0.2.9 5099 typ host"}
	if err := full.Accept(ICEDelta{Version: 1, Candidates: []ICECandidate{extra}}, func(ICECandidate) error {
		t.Fatal("extra candidate exceeded the shared count limit")
		return nil
	}); err == nil {
		t.Fatal("answer candidates were ignored by the remote trickle set")
	}
}

func TestTrickleMemoryAndMalformedSDPAreBounded(t *testing.T) {
	for _, sdp := range []string{"", "v=0\n", iceSDP("host", 129), iceSDP("host", 0) + strings.Repeat("x", 65536), strings.ReplaceAll(iceSDP("host", 1), "5000", "0")} {
		if _, _, err := ParseICE(sdp); err == nil {
			t.Fatal("invalid SDP")
		}
	}
	x := &ICEExchange{}
	if x.Observe(iceSDP("host", 128), false) != nil {
		t.Fatal("maximum count")
	}
	if x.Observe(iceSDP("host", 128), false) != nil || len(x.Local) != 128 {
		t.Fatal("duplicates grew buffer")
	}
}

// Phones observe their first trickle snapshot at /status, after posting the answer.
// A new candidate in an earlier media section can precede one already in the answer.
func TestTrickleAnswerAndStatusHaveIndependentOrder(t *testing.T) {
	second := "m=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=mid:1\r\na=ice-ufrag:phone\r\n" +
		"a=candidate:b 1 udp 123 192.0.2.2 5012 typ host\r\n"
	host, phone := &ICEExchange{}, &ICEExchange{}
	if err := host.SetRemote(iceSDP("phone", 0) + second); err != nil {
		t.Fatal(err)
	}
	if err := phone.Observe(iceSDP("phone", 1)+second, true); err != nil {
		t.Fatal(err)
	}
	delta := phone.Delta()
	applied := 0
	for i := 0; i < 2; i++ {
		err := host.Accept(delta, func(c ICECandidate) error {
			applied++
			if c.Index != 0 {
				t.Fatal("candidate already installed by the answer was added again")
			}
			return nil
		})
		if err != nil || applied != 1 || host.Delta().Ack != 2 || len(host.Remote) != 2 {
			t.Fatalf("status %d: err=%v applied=%d ack=%d remote=%d", i, err, applied, host.Delta().Ack, len(host.Remote))
		}
	}
	delta.Candidates[0], delta.Candidates[1] = delta.Candidates[1], delta.Candidates[0]
	if err := host.Accept(delta, func(ICECandidate) error { applied++; return nil }); err == nil || applied != 1 {
		t.Fatal("conflicting replay accepted")
	}
}

func TestTrickleAckOnlyCoversObservedStatusPositions(t *testing.T) {
	const total = ICEBatchSize + 2
	host, phone := &ICEExchange{}, &ICEExchange{}
	if err := host.SetRemote(iceSDP("phone", total)); err != nil {
		t.Fatal(err)
	}
	if err := phone.Observe(iceSDP("phone", total+1), true); err != nil {
		t.Fatal(err)
	}
	applied := 0
	apply := func(ICECandidate) error { applied++; return nil }
	for _, want := range []int{ICEBatchSize, total + 1} {
		delta := phone.Delta()
		if err := host.Accept(delta, apply); err != nil {
			t.Fatal(err)
		}
		reply := host.Delta()
		if reply.Ack != want {
			t.Fatalf("ack=%d, want %d confirmed status entries", reply.Ack, want)
		}
		if err := phone.Accept(reply, apply); err != nil {
			t.Fatal(err)
		}
	}
	if applied != 1 || !host.RemoteComplete || len(host.Remote) != total+1 {
		t.Fatalf("applied=%d complete=%v remote=%d", applied, host.RemoteComplete, len(host.Remote))
	}
}

func TestTrickleAnswerAllowsAStatusWithOnlyNewCandidates(t *testing.T) {
	host := &ICEExchange{}
	if err := host.SetRemote(iceSDP("phone", 1)); err != nil {
		t.Fatal(err)
	}
	_, cs, err := ParseICE(iceSDP("phone", 3))
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	delta := ICEDelta{Version: 1, Candidates: cs[1:], Complete: true}
	failure := errors.New("temporary native failure")
	err = host.Accept(delta, func(ICECandidate) error {
		calls++
		if calls == 2 {
			return failure
		}
		return nil
	})
	if err != failure || len(host.Remote) != 2 || host.Delta().Ack != 1 || host.RemoteComplete {
		t.Fatalf("partial update: err=%v remote=%d ack=%d", err, len(host.Remote), host.Delta().Ack)
	}
	if err := host.Accept(delta, func(ICECandidate) error { calls++; return nil }); err != nil || calls != 3 ||
		host.Delta().Ack != 2 || len(host.Remote) != 3 || !host.RemoteComplete {
		t.Fatalf("retry: err=%v calls=%d ack=%d", err, calls, host.Delta().Ack)
	}
}

func TestTrickleAnswerAndNewEntriesShareByteBudget(t *testing.T) {
	var answer strings.Builder
	answer.WriteString(iceSDP("phone", 0))
	// Leave room for exactly one new 2048-byte entry, not two.
	for i := 0; i < 31; i++ {
		line := fmt.Sprintf("candidate:%d 1 udp 123 192.0.2.1 5000 typ host extension ", i)
		fmt.Fprintf(&answer, "a=%s%s\r\n", line, strings.Repeat("x", 2048-len(line)))
	}
	host := &ICEExchange{}
	if err := host.SetRemote(answer.String()); err != nil {
		t.Fatal(err)
	}
	batch := []ICECandidate{host.Remote[0], host.Remote[1], host.Remote[2]}
	for i := 1; i < len(batch); i++ {
		batch[i].Candidate = strings.Replace(batch[i].Candidate, ".1 5000", ".2 5000", 1)
	}
	applied := 0
	add := func(ICECandidate) error { applied++; return nil }
	if err := host.Accept(ICEDelta{Version: 1, Candidates: batch}, add); err == nil ||
		applied != 0 || host.Delta().Ack != 0 || len(host.Remote) != 31 {
		t.Fatal("oversized batch changed state")
	}
	if err := host.Accept(ICEDelta{Version: 1, Candidates: batch[:2]}, add); err != nil ||
		applied != 1 || host.Delta().Ack != 2 || iceBytes(host.Remote) != MaxICEBytes {
		t.Fatalf("exactly at the byte limit: err=%v applied=%d", err, applied)
	}
}

func TestTrickleCandidateCanOnlyOccupyOneStatusPosition(t *testing.T) {
	const line = "a=candidate:b 1 udp 123 192.0.2.2 5012 typ host\r\n"
	host := &ICEExchange{}
	if err := host.SetRemote(iceSDP("phone", 0) + line + line); err != nil || len(host.Remote) != 1 {
		t.Fatalf("duplicate in answer: err=%v count=%d", err, len(host.Remote))
	}
	add := func(ICECandidate) error {
		t.Fatal("reapplied candidate")
		return nil
	}
	c := host.Remote[0]
	if err := host.Accept(ICEDelta{Version: 1, Candidates: []ICECandidate{c, c}}, add); err == nil || host.Delta().Ack != 0 {
		t.Fatal("duplicate position in a single batch")
	}
	if err := host.Accept(ICEDelta{Version: 1, Candidates: []ICECandidate{c}}, add); err != nil {
		t.Fatal(err)
	}
	if err := host.Accept(ICEDelta{Version: 1, Offset: 1, Candidates: []ICECandidate{c}}, add); err == nil || host.Delta().Ack != 1 {
		t.Fatal("repeated candidate at a new position")
	}
}
