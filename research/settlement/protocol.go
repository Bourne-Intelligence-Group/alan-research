package settlement

import (
	"fmt"
	"strings"
)

// The protocol model: one sender A delivers one logical message M to one
// receiver B, under up to K attempts. It extends the Phase 4I model
// (research/peerfence) with a switch for every assumption the selected design
// relies on, so that each can be dropped on its own (Phase 4J question 3), and
// with receiver backup and restore, incarnations and an external anchor
// (question 2).
//
// Properties, over M and over all of B's history:
//
//	S1 duplicate     B's run accepted M more than once
//	S2 contradicted  A holds "not applied" for a key B's run accepted
//	S3 invented      A holds "applied" for a key B's run never accepted
//	L1 settlement    from every reachable state, a fault-free path reaches a
//	                 terminal run (checked by the engine)

const (
	K = 3 // attempt keys
	E = 2 // A owner epochs
	// netCap bounds copies of one message in flight.
	netCap = 2
)

// A's durable record of one key.
const (
	aNone = iota
	aGated
	aApplied
	aNotApplied
	aReleased // released unknown (Phase 4E): the program was told "unknown"
)

// Connection state.
const (
	cDead = iota
	cPending
	cLive
)

// Run state.
const (
	running = iota
	delivered
	failed
)

// Messages. Each names a key and the A epoch of its connection.
const (
	mSend = iota
	mQuery
	mApplied  // reply to send: admitted
	mRefused  // reply to send: fenced key
	mQApplied // reply to query: admitted
	mQFenced  // reply to query: fenced (or refused)
	mQAbsent  // reply to read-only lookup: nothing held
	mIndet    // reply to either: B cannot answer for this key (suspect key after a detected rollback)
	nKinds
)

var kindName = [nKinds]string{"send", "query", "reply-applied", "reply-refused", "query-applied", "query-fenced", "query-absent", "indeterminate"}

// Uncommitted receiver writes (reply-before-commit designs).
const (
	uNone = iota
	uAdm
	uFen
)

// Rollback detection modes.
const (
	rbNone       = iota // B is never restored
	rbUndetected        // B may be restored; nothing notices
	rbAnchorSync        // every durable write is recorded in an external monotonic anchor before B replies
	rbAnchorLazy        // the anchor catches up after B replies
)

// abackup is the sender's durable state in a backup.
type abackup struct {
	A    [K]int8
	Tag  [K]int8
	Run  int8
	Next int8
	AInc int8
}

type bstate struct {
	Adm [K]int8
	Fen [K]bool
	Ver int8 // durable writes so far
	Inc int8 // receiver incarnation, changed only on a detected rollback
}

// State is one protocol state.
type State struct {
	A       [K]int8
	Conn    [K]int8
	QC      [K]int8
	Durable [K]bool // A's record of the key is committed (LoseGate designs only start it false)
	Vol     [K]bool // A's result for the key is not yet committed (VolatileResult)
	Tag     [K]int8 // B incarnation A believed at gate time
	Run     int8
	Next    int8 // next key to gate
	Tries   int8 // attempts made (ReuseKey)
	Ep      int8
	AInc    int8

	B     bstate
	Ever  [K]int8 // accepted by B's run, over all history
	Unc   [K]int8 // reply-before-commit: write not yet durable
	Pend  [K]int8 // non-atomic fence: absence read, write pending (query epoch)
	Bk    bstate  // backup
	HasBk bool
	AnVer int8 // external anchor
	AnInc int8
	Part  bool // permanent partition

	ABk    abackup // sender backup
	HasABk bool
	Burned int8 // fresh-namespace restore: key ids below this are never reissued

	Net [nKinds][K][E]int8

	Conf      [K]bool // first-wins adoption saw contradictory evidence
	Amplified bool    // A discarded an applied result or retried while holding one
	Releases  int8

	Drops, Dups, Crashes, BCrashes, Timeouts, Restores, Lies int8
}

