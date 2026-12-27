package rtc

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func continuousPair(t *testing.T) (*ContinuousICE, *ContinuousICE) {
	t.Helper()
	a, b := &ContinuousICE{Generation: 2}, &ContinuousICE{Generation: 2}
	for _, err := range []error{a.Observe(iceSDP("host", 1)), a.SetRemote(iceSDP("phone", 0)),
		b.Observe(iceSDP("phone", 1)), b.SetRemote(iceSDP("host", 0))} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return a, b
}

func TestContinuousSnapshotsReplaceRemoveAndRetryWithoutHistory(t *testing.T) {
	a, b := continuousPair(t)
	native := map[ICECandidate]bool{}
	adds, removes := 0, 0
	add := func(c ICECandidate) error {
		if native[c] {
			t.Fatal("duplicate native addition")
		}
		native[c] = true
		adds++
		return nil
	}
	remove := func(c ICECandidate) error {
		if !native[c] {
			t.Fatal("duplicate native removal")
		}
		delete(native, c)
		removes++
		return nil
	}
	noop := func(ICECandidate) error { return nil }
	for i := 0; i < 1000; i++ {
		sdp := strings.ReplaceAll(iceSDP("host", 1), "5000", fmt.Sprint(5000+i))
		if err := a.Observe(sdp); err != nil {
			t.Fatal(err)
		}
		d := a.Snapshot()
		// A lost response repeats the full snapshot, never native application.
		if err := b.Accept(d, add, remove); err != nil {
			t.Fatal(err)
		}
		if err := b.Accept(d, add, remove); err != nil {
			t.Fatal(err)
		}
		if err := a.Accept(b.Snapshot(), noop, noop); err != nil {
			t.Fatal(err)
		}
		if len(a.Local) != 1 || len(b.Remote) != 1 || len(native) != 1 || a.Ack != a.Revision {
			t.Fatal("unbounded/stalled exchange")
		}
		if a.Snapshot().Candidates != nil {
			t.Fatal("acknowledged set retransmitted")
		}
	}
	if adds != 1000 || removes != 999 {
		t.Fatal(adds, removes)
	}
	if err := a.Observe(iceSDP("host", 0)); err != nil {
		t.Fatal(err)
	}
	empty := a.Snapshot()
	wire, _ := json.Marshal(empty)
	if !strings.Contains(string(wire), `"candidates":[]`) {
		t.Fatal("empty set must be explicit")
	}
	if err := b.Accept(empty, add, remove); err != nil || len(native) != 0 {
		t.Fatal("removal", err)
	}
	diagnostics, _ := json.Marshal(b.Status())
	if strings.Contains(string(diagnostics), "192.0.2") || strings.Contains(string(diagnostics), "phone") {
		t.Fatal("private snapshot logged")
	}
}

func TestContinuousRejectsWrongGenerationReplayAndBoundsBeforeNative(t *testing.T) {
	for _, mutate := range []func(*ICESnapshot){
		func(d *ICESnapshot) { d.Generation = 1 }, func(d *ICESnapshot) { d.Version = 2 },
		func(d *ICESnapshot) { d.Ack = 99 }, func(d *ICESnapshot) { d.Revision = 0 },
		func(d *ICESnapshot) { d.Revision = MaxICERevision + 1 }, func(d *ICESnapshot) { d.Candidates = nil },
		func(d *ICESnapshot) { (*d.Candidates)[0].Ufrag = "stale" },
		func(d *ICESnapshot) { (*d.Candidates)[0].Candidate += " ufrag stale" },
		func(d *ICESnapshot) { *d.Candidates = append(*d.Candidates, (*d.Candidates)[0]) },
		func(d *ICESnapshot) { _, cs, _ := ParseICE(iceSDP("host", 65)); d.Candidates = &cs },
		func(d *ICESnapshot) {
			_, cs, _ := ParseICE(iceSDP("host", 20))
			for i := range cs {
				cs[i].Candidate += " " + strings.Repeat("x", 1800)
			}
			d.Candidates = &cs
		},
	} {
		a, b := continuousPair(t)
		d := a.Snapshot()
		mutate(&d)
		fail := func(ICECandidate) error { t.Fatal("invalid batch reached native"); return nil }
		if b.Accept(d, fail, fail) == nil {
			t.Fatal("invalid accepted")
		}
	}
	a, b := continuousPair(t)
	noop := func(ICECandidate) error { return nil }
	old := a.Snapshot()
	if b.Accept(old, noop, noop) != nil {
		t.Fatal("first")
	}
	a.Observe(iceSDP("host", 2))
	changed := a.Snapshot()
	changed.Revision = old.Revision
	if b.Accept(changed, noop, noop) == nil {
		t.Fatal("conflicting replay")
	}
	if b.Accept(a.Snapshot(), noop, noop) != nil || b.Accept(old, noop, noop) == nil {
		t.Fatal("stale revision")
	}
	b.RelayOnly = true
	if b.Accept(a.Snapshot(), noop, noop) == nil {
		t.Fatal("direct candidate escaped relay policy")
	}
	if a.Observe(iceSDP("renewed", 1)) == nil {
		t.Fatal("local generation reopened")
	}
}

