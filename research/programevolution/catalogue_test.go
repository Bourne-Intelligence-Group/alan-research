package programevolution

import (
	"sort"
	"strings"
	"testing"
)

// The catalogue holds one executable witness per mandatory case of the
// Phase 5A mandate (sections 5, 7 and 8) and per recording-mode question.
// Each witness names the guards it runs under and the violation kinds it
// must produce under each; an empty list means it must produce none.

func p(in ...Instr) Program { return Program(in) }

var (
	recvReq1  = Instr{Op: Recv, Port: 1, Type: 1}
	recvReq2  = Instr{Op: Recv, Port: 1, Type: 2}
	recvNote  = Instr{Op: Recv, Port: 2, Type: 1}
	recvNote2 = Instr{Op: Recv, Port: 2, Type: 2}
	reply1    = Instr{Op: Reply, Type: 1}
	reply2    = Instr{Op: Reply, Type: 2}
	sendReq1  = Instr{Op: Send, Port: 1, Type: 1}
	sendReq2  = Instr{Op: Send, Port: 1, Type: 2}
	sendNote  = Instr{Op: Send, Port: 2, Type: 1}
	getReply1 = Instr{Op: Recv, Port: 0, Type: 1}
	getReply2 = Instr{Op: Recv, Port: 0, Type: 2}
	req1      = Instr{Op: Req, Eff: 1, Type: 1}
	req1b     = Instr{Op: Req, Eff: 1, Type: 2}
	await1    = Instr{Op: Await, Eff: 1, Type: 1}
	await1b   = Instr{Op: Await, Eff: 1, Type: 2}
	req2      = Instr{Op: Req, Eff: 2, Type: 1}
	await2    = Instr{Op: Await, Eff: 2, Type: 1}
	fail      = Instr{Op: Fail}
	awaitTerm = Instr{Op: AwaitTerm}
	retry     = Instr{Op: Retry}
)

type witness struct {
	name   string
	sc     Scenario
	expect map[string][]string // guard name -> violation kinds, sorted
}

func kinds(m map[string]Finding) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func one(run int, from, to uint8, m Migration) []Step {
	return []Step{{{Run: run, From: from, To: to, Mig: m}}}
}

func pair(a, b Subject) [2]Subject { return [2]Subject{a, b} }

var versioned = Mode{Phase: Atomic, Versioned: true, RetryCurrent: true}