// Design is one protocol variant: the selected design plus switches.
type Design struct {
	ID, Name string

	Lookup            bool // read-only lookup instead of fence-if-absent
	NonAtomic         bool // fence read and write in two commits
	NoDedup           bool // B admits a second arrival of a key again
	NoAdopt           bool // A cannot record "applied" from a query
	ReplyBeforeCommit bool // B replies before its write is durable
	Liar              bool // B may answer "fenced" for an admitted key once
	LoseGate          bool // A may transmit before its gate is durable; a crash loses it
	FreshOnRegate     bool // with LoseGate: a lost gate's key is not reissued
	VolatileResult    bool // A's adoption and its retry commit in a later step
	ReuseKey          bool // a retry reuses the fenced key
	Partition         bool // the network may partition permanently
	Eager             bool // A may query while its transport is pending or live
	Outlive           bool // a pending transport may transmit after A crashes
	Stale             bool // A accepts replies on any connection, any epoch
	Rollback          int  // rbNone, rbUndetected, rbAnchorSync, rbAnchorLazy
	// SenderRollback lets A be restored from a backup (using its crash budget):
	// 1 keeps A's namespace, so keys are re-derived; 2 gives A a fresh
	// namespace, so every key after the restore is new to B.
	SenderRollback int

	// Question 4: adoption.
	LastWins         bool   // later evidence overwrites a settled result
	NoBinding        bool   // evidence is applied to the awaiting attempt without checking its key
	RetryBeforeAdopt bool   // the retry is committed before the adoption that authorized it
	Release          bool   // an operator may release one unknown attempt (Phase 4E)
	ReleaseRetry     bool   // a release authorizes a retry (Phase 4E today)
	LatestOnly       bool   // the program re-decides only when the latest attempt settles
	Only             string // report only violations with this prefix

	Drops, Dups, Crashes, BCrashes, Timeouts int8
}

// Default faults for a design: the Phase 4I bounds plus one of each
// design-specific fault.
func (d Design) WithFaults() Design {
	d.Drops, d.Dups, d.Crashes, d.Timeouts = 2, 1, 1, 1
	if d.ReplyBeforeCommit {
		d.BCrashes = 1
	}
	return d
}

// Init is the initial state.
func Init() State { return State{Ep: 1, AInc: 1, B: bstate{Inc: 1}, AnInc: 1} }

// Terminal reports a finished run.
func Terminal(s State) bool { return s.Run != running }

func (s State) inFlight(k, key int, ep int8) bool { return s.Net[k][key][ep-1] > 0 }

func (s *State) put(k, key int, ep int8) {
	if s.Net[k][key][ep-1] < netCap {
		s.Net[k][key][ep-1]++
	}
}

func (s *State) gate(d Design) string {
	if d.ReuseKey && s.Next > 0 {
		if int(s.Tries) >= K {
			s.Run = failed
			return "fail (attempts spent)"
		}
		s.Tries++
		s.A[0], s.Conn[0] = aGated, cPending
		return "regate k0"
	}
	if int(s.Next) >= K {
		s.Run = failed
		return "fail (attempts spent)"
	}
	k := s.Next
	s.Next++
	s.Tries++
	s.A[k], s.Conn[k], s.Tag[k] = aGated, cPending, s.AInc
	s.Durable[k] = !d.LoseGate
	return fmt.Sprintf("gate k%d", k)
}

// settle records a result for key and runs A's program.
func (s *State) settle(d Design, key int, outcome int8) string {
	if prev := s.A[key]; prev == aApplied || prev == aNotApplied {
		if prev == outcome {
			return " (duplicate evidence)"
		}
		if !d.LastWins {
			s.Conf[key] = true
			return " (conflict recorded; result kept)"
		}
		if prev == aApplied {
			s.Amplified = true
		}
		if s.Run == delivered {
			s.Run = running
		}
	}
	s.A[key] = outcome
	s.Conn[key], s.QC[key] = cDead, cDead
	if d.VolatileResult || d.RetryBeforeAdopt {
		s.Vol[key] = true
	}
	if outcome == aApplied {
		if s.Run == running {
			s.Run = delivered
		}
		return ""
	}
	// The program re-runs on every adoption: it retries once every attempt is
	// settled not applied. LatestOnly re-decides only on the latest attempt.
	latest := int(s.Next) == key+1 || d.ReuseKey || !d.LatestOnly
	if s.Run == running && latest && s.retryAuthorized(d) {
		l := "; " + s.gate(d)
		if d.VolatileResult && !d.ReuseKey && s.Run == running {
			s.Durable[s.Next-1] = false
		}
		return l
	}
	return ""
}

