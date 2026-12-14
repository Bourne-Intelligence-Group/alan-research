// Package peerfence is the Phase 4I bounded model of settling a cross-store
// send whose outcome is unknown (docs/foundational/phase4i). It is independent
// of the executor: it shares no code with internal/executor, author, runtime
// or research/twostore, and it checks a specification, not an implementation.
//
// One sender store A must deliver one logical message M to a receiver store B.
// Each attempt carries a fresh namespace-scoped key, as A's adapter attempts
// do. The network between A and B may reorder, delay, drop and duplicate any
// message, so a partition is a run of drops and delays. A may crash, which
// ends every connection it holds; B's processing of one message is one atomic
// commit, so a B crash between commit and reply is a dropped reply.
//
// Each design is a settlement policy for A plus a receiver discipline for B.
// The model enumerates every interleaving within the bounds below and checks:
//
//   - duplicate:    B accepted M under more than one key;
//   - contradicted: A recorded "not applied" for a key that B admitted;
//   - invented:     A recorded "applied" for a key that B never admitted;
//   - stuck:        from some reachable state, no fault-free continuation
//     brings A's run to a terminal state (liveness under eventual
//     connectivity).
//
// Rejected designs must reach their named violation. The selected design must
// reach none of them, and it must still be able to deliver M exactly once.
package peerfence

import (
	"fmt"
	"strings"
	"testing"
)

const (
	maxKeys   = 3 // attempts of M: the original and two retries with fresh keys
	maxEpochs = 2 // A's owner epochs: at most one crash
	netCap    = 2 // copies of one message that may be in flight at once
)

// A's durable record of one key.
const (
	aNone     = iota // never gated
	aGated           // gated, no result: the send may or may not have reached B
	aApplied         // a result says B admitted it
	aRefused         // a result says B did not and never will admit it
	aReleased        // released unknown (Phase 4E): no claim either way
)

// A connection: a live transport or query for the current epoch.
const (
	cDead    = iota
	cPending // gated, the transport has not transmitted yet
	cLive    // transmitted, waiting on the reply
)

// Run states.
const (
	running = iota
	delivered
	failed
)

// Message kinds on the network. Every message names a key and the A epoch of
// the connection that carries it; a reply reaches A only on that connection.
const (
	mSend     = iota // A -> B: admit M under key
	mQuery           // A -> B: what do you hold under key?
	mApplied         // B -> A, reply to send: admitted (now or earlier)
	mRefused         // B -> A, reply to send: refused, the key is fenced
	mQApplied        // B -> A, reply to query: admitted
	mQAbsent         // B -> A, reply to query: nothing (read-only lookup)
	mQFenced         // B -> A, reply to query: fenced, never admissible
	nKinds
)

var kindName = [nKinds]string{"send", "query", "reply-applied", "reply-refused", "query-applied", "query-absent", "query-fenced"}

type state struct {
	A    [maxKeys]int8
	Conn [maxKeys]int8 // transport connection per key
	QC   [maxKeys]int8 // query connection per key (cDead or cLive)
	Run  int8
	Next int8 // keys used
	Ep   int8 // A's current epoch, 1-based

	BAdm  [maxKeys]int8 // admissions under key (more than 1 only without key deduplication)
	Ever  [maxKeys]int8 // admissions B ever made under key; a restore does not undo what B's run already did
	BFen  [maxKeys]bool // fenced
	BPend [maxKeys]int8 // non-atomic fence: absence read, fence write pending; value is the query epoch

	Net [nKinds][maxKeys][maxEpochs]int8

	Drops, Dups, Crashes, Timeouts, Rollbacks int8
}

// policy is A's settlement rule for a gated key whose connection has died.
type policy int

const (
	pNone       policy = iota // leave it unknown (today's ordinary profile)
	pRelease                  // release unknown (4E) and retry under a fresh key
	pLookup                   // read-only lookup: absent means not applied
	pFence                    // fence-if-absent: fenced means not applied; adopt applied
	pFenceNoAdo               // fence-if-absent, but A cannot adopt "applied"
)

