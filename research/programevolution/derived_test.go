package programevolution

import (
	"reflect"
	"testing"
)

// Witnesses for the production design's derived transitions (I130, bounded
// check 1). Each runs under Derived and DerivedOnly and states the
// violations expected under each, plus whether the derived guard admits any
// upgrade at all (a refusal is an intended outcome, not a failure).

func TestDerivedWitnesses(t *testing.T) {
	derive := func(from, to uint8) Migration { return Migration{From: from, To: to, Xform: Derive} }
	server := func(vs ...Program) Subject { return Subject{Name: "A", Versions: vs} }
	peer := func(vs ...Program) Subject { return Subject{Name: "P", Versions: vs} }
	cases := []struct {
		name     string
		sc       Scenario
		admitted bool
		expect   map[string][]string
	}{
		{
			// The effect is committed when the upgrade happens and may be
			// in flight, unknown or known. v2 re-executes the request with
			// the same identity and declaration, so it awaits the same
			// result. Nothing is duplicated or orphaned.
			name: "in-flight, unknown or recorded result crosses a derived upgrade",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, req1, await1, reply1), p(recvReq1, req1, await1, req2, await2, reply1)), peer(p(sendReq1, getReply1))),
				Steps:    one(0, 0, 1, derive(2, 2)),
				Guards:   []Guard{Derived, DerivedOnly},
				Mode:     versioned, MaxCrashes: 1,
			},
			admitted: true,
			expect:   map[string][]string{"derived": nil, "derived-without-residual": nil},
		},
		{
			// v2 declares effect 1's result under another schema. The
			// re-executed request does not match the recorded intent's
			// declaration, so no derivation exists and the upgrade is
			// refused at every point after the request.
			name: "recorded result under a changed declaration is refused",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, req1, await1, reply1), p(recvReq1, req1b, await1b, reply1)), peer(p(sendReq1, getReply1))),
				Steps:    one(0, 0, 1, derive(2, 2)),
				Guards:   []Guard{Derived, DerivedOnly},
				Mode:     versioned, MaxCrashes: 1,
			},
			admitted: false,
			expect:   map[string][]string{"derived": nil, "derived-without-residual": nil},
		},
		{
			// A request is owed a reply. The derived state recomputes the
			// obligation from the recorded consumed request; nothing is
			// carried and nothing is dropped.
			name: "owed reply recomputed, not carried",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, req1, await1, reply1), p(recvReq1, req1, await1, req2, await2, reply1)), peer(p(sendReq1, getReply1))),
				Steps:    one(0, 0, 1, derive(1, 1)),
				Guards:   []Guard{Derived, DerivedOnly},
				Mode:     versioned, MaxCrashes: 1,
			},
			admitted: true,
			expect:   map[string][]string{"derived": nil, "derived-without-residual": nil},
		},
		{
			// A destination position that is not the end of the recorded
			// past (here, before the request already made) has no
			// derivation: the second logical effect of witness 7.4 cannot
			// arise.
			name: "destination before an effect already requested is refused",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, req1, await1, reply1), p(recvReq1, req1, await1, req2, await2, reply1)), peer(p(sendReq1, getReply1))),
				Steps:    one(0, 0, 1, derive(3, 1)),
				Guards:   []Guard{Derived, DerivedOnly},
				Mode:     versioned, MaxCrashes: 1,
			},
			admitted: false,
			expect:   map[string][]string{"derived": nil, "derived-without-residual": nil},
		},
		{
			// Derivation establishes the past, not the future. v2 waits
			// for a notice nobody sends: without the residual protocol the
			// derived upgrade strands the run and drops its reply.
			name: "derivation does not establish the residual protocol",
			sc: Scenario{
				Subjects: pair(server(p(recvReq1, reply1), p(recvReq1, recvNote, reply1)), peer(p(sendReq1, getReply1))),
				Steps:    one(0, 0, 1, derive(1, 1)),
				Guards:   []Guard{Derived, DerivedOnly},
				Mode:     versioned, MaxCrashes: 1,
			},
			admitted: false, // the derived guard refuses; derivation alone admits
			expect:   map[string][]string{"derived": nil, "derived-without-residual": {VDroppedReply}},
		},
		{
			// Two successive derived upgrades, v1 -> v2 after the request,
			// v2 -> v3 after the effect call v2 added. The second
			// derivation re-executes v3 over the whole past, including the
			// step v2 ran.
			name: "successive derived upgrades",
			sc: Scenario{
				Subjects: pair(server(
					p(recvReq1, req1, await1, reply1),
					p(recvReq1, req2, await2, req1, await1, reply1),
					p(recvReq1, req2, await2, req1, await1, reply1),
				), peer(p(sendReq1, getReply1))),
				Steps: []Step{
					{{Run: 0, From: 0, To: 1, Mig: derive(1, 1)}},
					{{Run: 0, From: 1, To: 2, Mig: derive(3, 3)}},
				},
				Guards: []Guard{Derived, DerivedOnly},
				Mode:   versioned, MaxCrashes: 1,
			},
			admitted: true,
			expect:   map[string][]string{"derived": nil, "derived-without-residual": nil},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sc := c.sc
			r := Explore(&sc, 0)
			if r.Truncated {
				t.Fatal("truncated")
			}
			if got := r.Upgrades[0] > 0; got != c.admitted {
				t.Fatalf("derived admitted=%v, want %v", got, c.admitted)
			}
			for gi, g := range sc.Guards {
				got := kinds(r.Findings[gi])
				want := c.expect[g.Name]
				if len(got) == 0 && len(want) == 0 {
					continue
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s: got %v, want %v; paths %v", g.Name, got, want, r.Findings[gi])
				}
			}
		})
	}
}