// retryAuthorized: a retry of M needs every earlier attempt settled not
// applied. A released attempt counts only under ReleaseRetry (4E today).
func (s *State) retryAuthorized(d Design) bool {
	ok := true
	for k := 0; k < int(s.Next); k++ {
		switch s.A[k] {
		case aNotApplied:
		case aReleased:
			ok = ok && d.ReleaseRetry
		case aApplied:
			s.Amplified = true
			ok = ok && d.LastWins
		default:
			ok = false
		}
	}
	return ok
}

// Check returns the safety violation of a state, or "".
func Check(s State) string {
	n := 0
	for k := 0; k < K; k++ {
		n += int(s.Ever[k])
		if s.A[k] == aNotApplied && s.Ever[k] > 0 {
			return "S2 contradicted: A holds not-applied for a key B accepted"
		}
		if s.A[k] == aApplied && s.Ever[k] == 0 {
			return "S3 invented: A holds applied for a key B never accepted"
		}
	}
	if n > 1 {
		return "S1 duplicate: B accepted M more than once"
	}
	if s.Amplified {
		return "S5 amplified: A discarded an applied result or retried while holding one"
	}
	return ""
}

func (s State) held(k int) bool { return s.B.Adm[k] > 0 || s.B.Fen[k] }

// write records one durable receiver write and keeps the anchor in step.
func (s *State) write(d Design) {
	s.B.Ver++
	if d.Rollback == rbAnchorSync {
		s.AnVer = s.B.Ver
	}
}

