package executor

// ALN-83 and ALN-84 witnesses: adoption of a peer's stable answer (formats
// 124 and 125) and fence-if-absent at a receiver. The cross-store flows over
// TCP are in research/crosshost.

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/JakeFAU/alan-research/effects"

	"github.com/JakeFAU/alan-research/internal/boundary"
)

// peerFixture is releaseFixture on the peer settlement line. The send was
// gated by an owner that then died without a result, and s is the next owner.
func peerFixture(t *testing.T, transport string) (path, id string, s *Store, basis ReleaseBasis, late adapterCompletion) {
	t.Helper()
	path, id = releaseLineFixture(t, false, Provision{PeerSettlement: true})
	s = openRelease(t, path)
	if !s.peerSettlement {
		t.Fatal("peer settlement format not recognised on open")
	}
	late = gateWith(t, t.Context(), s, id, transport)
	s.Close()
	s = openRelease(t, path)
	t.Cleanup(func() { s.Close() })
	var err error
	if basis, err = s.UnknownBasis(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	return path, id, s, basis, late
}

func peerKey(t *testing.T, s *Store, id string) string {
	t.Helper()
	a, err := loadAdapterAttempt(t.Context(), s.conn, id)
	if err != nil {
		t.Fatal(err)
	}
	if a.Prepared.Request.Key != ExternalKey(s.namespace, id) {
		t.Fatalf("request key %q is not the external key", a.Prepared.Request.Key)
	}
	return a.Prepared.Request.Key
}

func admittedEvidence(key string) PeerEvidence {
	return PeerEvidence{Key: key, Answer: PeerAdmitted, Payload: map[string]Value{"answer": Text("ok")}, Receipt: "b:42"}
}

func runToEnd(t *testing.T, s *Store) RunState {
	t.Helper()
	if _, err := s.Run(t.Context(), RunOptions{MaxSteps: 20, MaxDispatch: 20}); err != nil {
		t.Fatal(err)
	}
	return current(t, s, "agent")
}

func storedFormat(t *testing.T, path string) int {
	t.Helper()
	db, err := sql.Open("sqlite3", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err = db.QueryRow("PRAGMA user_version").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// P5, admitted: the Await binds a validated result carrying the peer's
// payload, and the operation leaves the unknown list.
func TestPeerAdoptAdmitted(t *testing.T) {
	path, id, s, basis, _ := peerFixture(t, "unknown")
	if got := storedFormat(t, path); got != peerSettlementFormat {
		t.Fatalf("format %d", got)
	}
	ev := admittedEvidence(peerKey(t, s, id))
	adoption, err := s.AdoptPeerAnswer(t.Context(), basis, ev)
	if err != nil {
		t.Fatal(err)
	}
	if !adoption.Applied() || adoption.Epoch <= basis.GateEpoch {
		t.Fatalf("adoption=%+v", adoption)
	}
	if again, err := s.AdoptPeerAnswer(t.Context(), basis, ev); err != nil || !reflect.DeepEqual(again, adoption) {
		t.Fatalf("repeat: %+v %v", again, err)
	}
	if bases, err := s.UnknownBases(t.Context()); err != nil || len(bases) != 0 {
		t.Fatalf("bases after adoption=%+v err=%v", bases, err)
	}
	run := runToEnd(t, s)
	d := run.Projection.Data
	if run.Projection.Status != "succeeded" || !d["valid"].Flag || d["disposition"].Text != "validated" || d["answer"].Text != "ok" {
		t.Fatalf("projection=%+v", run.Projection)
	}
	s.Close()
	mustReplay(t, path)
	in, err := Inspect(t.Context(), path, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(in.PeerAdoptions) != 1 || !in.PeerAdoptions[0].Consumed || len(in.PeerAdoptions[0].Conflicts) != 0 || in.PeerAdoptions[0].LateResult {
		t.Fatalf("adoptions=%+v", in.PeerAdoptions)
	}
}

// P5, fenced or refused: a known not-applied result, not a release.
func TestPeerAdoptNotApplied(t *testing.T) {
	for _, answer := range []string{PeerFenced, PeerRefused} {
		t.Run(answer, func(t *testing.T) {
			path, id, s, basis, _ := peerFixture(t, "unknown")
			if _, err := s.AdoptPeerAnswer(t.Context(), basis, PeerEvidence{Key: peerKey(t, s, id), Answer: answer}); err != nil {
				t.Fatal(err)
			}
			run := runToEnd(t, s)
			d := run.Projection.Data
			if d["valid"].Flag || d["disposition"].Text != peerNotAppliedDisposition || d["answer"].Text != "" {
				t.Fatalf("projection=%+v", run.Projection)
			}
			s.Close()
			mustReplay(t, path)
		})
	}
}

// AD3 and the evidence shape: nothing is retained for a refused adoption.
func TestPeerAdoptRefusals(t *testing.T) {
	cases := map[string]struct {
		ev   func(key string) PeerEvidence
		want string
	}{
		"other key":            {func(k string) PeerEvidence { return PeerEvidence{Key: k + "x", Answer: PeerFenced} }, "key_mismatch"},
		"absent is no answer":  {func(k string) PeerEvidence { return PeerEvidence{Key: k, Answer: "absent"} }, "invalid_answer"},
		"admitted, no payload": {func(k string) PeerEvidence { return PeerEvidence{Key: k, Answer: PeerAdmitted} }, "invalid_evidence"},
		"admitted, bad payload": {func(k string) PeerEvidence {
			return PeerEvidence{Key: k, Answer: PeerAdmitted, Payload: map[string]Value{"answer": Int(1)}}
		}, "payload_invalid"},
		"fenced with payload": {func(k string) PeerEvidence {
			return PeerEvidence{Key: k, Answer: PeerFenced, Payload: map[string]Value{"answer": Text("ok")}}
		}, "invalid_evidence"},
		"receipt too long": {func(k string) PeerEvidence {
			return PeerEvidence{Key: k, Answer: PeerFenced, Receipt: strings.Repeat("r", maxPeerReceiptBytes+1)}
		}, "invalid_evidence"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			path, id, s, basis, _ := peerFixture(t, "unknown")
			_, err := s.AdoptPeerAnswer(t.Context(), basis, c.ev(peerKey(t, s, id)))
			if !errors.Is(err, ErrAdoptionRefused) || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %s", err, c.want)
			}
			if bases, err := s.UnknownBases(t.Context()); err != nil || len(bases) != 1 {
				t.Fatalf("bases=%+v err=%v", bases, err)
			}
			s.Close()
			mustReplay(t, path)
		})
	}
}

// R1 holds for adoption too: the gate's own owner may not adopt, and a store
// on the release line without the peer tables cannot adopt at all.
func TestPeerAdoptGateOwnerAndFormat(t *testing.T) {
	path, id := releaseLineFixture(t, false, Provision{PeerSettlement: true})
	s := openRelease(t, path)
	_ = gateWith(t, t.Context(), s, id, "unknown")
	basis, err := s.UnknownBasis(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.AdoptPeerAnswer(t.Context(), basis, PeerEvidence{Key: peerKey(t, s, id), Answer: PeerFenced}); !errors.Is(err, ErrAdoptionRefused) || !strings.Contains(err.Error(), "gate_owner_current") {
		t.Fatalf("adoption by the gate owner: %v", err)
	}
	s.Close()

	path, id = releaseFixture(t, false)
	s = openRelease(t, path)
	defer s.Close()
	if s.peerSettlement {
		t.Fatal("format 120 opened as peer settlement")
	}
	if _, err = s.AdoptPeerAnswer(t.Context(), ReleaseBasis{Operation: id}, PeerEvidence{Key: "k", Answer: PeerFenced}); !errors.Is(err, ErrVersion) {
		t.Fatalf("adoption on format 120: %v", err)
	}
}

// D1: the first durably adopted answer wins. A different answer is retained
// once as a conflict and never replaces the adoption; the run consumes the
// adoption.
func TestPeerAdoptFirstAnswerWins(t *testing.T) {
	path, id, s, basis, _ := peerFixture(t, "unknown")
	key := peerKey(t, s, id)
	first, err := s.AdoptPeerAnswer(t.Context(), basis, PeerEvidence{Key: key, Answer: PeerFenced})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := s.AdoptPeerAnswer(t.Context(), basis, admittedEvidence(key))
		if !errors.Is(err, ErrAdoptionConflict) || !errors.Is(err, ErrConflict) || !reflect.DeepEqual(got, first) {
			t.Fatalf("contradicting answer: %+v %v", got, err)
		}
	}
	if _, err = s.AdoptPeerAnswer(t.Context(), basis, PeerEvidence{Key: key + "x", Answer: PeerAdmitted, Payload: map[string]Value{"answer": Text("ok")}}); !errors.Is(err, ErrAdoptionRefused) {
		t.Fatalf("answer for another key after adoption: %v", err)
	}
	run := runToEnd(t, s)
	if run.Projection.Data["disposition"].Text != peerNotAppliedDisposition {
		t.Fatalf("projection=%+v", run.Projection)
	}
	s.Close()
	mustReplay(t, path)
	in, err := Inspect(t.Context(), path, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(in.PeerAdoptions) != 1 || !reflect.DeepEqual(in.PeerAdoptions[0].Adoption, first) || len(in.PeerAdoptions[0].Conflicts) != 1 || in.PeerAdoptions[0].Conflicts[0].Answer != PeerAdmitted {
		t.Fatalf("adoptions=%+v", in.PeerAdoptions)
	}
}

// D1: a release and an adoption exclude each other. A release is not
// evidence, and an adopted send is settled.
func TestPeerAdoptAndReleaseExclusive(t *testing.T) {
	_, id, s, basis, _ := peerFixture(t, "unknown")
	if _, err := s.ReleaseUnknown(t.Context(), basis, "operator"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdoptPeerAnswer(t.Context(), basis, PeerEvidence{Key: peerKey(t, s, id), Answer: PeerFenced}); !errors.Is(err, ErrStale) {
		t.Fatalf("adoption after release: %v", err)
	}
	_, id, s, basis, _ = peerFixture(t, "unknown")
	if _, err := s.AdoptPeerAnswer(t.Context(), basis, PeerEvidence{Key: peerKey(t, s, id), Answer: PeerFenced}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReleaseUnknown(t.Context(), basis, "operator"); !errors.Is(err, ErrStale) {
		t.Fatalf("release after adoption: %v", err)
	}
}

// A result already recorded settles the send: there is nothing to adopt.
func TestPeerAdoptStaleAfterResult(t *testing.T) {
	_, id, s, basis, late := peerFixture(t, "validated")
	if err := s.accountAdapter(t.Context(), late); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdoptPeerAnswer(t.Context(), basis, PeerEvidence{Key: peerKey(t, s, id), Answer: PeerFenced}); !errors.Is(err, ErrStale) {
		t.Fatalf("adoption after a result: %v", err)
	}
}

// A transport result from the earlier owner that arrives after the adoption
// is retained as late evidence and never consumed (R5's rule for adoptions).
func TestPeerLateResultRetainedUnconsumed(t *testing.T) {
	path, id, s, basis, late := peerFixture(t, "validated")
	if _, err := s.AdoptPeerAnswer(t.Context(), basis, PeerEvidence{Key: peerKey(t, s, id), Answer: PeerRefused}); err != nil {
		t.Fatal(err)
	}
	if err := s.accountAdapter(t.Context(), late); err != nil {
		t.Fatalf("late result: %v", err)
	}
	run := runToEnd(t, s)
	if run.Projection.Data["disposition"].Text != peerNotAppliedDisposition || run.Projection.Data["answer"].Text != "" {
		t.Fatalf("projection=%+v", run.Projection)
	}
	s.Close()
	mustReplay(t, path)
	in, err := Inspect(t.Context(), path, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(in.PeerAdoptions) != 1 || !in.PeerAdoptions[0].LateResult || !in.PeerAdoptions[0].Consumed {
		t.Fatalf("adoptions=%+v", in.PeerAdoptions)
	}
}

// "Durably adopted": a crash before the adoption commits leaves the send
// unknown, and a later adoption may then carry a different answer.
func TestPeerAdoptCrashBeforeCommit(t *testing.T) {
	path, id, s, basis, _ := peerFixture(t, "unknown")
	key := peerKey(t, s, id)
	crash := boundary.WithObserver(t.Context(), func(_ context.Context, e boundary.Event) error {
		if e.Boundary == "adoption.staged" {
			return errors.New("crash")
		}
		return nil
	})
	if _, err := s.AdoptPeerAnswer(crash, basis, PeerEvidence{Key: key, Answer: PeerFenced}); err == nil {
		t.Fatal("crash not injected")
	}
	s.Close()
	mustReplay(t, path)
	s = openRelease(t, path)
	defer s.Close()
	if bases, err := s.UnknownBases(t.Context()); err != nil || len(bases) != 1 {
		t.Fatalf("bases after crash=%+v err=%v", bases, err)
	}
	basis, err := s.UnknownBasis(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if a, err := s.AdoptPeerAnswer(t.Context(), basis, admittedEvidence(key)); err != nil || !a.Applied() {
		t.Fatalf("adoption after crash: %+v %v", a, err)
	}
}

// Replay rejects an adoption whose evidence or binding was altered.
func TestPeerAdoptTamperRejected(t *testing.T) {
	cases := map[string]string{
		"key rebound":         `UPDATE peer_adoptions SET descriptor=replace(descriptor,'"Key":"','"Key":"x')`,
		"answer flipped":      `UPDATE peer_adoptions SET descriptor=replace(descriptor,'"Answer":"refused"','"Answer":"fenced"')`,
		"late marker removed": "DELETE FROM peer_late_results",
		"conflict equals":     `UPDATE peer_adoption_conflicts SET descriptor=(SELECT json_extract(descriptor,'$.Evidence') FROM peer_adoptions)`,
		"conflict renumbered": "UPDATE peer_adoption_conflicts SET position=7",
		"gate epoch":          "UPDATE dispatch_gates SET epoch=99",
		"also released":       `INSERT INTO unknown_releases SELECT intent_id,1,'{}',observation_id FROM peer_adoptions`,
		"adoption unconsumed": `UPDATE observations SET consumed_sequence=NULL WHERE id LIKE '%peer-adoption%'`,
		"result consumed too": `UPDATE observations SET consumed_sequence=2 WHERE id NOT LIKE '%peer-adoption%' AND consumed_sequence IS NULL`,
	}
	for name, stmt := range cases {
		t.Run(name, func(t *testing.T) {
			path, id, s, basis, late := peerFixture(t, "validated")
			key := peerKey(t, s, id)
			_, err := s.AdoptPeerAnswer(t.Context(), basis, PeerEvidence{Key: key, Answer: PeerRefused})
			if err == nil {
				_, err = s.AdoptPeerAnswer(t.Context(), basis, PeerEvidence{Key: key, Answer: PeerFenced})
				if errors.Is(err, ErrAdoptionConflict) {
					err = nil
				}
			}
			if err == nil {
				err = s.accountAdapter(t.Context(), late)
			}
			if err == nil {
				_, err = s.Run(t.Context(), RunOptions{MaxSteps: 20, MaxDispatch: 20})
			}
			s.Close()
			if err != nil {
				t.Fatal(err)
			}
			mustReplay(t, path)
			db, err := sql.Open("sqlite3", "file:"+path+"?_foreign_keys=off")
			if err != nil {
				t.Fatal(err)
			}
			res, err := db.Exec(stmt)
			if err == nil {
				var n int64
				if n, err = res.RowsAffected(); err == nil && n == 0 {
					err = errors.New("tamper changed nothing")
				}
			}
			db.Close()
			if err != nil {
				t.Fatal(err)
			}
			_, err = Replay(t.Context(), path, DefaultLimits())
			t.Logf("replay: %v", err)
			if !errors.Is(err, ErrCorrupt) {
				t.Fatalf("tampered store replayed: %v", err)
			}
		})
	}
}

// Formats 124 and 125 need the adoption tables, and no other format may carry
// them.
func TestPeerSettlementFormatGate(t *testing.T) {
	path, _ := releaseLineFixture(t, false, Provision{PeerSettlement: true})
	db, err := sql.Open("sqlite3", "file:"+path+"?_foreign_keys=off")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("DROP TABLE peer_late_results"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err = Replay(t.Context(), path, DefaultLimits()); !errors.Is(err, ErrVersion) {
		t.Fatalf("format 124 without adoption tables: %v", err)
	}
	path, _ = releaseFixture(t, false)
	db, err = sql.Open("sqlite3", "file:"+path+"?_foreign_keys=off")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(peerSettlementSchema); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err = Replay(t.Context(), path, DefaultLimits()); !errors.Is(err, ErrVersion) {
		t.Fatalf("format 120 with adoption tables: %v", err)
	}
	p := Provision{PeerSettlement: true, LegacyFormat: true}
	if _, err = Create(t.Context(), filepath.Join(t.TempDir(), "x.sqlite"), p, DefaultLimits()); !errors.Is(err, ErrVersion) {
		t.Fatalf("peer settlement with a legacy format: %v", err)
	}
}

// fenceFixture is a store with one open receiver run that receives one
// input on "work". legacy selects format 3 instead of the default 100.
func fenceFixture(t *testing.T, legacy bool) (string, *Store) {
	t.Helper()
	p := inputFixture(t)
	p.LegacyFormat, p.admissionFormat = legacy, !legacy
	s, path := messageStore(t, p)
	return path, s
}

func send(s *Store, t *testing.T, key, text string) (AdmissionResult, error) {
	return s.AdmitInput(t.Context(), Input{TransportID: key, LogicalID: key, Target: "receiver", Obligation: "work", Payload: map[string]Value{"number": Int(int64(len(text)))}})
}

// P2: fence-if-absent answers admitted, refused or fenced, never absent, and
// its answer for a key never changes. P6: redelivery returns the original.
func TestFenceInput(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(map[bool]string{false: "format 100", true: "format 3"}[legacy], func(t *testing.T) {
			path, s := fenceFixture(t, legacy)
			f, err := s.FenceInput(t.Context(), "k1")
			if err != nil || f.State != PeerFenced {
				t.Fatalf("fence on absent key: %+v %v", f, err)
			}
			if _, err = send(s, t, "k1", "late"); !errors.Is(err, ErrInputFenced) || !errors.Is(err, ErrConflict) {
				t.Fatalf("send under a fenced key: %v", err)
			}
			if f, err = s.FenceInput(t.Context(), "k1"); err != nil || f.State != PeerFenced {
				t.Fatalf("fence again: %+v %v", f, err)
			}
			r, err := send(s, t, "k2", "hello")
			if err != nil || !r.Accepted {
				t.Fatalf("send: %+v %v", r, err)
			}
			if f, err = s.FenceInput(t.Context(), "k2"); err != nil || f.State != PeerAdmitted {
				t.Fatalf("fence on admitted key: %+v %v", f, err)
			}
			if again, err := send(s, t, "k2", "hello"); err != nil || !reflect.DeepEqual(again, r) {
				t.Fatalf("redelivery: %+v %v", again, err)
			}
			if _, err = s.Run(t.Context(), RunOptions{MaxSteps: 10, MaxDispatch: 10}); err != nil {
				t.Fatal(err)
			}
			// The run has ended, so a new key is refused (target_closed).
			if r, err = send(s, t, "k3", "after"); err != nil || r.Accepted {
				t.Fatalf("send after end: %+v %v", r, err)
			}
			if f, err = s.FenceInput(t.Context(), "k3"); err != nil || f.State != PeerRefused || f.Reason != "target_closed" {
				t.Fatalf("fence on refused key: %+v %v", f, err)
			}
			s.Close()
			mustReplay(t, path)
			in, err := Inspect(t.Context(), path, DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			if len(in.InputFences) != 1 || in.InputFences[0] != (InputFence{TransportID: "k1", State: PeerFenced, Reason: "target_missing"}) {
				t.Fatalf("fences=%+v", in.InputFences)
			}
		})
	}
}

// The fence target is reserved, and a fence has exactly one shape.
func TestFenceInputReserved(t *testing.T) {
	path, s := fenceFixture(t, false)
	if _, err := s.FenceInput(t.Context(), "k1"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	p := Provision{Subjects: []Subject{{ID: InputFenceTarget, Generation: 1, Revision: 1, Owner: "o"}}}
	if _, err := Create(t.Context(), filepath.Join(t.TempDir(), "x.sqlite"), p, DefaultLimits()); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("reserved subject created: %v", err)
	}
	db, err := sql.Open("sqlite3", "file:"+path+"?_foreign_keys=off")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE admissions SET descriptor=replace(descriptor,'"Obligation":"fence"','"Obligation":"other"') WHERE transport_id='k1'`); err != nil {
		t.Fatal(err)
	}
	if _, err = Replay(t.Context(), path, DefaultLimits()); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("misshapen fence replayed: %v", err)
	}
	db.Close()
}

// Format 124 promotes to 125 on the first retained losing receipt, like 120 to
// 121, through the registry's lookup.
func TestPeerSettlementReceiptConflictPromotion(t *testing.T) {
	path, id := releaseLineFixture(t, false, Provision{PeerSettlement: true})
	s := openRelease(t, path)
	first := gateWith(t, t.Context(), s, id, "validated")
	if _, err := s.recordAdapterResult(t.Context(), first.attempt, first.candidate); err != nil {
		t.Fatal(err)
	}
	other := effects.Copy(first.candidate)
	other.Payload["answer"] = Text("later")
	if _, err := s.recordAdapterResult(t.Context(), first.attempt, other); !errors.Is(err, ErrConflict) {
		t.Fatalf("losing receipt: %v", err)
	}
	s.Close()
	if got := storedFormat(t, path); got != peerSettlementConflictFormat {
		t.Fatalf("format after conflict: %d", got)
	}
	mustReplay(t, path)
	s = openRelease(t, path)
	defer s.Close()
	if !s.peerSettlement {
		t.Fatal("format 125 not opened as peer settlement")
	}
}