type design struct {
	id, name  string
	policy    policy
	nonAtomic bool // B reads absence and writes the fence in separate commits
	noDedup   bool // B admits a second arrival of the same key again
	rollback  bool // B may be restored once from an empty backup
	// Attacks on the selected design.
	eager   bool // A may query a gated key while its own transport is still pending or live
	outlive bool // a crash may leave a pending transport that still transmits
	stale   bool // A accepts a reply on any connection and from any epoch
	// faults bounds the adversary.
	drops, dups, crashes, timeouts int8
}

func (d design) query() bool {
	return d.policy == pLookup || d.policy == pFence || d.policy == pFenceNoAdo
}

type step struct {
	next      state
	label     string
	fault     bool
	violation string
}

func (s state) inFlight(k, key int, ep int8) bool { return s.Net[k][key][ep-1] > 0 }

func (s *state) put(k, key int, ep int8) {
	if s.Net[k][key][ep-1] < netCap {
		s.Net[k][key][ep-1]++
	}
}

// gate starts the next attempt, or fails the run when attempts are spent.
func (s *state) gate() string {
	if int(s.Next) >= maxKeys {
		s.Run = failed
		return "fail (attempts spent)"
	}
	k := s.Next
	s.Next++
	s.A[k], s.Conn[k] = aGated, cPending
	return fmt.Sprintf("gate k%d", k)
}

// settle records a result for key and runs A's program: applied finishes the
// run, anything else retries under a fresh key.
func (s *state) settle(key int, outcome int8) string {
	s.A[key] = outcome
	s.Conn[key], s.QC[key] = cDead, cDead
	if outcome == aApplied {
		if s.Run == running {
			s.Run = delivered
		}
		return ""
	}
	if s.Run == running && int(s.Next) == key+1 {
		return "; " + s.gate()
	}
	return ""
}

func (s state) check() string {
	n := 0
	for k := 0; k < maxKeys; k++ {
		n += int(s.Ever[k])
		if s.A[k] == aRefused && s.Ever[k] > 0 {
			return "contradicted: A recorded not-applied for a key B admitted"
		}
		if s.A[k] == aApplied && s.Ever[k] == 0 {
			return "invented: A recorded applied for a key B never admitted"
		}
	}
	if n > 1 {
		return "duplicate: B accepted M more than once"
	}
	return ""
}