// Successors enumerates every transition of s under d.
func Successors(d Design) func(State) []Step[State] {
	return func(s State) []Step[State] {
		var out []Step[State]
		add := func(n State, label string, fault bool) {
			v := Check(n)
			if d.Only != "" && !strings.HasPrefix(v, d.Only) {
				v = ""
			}
			out = append(out, Step[State]{n, label, fault, v})
		}
		if s.Next == 0 && s.Run == running {
			n := s
			add(n, n.gate(d), false)
		}
		for key := 0; key < int(s.Next); key++ {
			// A commits a volatile gate or result.
			if !s.Durable[key] && s.A[key] == aGated && !s.anyVolatile() {
				n := s
				n.Durable[key] = true
				add(n, fmt.Sprintf("A commits gate k%d", key), false)
			}
			if s.Vol[key] {
				n := s
				// The log is sequential: committing this result commits every
				// earlier volatile record with it.
				for j := range n.Vol {
					n.Vol[j] = false
				}
				for j := range n.Durable {
					if n.A[j] == aGated {
						n.Durable[j] = true
					}
				}
				add(n, fmt.Sprintf("A commits result k%d", key), false)
			}
			// A's transport transmits: only a committed gate, unless LoseGate.
			if s.Conn[key] == cPending && (s.Durable[key] || d.LoseGate) && (!s.anyVolatile() || d.RetryBeforeAdopt) {
				n := s
				n.Conn[key] = cLive
				n.put(mSend, key, s.Ep)
				add(n, fmt.Sprintf("A transmits k%d", key), false)
			}
			if s.Conn[key] != cDead && s.A[key] == aGated {
				lost := !s.inFlight(mSend, key, s.Ep) && !s.inFlight(mApplied, key, s.Ep) && !s.inFlight(mRefused, key, s.Ep) && !s.inFlight(mIndet, key, s.Ep)
				if s.Conn[key] == cLive && lost {
					n := s
					n.Conn[key] = cDead
					add(n, fmt.Sprintf("A detects loss k%d", key), false)
				} else if s.Timeouts < d.Timeouts {
					n := s
					n.Conn[key] = cDead
					n.Timeouts++
					add(n, fmt.Sprintf("A times out k%d", key), true)
				}
			}
			if s.QC[key] == cLive {
				lost := s.BPendFor(key) == 0
				for _, k := range []int{mQuery, mQApplied, mQFenced, mQAbsent, mIndet} {
					lost = lost && !s.inFlight(k, key, s.Ep)
				}
				if lost {
					n := s
					n.QC[key] = cDead
					add(n, fmt.Sprintf("A detects query loss k%d", key), false)
				}
			}
			if d.Release && s.Releases == 0 && s.A[key] == aGated && s.Conn[key] == cDead && s.QC[key] == cDead {
				n := s
				n.Releases++
				n.A[key] = aReleased
				l := fmt.Sprintf("operator releases k%d", key)
				if n.Run == running && int(n.Next) == key+1 && n.retryAuthorized(d) {
					l += "; " + n.gate(d)
				}
				add(n, l, false)
			}
			if (s.A[key] == aGated || s.A[key] == aReleased) && s.Durable[key] && s.QC[key] == cDead && (s.Conn[key] == cDead || d.Eager) {
				n := s
				n.QC[key] = cLive
				n.put(mQuery, key, s.Ep)
				add(n, fmt.Sprintf("A queries k%d", key), false)
			}
		}
		// A crashes: connections end; uncommitted records are lost.
		if s.Crashes < d.Crashes && int(s.Ep) < E {
			n := s
			n.Ep++
			n.Crashes++
			for k := range n.Conn {
				n.Conn[k], n.QC[k] = cDead, cDead
			}
			for k := 0; k < K; k++ {
				if n.Vol[k] {
					// The adoption and the retry it authorized were not committed.
					n.Vol[k] = false
					n.A[k] = aGated
					n.Run = running
				}
			}
			for k := 0; k < K; k++ {
				if n.A[k] == aApplied {
					n.Run = delivered // the program resumes from a durable applied result
				}
			}
			regate := false
			for k := int(n.Next) - 1; k >= 0; k-- {
				if n.A[k] != aGated || n.Durable[k] {
					continue
				}
				n.A[k], n.Durable[k] = aNone, true
				if d.FreshOnRegate {
					regate = n.Run == running // the key id is burned; M goes out under a new one
				} else if k == int(n.Next)-1 {
					n.Next-- // the key is derived from the program position and reissued
					n.Tries--
				}
			}
			if n.Next == 0 {
				n.Run = running
			}
			// The program re-executes from durable state: if the latest attempt
			// is settled not applied (or was lost with a burned key), it gates
			// the next one again.
			again := false
			if n.Run == running && n.Next > 0 {
				if d.LatestOnly {
					again = n.A[n.Next-1] == aNotApplied
				} else {
					again = n.retryAuthorized(d)
				}
			}
			if n.Run == running && n.Next > 0 && (regate || again) && !d.ReuseKey {
				n.gate(d)
			}
			add(n, "A crashes", true)
			if d.Outlive {
				m := n
				orphan := false
				for k := range s.Conn {
					if s.Conn[k] == cPending && s.Durable[k] {
						m.put(mSend, k, s.Ep)
						orphan = true
					}
				}
				if orphan {
					add(m, "A crashes; a pending transport still transmits", true)
				}
			}
		}
		if d.SenderRollback != 0 {
			if !s.HasABk {
				n := s
				n.HasABk = true
				n.ABk = abackup{s.A, s.Tag, s.Run, s.Next, s.AInc}
				add(n, "A backed up", false)
			} else if s.Crashes < d.Crashes && int(s.Ep) < E {
				n := s
				n.Ep++
				n.Crashes++
				burned := s.Next
				n.A, n.Tag, n.Run, n.Next, n.AInc = s.ABk.A, s.ABk.Tag, s.ABk.Run, s.ABk.Next, s.ABk.AInc
				n.Conn, n.QC, n.Vol = [K]int8{}, [K]int8{}, [K]bool{}
				n.Durable = [K]bool{true, true, true}
				n.Tries = n.Next
				label := "A restored from backup (same namespace)"
				if d.SenderRollback == 2 {
					// Fresh namespace: ids already used are never reissued. Model
					// this by keeping the restored records but skipping ahead.
					if burned > n.Next {
						n.Burned = burned
					}
					label = "A restored from backup (fresh namespace)"
				}
				if n.Run == running && (n.Next == 0 || n.A[n.Next-1] == aNotApplied) {
					if n.Burned > n.Next {
						for k := n.Next; k < n.Burned; k++ {
							n.A[k] = aNone
						}
						n.Next = n.Burned
					}
					if n.Next > 0 || n.Burned > 0 {
						n.gate(d)
					}
				}
				add(n, label, true)
			}
		}
		// Receiver: commit of a reply-before-commit write, and the crash that
		// loses it.
		for key := 0; key < K; key++ {
			switch s.Unc[key] {
			case uAdm:
				n := s
				n.Unc[key] = uNone
				n.B.Adm[key]++
				n.Ever[key]++
				n.write(d)
				add(n, fmt.Sprintf("B commits admission k%d", key), false)
			case uFen:
				n := s
				n.Unc[key] = uNone
				n.B.Fen[key] = true
				n.write(d)
				add(n, fmt.Sprintf("B commits fence k%d", key), false)
			}
			if ep := s.Pend[key]; ep != 0 {
				n := s
				n.Pend[key] = 0
				n.B.Fen[key] = true
				n.write(d)
				n.put(mQFenced, key, ep)
				add(n, fmt.Sprintf("B writes fence k%d", key), false)
			}
		}
		if s.BCrashes < d.BCrashes {
			n := s
			n.BCrashes++
			n.Unc = [K]int8{}
			add(n, "B crashes", true)
		}
		// Backup, restore and the anchor.
		if d.Rollback != rbNone {
			if !s.HasBk {
				n := s
				n.Bk, n.HasBk = s.B, true
				add(n, "B backed up", false)
			} else if s.Restores == 0 {
				n := s
				n.Restores++
				n.B = s.Bk
				n.Pend, n.Unc = [K]int8{}, [K]int8{}
				label := "B restored from backup"
				if (d.Rollback == rbAnchorSync || d.Rollback == rbAnchorLazy) && n.B.Ver < s.AnVer {
					n.B.Inc = s.AnInc + 1
					n.AnInc = n.B.Inc
					n.AnVer = n.B.Ver
					label += " (anchor detects; new incarnation)"
				}
				add(n, label, true)
			}
			if d.Rollback == rbAnchorLazy && s.AnVer < s.B.Ver {
				n := s
				n.AnVer = s.B.Ver
				add(n, "anchor catches up", false)
			}
		}
		if d.Partition && !s.Part {
			n := s
			n.Part = true
			add(n, "permanent partition", true)
		}
		// The network.
		for k := 0; k < nKinds; k++ {
			for key := 0; key < K; key++ {
				for e := int8(1); e <= E; e++ {
					if !s.inFlight(k, key, e) {
						continue
					}
					if s.Drops < d.Drops {
						n := s
						n.Net[k][key][e-1]--
						n.Drops++
						add(n, fmt.Sprintf("drop %s k%d", kindName[k], key), true)
					}
					if s.Dups < d.Dups && s.Net[k][key][e-1] < netCap {
						n := s
						n.Net[k][key][e-1]++
						n.Dups++
						add(n, fmt.Sprintf("duplicate %s k%d", kindName[k], key), true)
					}
					if s.Part {
						continue
					}
					if (k == mSend || k == mQuery) && s.Unc[key] != uNone {
						continue // B serializes work on one key
					}
					n := s
					n.Net[k][key][e-1]--
					label := deliver(&n, d, k, key, e)
					add(n, label, false)
					if d.Liar && k == mQuery && s.Lies == 0 && s.B.Adm[key] > 0 {
						m := s
						m.Net[k][key][e-1]--
						m.Lies++
						m.put(mQFenced, key, e)
						add(m, fmt.Sprintf("deliver query k%d (B lies: fenced)", key), true)
					}
				}
			}
		}
		return out
	}
}

