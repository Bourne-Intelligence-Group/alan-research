package settlement

import (
	"strings"
	"testing"
)

// Questions 2 and 5: which guarantees fail under a receiver rollback, and what
// a sender can know under a permanent partition.

// aView is everything the sender can observe locally. Messages still in the
// network are not part of it: under a permanent partition none is delivered.
type aView struct {
	A, Conn, QC                [K]int8
	Durable, Vol               [K]bool
	Tag                        [K]int8
	Run, Next, Tries, Ep, AInc int8
	Conf                       [K]bool
	Amplified                  bool
	Releases                   int8
}

func viewOf(s State) aView {
	return aView{s.A, s.Conn, s.QC, s.Durable, s.Vol, s.Tag, s.Run, s.Next, s.Tries, s.Ep, s.AInc, s.Conf, s.Amplified, s.Releases}
}

// TestRollbackViolationClasses: an undetected receiver rollback reaches a
// duplicate (S1) and a contradicted not-applied (S2), but never an invented
// receipt (S3): a restore erases acceptances, it cannot create one. Liveness
// is untouched (the restored receiver answers everything).
func TestRollbackViolationClasses(t *testing.T) {
	for _, c := range []struct {
		only  string
		reach bool
	}{{"S1", true}, {"S2", true}, {"S3", false}, {"S5", false}} {
		r := run(Design{ID: "W6", Rollback: rbUndetected, Only: c.only})
		t.Logf("W6 %s: %d states, %s", c.only, r.States, outcome(r))
		if r.Violation != "" {
			t.Logf("  counterexample: %s", strings.Join(r.Trace, ", "))
		}
		if (r.Violation != "") != c.reach {
			t.Errorf("%s reachable = %v, want %v", c.only, r.Violation != "", c.reach)
		}
		if !c.reach && r.Stuck > 0 {
			t.Errorf("%s: undetected rollback lost settlement in %d states", c.only, r.Stuck)
		}
	}
}

// TestPartitionIndistinguishable is the bounded witness for the partition
// argument: two reachable partitioned states that the sender cannot tell
// apart, one where the receiver accepted M under a gated key and one where it
// never did. Whatever the sender decides for that key is wrong in one of them
// (adopting applied is S3 in the second; settling not applied is S2 in the
// first). Every stuck state of W12 is partitioned.
func TestPartitionIndistinguishable(t *testing.T) {
	r := run(Design{ID: "W12", Partition: true})
	type seen struct{ accepted, absent int }
	type vk struct {
		v aView
		k int
	}
	byView := map[vk]*seen{}
	for i, s := range r.All {
		if !s.Part {
			if !r.Live[i] {
				t.Fatalf("stuck state without a partition after %s", strings.Join(r.TraceTo(i), ", "))
			}
			continue
		}
		v := viewOf(s)
		for k := 0; k < int(s.Next); k++ {
			if s.A[k] != aGated {
				continue
			}
			x := byView[vk{v, k}]
			if x == nil {
				x = &seen{-1, -1}
				byView[vk{v, k}] = x
			}
			// Keep the shortest history of each kind (BFS order).
			if s.Ever[k] > 0 && x.accepted < 0 {
				x.accepted = i
			} else if s.Ever[k] == 0 && x.absent < 0 {
				x.absent = i
			}
		}
	}
	pairs := 0
	var first *seen
	for _, x := range byView {
		if x.accepted >= 0 && x.absent >= 0 {
			pairs++
			if first == nil || len(r.TraceTo(x.accepted))+len(r.TraceTo(x.absent)) < len(r.TraceTo(first.accepted))+len(r.TraceTo(first.absent)) {
				first = x
			}
		}
	}
	if pairs == 0 {
		t.Fatal("no indistinguishable pair: the partition argument has no bounded witness")
	}
	t.Logf("%d sender views are shared by an accepted and an unaccepted history", pairs)
	t.Logf("  accepted: %s", strings.Join(r.TraceTo(first.accepted), ", "))
	t.Logf("  absent:   %s", strings.Join(r.TraceTo(first.absent), ", "))
}