func catalogue() []witness {
	server := func(vs ...Program) Subject { return Subject{Name: "A", Versions: vs} }
	peer := func(vs ...Program) Subject { return Subject{Name: "P", Versions: vs} }
	other := func(vs ...Program) Subject { return Subject{Name: "X(other store)", Versions: vs} }
	return []witness{
		// --- Section 5: ordering and linearization ---
		{
			// A request is admitted under v1 while A waits at a Receive
			// with no effect open: the hypothesis admits the upgrade, v2
			// declares the port with another schema, and the admitted
			// request is consumed under a schema it was never validated
			// against. The minimal guard refuses (residual protocol).
			name: "5.1 message admitted immediately before the upgrade",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, reply1), p(recvReq2, reply2)), peer(p(sendReq1, getReply1))),
				Steps:    one(0, 0, 1, Migration{From: 0, To: 0, Carry: true}),
				Guards:   []Guard{Hypothesis, Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"hypothesis": {VDroppedReply, VSchemaConfusion, VSchemaRefused}, "minimal": nil},
		},
		{
			// The same change when the request arrives after the upgrade:
			// it is validated against v2, and refused, so the peer sees a
			// known refusal instead of an answer. Under the minimal guard
			// the upgrade is refused while the peer still speaks v1.
			name: "5.2 message admitted immediately after the upgrade",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, reply1), p(recvReq2, reply2)), peer(p(sendReq1, getReply1))),
				Steps:    one(0, 0, 1, Migration{From: 0, To: 0, Carry: true}),
				Guards:   []Guard{Hypothesis, Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"hypothesis": {VDroppedReply, VSchemaConfusion, VSchemaRefused}, "minimal": nil},
		},
		{
			// A compatible upgrade (an internal effect added after the
			// reply) races the request's admission. Every order is
			// explored; in each the store's commit order fixes which
			// version admitted the request and which consumed it, and no
			// invariant fails.
			name: "5.3 admission races a compatible upgrade",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, reply1), p(recvReq1, reply1, req2, await2)), peer(p(sendReq1, getReply1))),
				Steps:    one(0, 0, 1, Migration{From: 0, To: 0, Carry: true}),
				Guards:   []Guard{Hypothesis, Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"hypothesis": nil, "minimal": nil},
		},
		{
			// Two-phase recording: the request is validated while A waits
			// at its first Receive, A then consumes a notice and commits
			// effect 1 under v1, and the migration computed for the
			// validated state is applied to the new one. v2 commits
			// effect 1 again: a second logical effect that no existing
			// check refuses, because the store sees a fresh intent.
			name: "5.4 upgrade races run resumption (two-phase recording)",
			sc: Scenario{
				Subjects: pair(server(p(recvNote, req1, await1, recvNote), p(recvNote, req1, await1, recvNote, req2, await2)), peer(p(sendNote, sendNote))),
				Steps:    one(0, 0, 1, Migration{From: 0, To: 0, Carry: true}),
				Guards:   []Guard{Minimal},
				Mode:     Mode{Phase: TwoPhase, Versioned: true, RetryCurrent: true}, MaxCrashes: 1,
			},
			expect: map[string][]string{"minimal": {VStaleValidation, VDuplicateEffect, VAwaitAbsent}},
		},
		{
			// The same scenario recorded atomically: validated and applied
			// in one commit, so the run cannot step in between.
			name: "5.4b upgrade races run resumption (atomic)",
			sc: Scenario{
				Subjects: pair(server(p(recvNote, req1, await1, recvNote), p(recvNote, req1, await1, recvNote, req2, await2)), peer(p(sendNote, sendNote))),
				Steps:    one(0, 0, 1, Migration{From: 0, To: 0, Carry: true}),
				Guards:   []Guard{Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"minimal": nil},
		},
		{
			// Crash between the version switch and the state transform
			// (a transition recorded in two commits). The run is resumed
			// on the v2 program with v1's state: v2's instruction at v1's
			// PC is a different instruction.
			name: "5.5 crash during migration (non-atomic recording)",
			sc: Scenario{
				Subjects: pair(server(p(recvNote, req1, await1), p(req2, await2, recvNote, req1, await1)), peer(p(sendNote))),
				Steps:    one(0, 0, 1, Migration{From: 0, To: 0, Carry: true}),
				Guards:   []Guard{Minimal},
				Mode:     Mode{Phase: NonAtomic, Versioned: true, RetryCurrent: true}, MaxCrashes: 1,
			},
			expect: map[string][]string{"minimal": {VDuplicateEffect, VOrphanResult, VHalfState, VAwaitAbsent, VStrandedMessage}},
		},
		{
			// Replay with today's representation (one program per run, no
			// transition record). The pre-upgrade steps are replayed
			// against v2, and the request admitted under v1 is rechecked
			// against v2.
			name: "5.7 replay with one program per run",
			sc: Scenario{
				Subjects: pair(server(p(req1, await1, recvNote), p(req1, await1, req2, await2, recvNote)), peer(p(sendNote))),
				Steps:    one(0, 0, 1, Migration{From: 2, To: 2, Carry: true}),
				Guards:   []Guard{Minimal},
				Mode:     Mode{Phase: Atomic, Versioned: false, RetryCurrent: true}, MaxCrashes: 1,
			},
			expect: map[string][]string{"minimal": {VReplayMisattrib}},
		},
		{
			// A request admitted under v1 and rechecked by replay against
			// the run's one (final) program, which declares the port with
			// another schema: replay reports a valid history as corrupt.
			name: "5.7b replay rechecks an admission against the wrong version",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, reply1), p(recvReq2, reply2)), peer(p(sendReq1, getReply1))),
				Steps:    one(0, 0, 1, Migration{From: 0, To: 0, Carry: true}),
				Guards:   []Guard{Hypothesis},
				Mode:     Mode{Phase: Atomic, Versioned: false, RetryCurrent: true}, MaxCrashes: 1,
			},
			expect: map[string][]string{"hypothesis": {VDroppedReply, VReplayAdmission, VSchemaConfusion, VSchemaRefused}},
		},
		// --- Section 6: migration evidence and determinism ---
		{
			// A migration that reads a host value. Without the value in
			// the transition record, replay cannot reproduce the state.
			name: "6.1 nondeterministic migration, input not retained",
			sc: Scenario{
				Subjects: pair(server(p(recvNote), p(recvNote)), peer(p(sendNote))),
				Steps:    one(0, 0, 1, Migration{From: 0, To: 0, Carry: true, Xform: HostInput}),
				Guards:   []Guard{{Name: "minimal-nondeterministic", Interface: true, Carry: true, Align: true, Residual: true}, Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"minimal-nondeterministic": {VReplayNondet}, "minimal": nil},
		},
		{
			name: "6.2 nondeterministic migration, input retained",
			sc: Scenario{
				Subjects: pair(server(p(recvNote), p(recvNote)), peer(p(sendNote))),
				Steps:    one(0, 0, 1, Migration{From: 0, To: 0, Carry: true, Xform: HostInput}),
				Guards:   []Guard{Minimal},
				Mode:     Mode{Phase: Atomic, Versioned: true, RetryCurrent: true, RetainHost: true}, MaxCrashes: 1,
			},
			expect: map[string][]string{"minimal": nil},
		},
		{
			// A migration that rebuilds state from the destination's
			// declared variables and omits the request's source drops the
			// reply obligation. The state is structurally valid.
			name: "6.3 migration drops an owed reply",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, recvNote, reply1), p(recvReq1, recvNote, req2, await2, reply1)), peer(p(sendReq1, sendNote, getReply1))),
				Steps:    one(0, 0, 1, Migration{From: 1, To: 1, Carry: false}),
				Guards:   []Guard{Hypothesis, Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"hypothesis": {VDroppedReply, VReplyWithoutOwed}, "minimal": nil},
		},
		// --- Section 7: effects and uncertainty ---
		{
			// An effect committed by v1 is in flight at the upgrade, and
			// v2 awaits the same effect with the same result schema. The
			// hypothesis refuses this upgrade; the minimal guard admits it,
			// and the result is consumed once, by v2.
			name: "7.1 effect pending, handled by v2",
			sc: Scenario{
				Subjects: pair(server(p(req1, recvNote, await1), p(req1, recvNote, await1, req2, await2)), peer(p(sendNote))),
				Steps:    one(0, 0, 1, Migration{From: 1, To: 1, Carry: true}),
				Guards:   []Guard{Hypothesis, Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"hypothesis": nil, "minimal": nil},
		},
		{
			// The same, but v2 declares effect 1's result under another
			// schema. The hypothesis admits it once the result is known
			// (known is neither pending nor unknown): the result is
			// received under a schema it was not produced for.
			name: "7.2 effect settled before the upgrade, schema changed",
			sc: Scenario{
				Subjects: pair(server(p(req1, recvNote, await1), p(req1b, recvNote, await1b)), peer(p(sendNote))),
				Steps:    one(0, 0, 1, Migration{From: 1, To: 1, Carry: true}),
				Guards:   []Guard{Hypothesis, Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"hypothesis": {VReinterpret}, "minimal": nil},
		},
		{
			// The effect's outcome becomes unknown (crash while in
			// flight) and the run is upgraded with it. v2 stays blocked
			// exactly as v1 would: no result is invented, nothing is sent
			// again.
			name: "7.3 unknown outcome carried across the upgrade",
			sc: Scenario{
				Subjects: pair(server(p(req1, recvNote, await1), p(req1, recvNote, await1, req2, await2)), peer(p(sendNote))),
				Steps:    one(0, 0, 1, Migration{From: 1, To: 1, Carry: true}),
				Guards:   []Guard{Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"minimal": nil},
		},
		{
			// Waiting at a Receive with no open effect, the hypothesis
			// admits a migration to the start of v2, which requests
			// effect 1 again. Each intent is honest; the logical effect
			// happens twice.
			name: "7.4 effect already done, destination before its request",
			sc: Scenario{
				Subjects: pair(server(p(req1, await1, recvNote), p(req1, await1, recvNote)), peer(p(sendNote))),
				Steps:    one(0, 0, 1, Migration{From: 2, To: 0, Carry: true}),
				Guards:   []Guard{Hypothesis, Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"hypothesis": {VDuplicateEffect, VAwaitAbsent, VStrandedMessage}, "minimal": nil},
		},
		// --- Section 8: supervisors and distributed execution ---
		{
			// The worker is upgraded while its supervisor stays on v1,
			// keeping the protocol: allowed.
			name: "8.1 worker upgrades, supervisor stays on v1",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, reply1), p(recvReq1, req2, await2, reply1)), peer(p(sendReq1, getReply1))),
				Steps:    one(0, 0, 1, Migration{From: 0, To: 0, Carry: true}),
				Guards:   []Guard{Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"minimal": nil},
		},
		{
			// The supervisor is upgraded while the worker stays on v1,
			// keeping the protocol: allowed.
			name: "8.2 supervisor upgrades, worker stays on v1",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, reply1)), peer(p(sendReq1, getReply1), p(sendReq1, getReply1, req2, await2))),
				Steps:    one(1, 0, 1, Migration{From: 1, To: 1, Carry: true}),
				Guards:   []Guard{Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"minimal": nil},
		},
		{
			// A protocol change on both sides, applied as two separate
			// upgrades (as two stores must). Every mixed-version state is
			// reachable, and in it the two sides do not understand each
			// other.
			name: "8.3 protocol change, both sides upgraded separately",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, reply1), p(recvReq2, reply2)), peer(p(sendReq1, getReply1), p(sendReq2, getReply2))),
				Steps:    []Step{{{Run: 1, From: 0, To: 1, Mig: Migration{From: 0, To: 0, Carry: true}}}, {{Run: 0, From: 0, To: 1, Mig: Migration{From: 0, To: 0, Carry: true}}}},
				Guards:   []Guard{{Name: "align-carry", Align: true, Carry: true}},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"align-carry": {VDroppedReply, VSchemaRefused}},
		},
		{
			// The same change applied to both runs in one commit (possible
			// only when both are in one store).
			name: "8.4 protocol change, both sides upgraded in one commit",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, reply1), p(recvReq2, reply2)), peer(p(sendReq1, getReply1), p(sendReq2, getReply2))),
				Steps:    []Step{{{Run: 1, From: 0, To: 1, Mig: Migration{From: 0, To: 0, Carry: true}}, {Run: 0, From: 0, To: 1, Mig: Migration{From: 0, To: 0, Carry: true}}}},
				Guards:   []Guard{{Name: "align-carry", Align: true, Carry: true}},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"align-carry": nil},
		},
		{
			// A message from another store is admitted under v1, and the
			// receiver is then upgraded to a version that never reads it.
			// The sender's settlement ("admitted") stays true; the message
			// is never served.
			name: "8.5 cross-store message admitted under v1",
			sc: Scenario{
				Subjects: pair(server(p(recvNote, req1, await1), p(req1, await1)), other(p(sendNote))),
				Steps:    one(0, 0, 1, Migration{From: 0, To: 0, Carry: true}),
				Guards:   []Guard{Hypothesis, Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"hypothesis": {VSchemaRefused, VStrandedMessage}, "minimal": nil},
		},
		{
			// A worker upgraded to v2 fails, and its supervisor retries
			// it. Today a retry starts from the root program, so the new
			// generation silently runs v1 again.
			name: "8.6 retry after upgrade (retry from root)",
			sc: Scenario{
				Subjects: pair(server(p(recvNote, fail), p(recvNote, req2, await2, fail)), Subject{Name: "S", Versions: []Program{p(sendNote, awaitTerm, retry, sendNote, awaitTerm)}}),
				Steps:    one(0, 0, 1, Migration{From: 0, To: 0, Carry: true}),
				Guards:   []Guard{Minimal},
				Mode:     Mode{Phase: Atomic, Versioned: true, RetryCurrent: false}, MaxCrashes: 1,
			},
			expect: map[string][]string{"minimal": {VVersionRegression}},
		},
		{
			name: "8.7 retry after upgrade (retry on the latest version)",
			sc: Scenario{
				Subjects: pair(server(p(recvNote, fail), p(recvNote, req2, await2, fail)), Subject{Name: "S", Versions: []Program{p(sendNote, awaitTerm, retry, sendNote, awaitTerm)}}),
				Steps:    one(0, 0, 1, Migration{From: 0, To: 0, Carry: true}),
				Guards:   []Guard{Minimal},
				Mode:     versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"minimal": nil},
		},
		{
			// Two consecutive upgrades, v1 -> v2 -> v3, each admitted by
			// the minimal guard; v2 may take no step in between.
			name: "8.8 consecutive upgrades",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, reply1), p(recvReq1, reply1, req1, await1), p(recvReq1, reply1, req1, await1, req2, await2)), peer(p(sendReq1, getReply1))),
				Steps: []Step{
					{{Run: 0, From: 0, To: 1, Mig: Migration{From: 0, To: 0, Carry: true}}},
					{{Run: 0, From: 1, To: 2, Mig: Migration{From: 0, To: 0, Carry: true}}},
				},
				Guards: []Guard{Minimal},
				Mode:   versioned, MaxCrashes: 1,
			},
			expect: map[string][]string{"minimal": nil},
		},
	}
}

func TestCatalogue(t *testing.T) {
	for _, w := range catalogue() {
		w := w
		t.Run(strings.SplitN(w.name, " ", 2)[0], func(t *testing.T) {
			r := Explore(&w.sc, 0)
			for gi, g := range w.sc.Guards {
				want, ok := w.expect[g.Name]
				if !ok {
					t.Fatalf("%s: no expectation for guard %s", w.name, g.Name)
				}
				got := kinds(r.Findings[gi])
				want = append([]string(nil), want...)
				sort.Strings(want)
				if strings.Join(got, ",") != strings.Join(want, ",") {
					for _, k := range got {
						t.Logf("%s %s: %v", g.Name, k, r.Findings[gi][k].Path)
					}
					t.Errorf("%s under %s: got %v, want %v (upgrades admitted: %d)", w.name, g.Name, got, want, r.Upgrades[gi])
				}
				t.Logf("%s under %s: states=%d upgrades=%d violations=%v", w.name, g.Name, r.States, r.Upgrades[gi], got)
			}
		})
	}
}