// BPendFor reports a pending non-atomic fence for key.
func (s State) BPendFor(key int) int8 { return s.Pend[key] }

func (s State) anyVolatile() bool {
	for _, v := range s.Vol {
		if v {
			return true
		}
	}
	return false
}

// suspect reports a key B cannot answer for: tagged with an incarnation older
// than B's current one, and not held. Such a key may have been admitted in the
// history a restore erased.
func (s State) suspect(key int) bool {
	return s.Tag[key] < s.B.Inc && !s.held(key)
}

func deliver(s *State, d Design, k, key int, e int8) string {
	name := fmt.Sprintf("deliver %s k%d", kindName[k], key)
	switch k {
	case mSend:
		switch {
		case s.suspect(key):
			s.put(mIndet, key, e)
			name += " (suspect)"
		case s.B.Fen[key]:
			s.put(mRefused, key, e)
		case s.B.Adm[key] > 0 && !d.NoDedup:
			s.put(mApplied, key, e)
		case d.ReplyBeforeCommit:
			s.Unc[key] = uAdm
			s.put(mApplied, key, e)
			name += " (B replies before commit)"
		default:
			s.B.Adm[key]++
			s.Ever[key]++
			s.write(d)
			s.put(mApplied, key, e)
			name += " (B admits)"
		}
	case mQuery:
		switch {
		case s.B.Adm[key] > 0:
			s.put(mQApplied, key, e)
		case s.B.Fen[key]:
			s.put(mQFenced, key, e)
		case s.suspect(key):
			s.put(mIndet, key, e)
			name += " (suspect)"
		case d.Lookup:
			s.put(mQAbsent, key, e)
		case d.NonAtomic:
			if s.Pend[key] == 0 {
				s.Pend[key] = e
			}
			name += " (B reads absent)"
		case d.ReplyBeforeCommit:
			s.Unc[key] = uFen
			s.put(mQFenced, key, e)
			name += " (B replies fenced before commit)"
		default:
			s.B.Fen[key] = true
			s.write(d)
			s.put(mQFenced, key, e)
			name += " (B fences)"
		}
	default:
		query := k >= mQApplied
		live := s.Conn[key] == cLive
		if query {
			live = s.QC[key] == cLive
		}
		if k == mIndet {
			live = s.Conn[key] == cLive || s.QC[key] == cLive
		}
		if d.Stale {
			live = true
		}
		awaiting := s.A[key] == aGated || s.A[key] == aReleased
		settled := s.A[key] == aApplied || s.A[key] == aNotApplied
		if d.NoBinding && !awaiting && k != mIndet {
			// The defect: the reply is taken as the answer for whatever attempt
			// is awaiting, without checking the key it names.
			for g := int(s.Next) - 1; g >= 0; g-- {
				if g != key && (s.A[g] == aGated || s.A[g] == aReleased) {
					name += fmt.Sprintf(" (bound to k%d without a key check)", g)
					key, awaiting, settled, live = g, true, false, true
					break
				}
			}
		}
		if (e != s.Ep && !d.Stale) || !live || !(awaiting || (settled && d.Stale)) {
			if query && e == s.Ep {
				s.QC[key] = cDead
			}
			return name + " (discarded)"
		}
		switch k {
		case mApplied:
			name += s.settle(d, key, aApplied)
		case mRefused:
			name += s.settle(d, key, aNotApplied)
		case mQApplied:
			if d.NoAdopt {
				s.QC[key] = cDead
				name += " (cannot adopt)"
			} else {
				name += " (adopt)" + s.settle(d, key, aApplied)
			}
		case mQFenced, mQAbsent:
			name += " (not applied)" + s.settle(d, key, aNotApplied)
		case mIndet:
			s.Conn[key], s.QC[key] = cDead, cDead
			if s.AInc < s.B.Inc {
				s.AInc = s.B.Inc
			}
			name += " (stays unknown)"
		}
	}
	return name
}