func successors(s state, d design) []step {
	var out []step
	add := func(n state, label string, fault bool) {
		out = append(out, step{n, label, fault, n.check()})
	}
	if s.Next == 0 {
		n := s
		add(n, n.gate(), false)
		return out
	}
	for key := 0; key < int(s.Next); key++ {
		// A's transport transmits.
		if s.Conn[key] == cPending {
			n := s
			n.Conn[key] = cLive
			n.put(mSend, key, s.Ep)
			add(n, fmt.Sprintf("A transmits k%d", key), false)
		}
		// A's transport gives up. Spurious timeouts are faults; a timeout once
		// nothing for this connection is left in flight is the normal way a
		// lost message is noticed, so it is not.
		if s.Conn[key] != cDead && s.A[key] == aGated {
			lost := !s.inFlight(mSend, key, s.Ep) && !s.inFlight(mApplied, key, s.Ep) && !s.inFlight(mRefused, key, s.Ep)
			if s.Conn[key] == cLive && lost {
				n := s
				n.Conn[key] = cDead
				add(n, fmt.Sprintf("A detects loss k%d", key), false)
			} else if s.Timeouts < d.timeouts {
				n := s
				n.Conn[key] = cDead
				n.Timeouts++
				add(n, fmt.Sprintf("A times out k%d", key), true)
			}
		}
		if s.QC[key] == cLive {
			lost := !s.inFlight(mQuery, key, s.Ep) && !s.inFlight(mQApplied, key, s.Ep) && !s.inFlight(mQAbsent, key, s.Ep) && !s.inFlight(mQFenced, key, s.Ep) && s.BPend[key] != s.Ep
			if lost {
				n := s
				n.QC[key] = cDead
				add(n, fmt.Sprintf("A detects query loss k%d", key), false)
			}
		}
		// Settlement of an unknown key: gated, no live transport (or, eagerly,
		// any gated key).
		if s.A[key] == aGated && (s.Conn[key] == cDead || (d.eager && d.query())) {
			switch {
			case d.policy == pRelease:
				n := s
				l := "A releases k" + fmt.Sprint(key) + n.settle(key, aReleased)
				add(n, l, false)
			case d.query() && s.QC[key] == cDead:
				n := s
				n.QC[key] = cLive
				n.put(mQuery, key, s.Ep)
				add(n, fmt.Sprintf("A queries k%d", key), false)
			}
		}
	}
	// A crashes: every connection ends; durable records stay.
	if s.Crashes < d.crashes && int(s.Ep) < maxEpochs {
		n := s
		n.Ep++
		n.Crashes++
		for k := range n.Conn {
			n.Conn[k], n.QC[k] = cDead, cDead
		}
		add(n, "A crashes", true)
		if d.outlive {
			m := n
			orphan := false
			for k := range s.Conn {
				if s.Conn[k] == cPending {
					m.put(mSend, k, s.Ep)
					orphan = true
				}
			}
			if orphan {
				add(m, "A crashes; a pending transport still transmits", true)
			}
		}
	}
	// B rollback: the store is restored from a backup taken before any key.
	if d.rollback && s.Rollbacks == 0 {
		n := s
		n.Rollbacks++
		n.BAdm, n.BFen, n.BPend = [maxKeys]int8{}, [maxKeys]bool{}, [maxKeys]int8{}
		add(n, "B restored from backup", true)
	}
	// B's second commit of a non-atomic fence.
	for key := 0; key < maxKeys; key++ {
		if ep := s.BPend[key]; ep != 0 {
			n := s
			n.BPend[key] = 0
			n.BFen[key] = true
			n.put(mQFenced, key, ep)
			add(n, fmt.Sprintf("B writes fence k%d", key), false)
		}
	}
	// The network.
	for k := 0; k < nKinds; k++ {
		for key := 0; key < maxKeys; key++ {
			for e := int8(1); e <= maxEpochs; e++ {
				if !s.inFlight(k, key, e) {
					continue
				}
				if s.Drops < d.drops {
					n := s
					n.Net[k][key][e-1]--
					n.Drops++
					add(n, fmt.Sprintf("drop %s k%d", kindName[k], key), true)
				}
				if s.Dups < d.dups && s.Net[k][key][e-1] < netCap {
					n := s
					n.Net[k][key][e-1]++
					n.Dups++
					add(n, fmt.Sprintf("duplicate %s k%d", kindName[k], key), true)
				}
				n := s
				n.Net[k][key][e-1]--
				label := deliver(&n, d, k, key, e)
				add(n, label, false)
			}
		}
	}
	return out
}

// deliver applies one message at its destination.
func deliver(s *state, d design, k, key int, e int8) string {
	name := fmt.Sprintf("deliver %s k%d", kindName[k], key)
	switch k {
	case mSend:
		switch {
		case s.BFen[key]:
			s.put(mRefused, key, e)
		case s.BAdm[key] > 0 && !d.noDedup:
			s.put(mApplied, key, e)
		default:
			s.BAdm[key]++
			s.Ever[key]++
			s.put(mApplied, key, e)
			name += " (B admits)"
		}
	case mQuery:
		switch {
		case s.BAdm[key] > 0:
			s.put(mQApplied, key, e)
		case d.policy == pLookup:
			s.put(mQAbsent, key, e)
		case s.BFen[key]:
			s.put(mQFenced, key, e)
		case d.nonAtomic:
			if s.BPend[key] == 0 {
				s.BPend[key] = e
			}
			name += " (B reads absent)"
		default:
			s.BFen[key] = true
			s.put(mQFenced, key, e)
			name += " (B fences)"
		}
	default:
		// A reply reaches A only on the live connection that carried its request.
		query := k >= mQApplied
		live := s.Conn[key] == cLive
		if query {
			live = s.QC[key] == cLive
		}
		if d.stale {
			live = true
		}
		if (e != s.Ep && !d.stale) || !live || s.A[key] != aGated {
			if query && e == s.Ep {
				s.QC[key] = cDead
			}
			return name + " (discarded)"
		}
		switch k {
		case mApplied:
			name += s.settle(key, aApplied)
		case mRefused:
			name += s.settle(key, aRefused)
		case mQApplied:
			if d.policy == pFenceNoAdo {
				s.QC[key] = cDead
				name += " (cannot adopt)"
			} else {
				name += " (adopt)" + s.settle(key, aApplied)
			}
		case mQAbsent:
			name += " (not applied)" + s.settle(key, aRefused)
		case mQFenced:
			if d.policy == pFenceNoAdo {
				name += " (release)" + s.settle(key, aReleased)
			} else {
				name += " (not applied)" + s.settle(key, aRefused)
			}
		}
	}
	return name
}