func TestContinuousSnapshotAndDiagnosticsFitTransport(t *testing.T) {
	x := &ContinuousICE{}
	if x.Observe(iceSDP(strings.Repeat("a", 256), 64)) != nil {
		t.Fatal("bounded maximum")
	}
	for i := range x.Local {
		x.Local[i].MID = strings.Repeat("m", 64)
		x.Local[i].Candidate += strings.Repeat("x", 400)
	}
	if iceBytes(x.Local) > MaxCurrentICEBytes {
		t.Fatal("fixture")
	}
	body, _ := json.Marshal(map[string]any{"version": 3, "continuous_ice": x.Snapshot(), "android": strings.Repeat("r", 16*1024)})
	if len(body) > 96*1024 {
		t.Fatal("snapshot exceeds status envelope")
	}
}

func TestContinuousPartialNativeFailureKeepsRemoteSynced(t *testing.T) {
	makeCandidate := func(port int, prio string) ICECandidate {
		return ICECandidate{
			Index:     0,
			MID:       "0",
			Ufrag:     "host",
			Candidate: fmt.Sprintf("candidate:%d 1 udp %s 192.0.2.%d %d typ host", port, prio, port%250+1, port),
		}
	}
	c1 := makeCandidate(5001, "123")
	c2 := makeCandidate(5002, "123")
	c3 := makeCandidate(5003, "123")
	cBad := makeCandidate(5009, "badprio")

	runScenario := func(t *testing.T, nextRevision uint64, nextCandidates []ICECandidate) {
		t.Helper()
		_, b := continuousPair(t)
		native := map[ICECandidate]bool{}
		add := func(c ICECandidate) error {
			if c == cBad {
				return errors.New("ICE candidate rejected")
			}
			if native[c] {
				t.Fatalf("duplicate native addition: %+v", c)
			}
			native[c] = true
			return nil
		}
		remove := func(c ICECandidate) error {
			if !native[c] {
				t.Fatalf("unknown native removal: %+v", c)
			}
			delete(native, c)
			return nil
		}

		// Revision 1 establishes [c1].
		s1 := []ICECandidate{c1}
		if err := b.Accept(ICESnapshot{Version: 1, Generation: 2, Revision: 1, Candidates: &s1}, add, remove); err != nil {
			t.Fatal(err)
		}

		// Revision 2 removes c1, adds c2, then fails on cBad.
		s2Bad := []ICECandidate{c2, cBad}
		if err := b.Accept(ICESnapshot{Version: 1, Generation: 2, Revision: 2, Candidates: &s2Bad}, add, remove); err == nil {
			t.Fatal("expected native failure on malformed priority")
		}
		if !native[c2] || native[c1] || len(native) != 1 {
			t.Fatalf("unexpected native state after partial failure: %+v", native)
		}
		// While dirty, a nil-candidates heartbeat at the old revision must be rejected.
		if err := b.Accept(ICESnapshot{Version: 1, Generation: 2, Revision: 1, Candidates: nil}, add, remove); err == nil {
			t.Fatal("dirty state accepted nil-candidates heartbeat")
		}

		// Reconciling with a full replacement snapshot must leave native == b.Remote == nextCandidates.
		next := append([]ICECandidate(nil), nextCandidates...)
		if err := b.Accept(ICESnapshot{Version: 1, Generation: 2, Revision: nextRevision, Candidates: &next}, add, remove); err != nil {
			t.Fatalf("reconciling snapshot failed: %v", err)
		}
		if len(native) != len(nextCandidates) || len(b.Remote) != len(nextCandidates) {
			t.Fatalf("desynced counts: native=%d remote=%d want=%d", len(native), len(b.Remote), len(nextCandidates))
		}
		for _, want := range nextCandidates {
			if !native[want] {
				t.Fatalf("missing candidate in native set: %+v", want)
			}
		}
		// Once reconciled, nil-candidates heartbeat at the reconciled revision succeeds again.
		if err := b.Accept(ICESnapshot{Version: 1, Generation: 2, Revision: nextRevision, Candidates: nil}, add, remove); err != nil {
			t.Fatalf("reconciled heartbeat failed: %v", err)
		}
	}

	t.Run("restore_previous_candidate", func(t *testing.T) {
		runScenario(t, 2, []ICECandidate{c1})
	})
	t.Run("replace_with_new_candidate", func(t *testing.T) {
		runScenario(t, 2, []ICECandidate{c3})
	})
	t.Run("reconcile_same_revision", func(t *testing.T) {
		runScenario(t, 1, []ICECandidate{c1})
	})
}