type result struct {
	states    int
	violation string
	trace     []string
	stuck     int      // reachable states with no fault-free path to a terminal run
	stuckAt   []string // shortest trace to a stuck state
	exactOnce bool     // some terminal state delivered M exactly once
	failedRun bool     // some terminal state failed honestly
	labels    map[string]bool
}

func explore(d design) result {
	type node struct {
		parent int
		label  string
	}
	start := state{Ep: 1}
	index := map[state]int{start: 0}
	states := []state{start}
	nodes := []node{{-1, ""}}
	good := [][]int{nil} // fault-free successors, for the liveness check
	r := result{labels: map[string]bool{}}
	trace := func(i int) []string {
		var t []string
		for ; i > 0; i = nodes[i].parent {
			t = append(t, nodes[i].label)
		}
		for a, b := 0, len(t)-1; a < b; a, b = a+1, b-1 {
			t[a], t[b] = t[b], t[a]
		}
		return t
	}
	for i := 0; i < len(states); i++ {
		for _, st := range successors(states[i], d) {
			r.labels[strings.SplitN(st.label, " k", 2)[0]] = true
			for _, tag := range []string{"(adopt)", "(not applied)", "(discarded)", "(B fences)"} {
				if strings.Contains(st.label, tag) {
					r.labels[tag] = true
				}
			}
			j, seen := index[st.next]
			if !seen {
				j = len(states)
				index[st.next] = j
				states = append(states, st.next)
				nodes = append(nodes, node{i, st.label})
				good = append(good, nil)
				if st.violation != "" && r.violation == "" {
					r.violation = st.violation
					r.trace = trace(j)
				}
			}
			if !st.fault {
				good[i] = append(good[i], j)
			}
		}
	}
	r.states = len(states)
	// Backward fixpoint: a state is live if it is terminal or has a fault-free
	// successor that is live.
	live := make([]bool, len(states))
	for i, s := range states {
		live[i] = s.Run != running
		if s.Run == delivered {
			n := 0
			for _, a := range s.Ever {
				n += int(a)
			}
			r.exactOnce = r.exactOnce || n == 1
		}
		r.failedRun = r.failedRun || s.Run == failed
	}
	for changed := true; changed; {
		changed = false
		for i := range states {
			if live[i] {
				continue
			}
			for _, j := range good[i] {
				if live[j] {
					live[i], changed = true, true
					break
				}
			}
		}
	}
	for i := range states {
		if !live[i] {
			if r.stuck == 0 {
				r.stuckAt = trace(i)
			}
			r.stuck++
		}
	}
	return r
}

var designs = []design{
	{id: "F1", name: "no settlement (ordinary profile today)", policy: pNone},
	{id: "F2", name: "release unknown, retry under a fresh key", policy: pRelease},
	{id: "F3", name: "read-only lookup; absent means not applied", policy: pLookup},
	{id: "F4", name: "fence-if-absent, two commits at B", policy: pFence, nonAtomic: true},
	{id: "F5", name: "fence-if-absent, B without key deduplication", policy: pFence, noDedup: true},
	{id: "F6", name: "fence-if-absent, B restored from backup", policy: pFence, rollback: true},
	{id: "F7", name: "fence-if-absent; A cannot adopt applied (implementable today)", policy: pFenceNoAdo},
	{id: "F8", name: "selected: atomic fence-if-absent + adopt", policy: pFence},
	{id: "F9", name: "selected, attacked: eager query, outliving transport, stale replies", policy: pFence, eager: true, outlive: true, stale: true},
	{id: "F10", name: "fence-if-absent, B restored from backup, no duplication", policy: pFence, rollback: true},
	{id: "F11", name: "read-only lookup, eager query (gate is not the send)", policy: pLookup, eager: true},
}

// expected names each design's required outcome: a violation prefix, "stuck",
// or "" for the selected design.
var expected = map[string]string{
	"F1":  "stuck",
	"F2":  "duplicate",
	"F3":  "contradicted",
	"F4":  "contradicted",
	"F5":  "duplicate",
	"F6":  "duplicate",
	"F7":  "stuck",
	"F8":  "",
	"F9":  "",
	"F10": "contradicted",
	"F11": "contradicted",
}

func withFaults(d design) design {
	d.drops, d.dups, d.crashes, d.timeouts = 2, 1, 1, 1
	if d.id == "F10" {
		d.dups = 0
	}
	return d
}

func TestDesigns(t *testing.T) {
	for _, d := range designs {
		d := withFaults(d)
		t.Run(d.id, func(t *testing.T) {
			r := explore(d)
			want := expected[d.id]
			outcome := "none"
			switch {
			case r.violation != "":
				outcome = r.violation
			case r.stuck > 0:
				outcome = fmt.Sprintf("stuck (%d states)", r.stuck)
			}
			t.Logf("%s %s: %d states, %s", d.id, d.name, r.states, outcome)
			if r.violation != "" {
				t.Logf("  counterexample: %s", strings.Join(r.trace, ", "))
			} else if r.stuck > 0 {
				t.Logf("  stuck after: %s", strings.Join(r.stuckAt, ", "))
			}
			switch want {
			case "":
				if r.violation != "" || r.stuck > 0 {
					t.Fatalf("selected design: violation %q, %d stuck states", r.violation, r.stuck)
				}
				if !r.exactOnce || !r.failedRun {
					t.Fatalf("selected design must reach exactly-once delivery (%v) and an honest failure (%v)", r.exactOnce, r.failedRun)
				}
			case "stuck":
				if r.violation != "" {
					t.Fatalf("want only stuck, got violation %q", r.violation)
				}
				if r.stuck == 0 {
					t.Fatalf("want stuck states, got none")
				}
			default:
				if !strings.HasPrefix(r.violation, want) {
					t.Fatalf("want %s, got %q", want, r.violation)
				}
			}
		})
	}
}

// TestSelectedReachesTheAttacks checks that the attacks on the selected design
// are exercised, not vacuously absent: a send arriving after its key was
// fenced, an adopted admission, a pending transport that outlives its owner,
// and a stale reply.
func TestSelectedReachesTheAttacks(t *testing.T) {
	for _, d := range designs {
		if d.id != "F9" {
			continue
		}
		r := explore(withFaults(d))
		for _, l := range []string{"deliver reply-refused", "(adopt)", "(not applied)", "(B fences)", "A crashes; a pending transport still transmits", "(discarded)"} {
			if !r.labels[l] {
				t.Errorf("F9 never reaches %q", l)
			}
		}
	}
}

// TestSelectedLargerBounds reruns the selected design with more faults.
func TestSelectedLargerBounds(t *testing.T) {
	if testing.Short() {
		t.Skip("larger bounds")
	}
	d := design{id: "F8+", policy: pFence, drops: 3, dups: 2, crashes: 1, timeouts: 2}
	r := explore(d)
	t.Logf("F8 with drops 3, duplicates 2, crash 1, spurious timeouts 2: %d states, violation %q, stuck %d", r.states, r.violation, r.stuck)
	if r.violation != "" || r.stuck > 0 || !r.exactOnce {
		t.Fatalf("selected design failed at larger bounds: %q, %d stuck", r.violation, r.stuck)
	}
}
