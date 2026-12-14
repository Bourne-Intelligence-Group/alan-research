package settlement

import "fmt"

// The reclamation model (Phase 4J question 1). A sends RK independent
// messages, one key each, pipelined: it may gate the next before the earlier
// ones are settled, so keys can be in flight out of order. Each key settles by
// fence-if-absent and adoption, as in the selected design. B may reclaim its
// per-key records under one of the policies below. Properties per key:
//
//	S1 B accepted a key's message more than once
//	S2 A holds not-applied for a key B accepted
//	S3 A holds applied for a key B never accepted
//	L1 every key settles once faults stop
//
// Time is abstract. "Bounded message lifetime" is the oracle "no copy of the
// key's send is still in flight", which is what a lifetime bound L and a
// reclamation delay T >= L buy (Watson's delta-t, TCP's TIME-WAIT).

const (
	RK  = 2 // keys (messages), pipelined
	REp = 2 // A epochs
)

// Reclamation policies.
const (
	KeepAll         = iota // never reclaim
	AckDelete              // delete a key's record when A acknowledges it settled
	AnyTime                // delete at any time (no lifetime bound)
	Lifetime               // delete once no copy of the send can arrive
	LifetimeAck            // delete once no copy can arrive and A acknowledged the key
	WatermarkAck           // keys below an A-acknowledged prefix are closed; their records go
	WatermarkHigh          // B closes every key below its highest admitted key; A reads closed as not applied
	WatermarkHighUn        // as WatermarkHigh, but A reads closed as unknown
	WatermarkEarly         // A acknowledges a prefix before its adoption is durable
	EpochFence             // a new A epoch closes every unheld key of older epochs, with no per-key write
	EpochFenceOff          // mutation: the epoch fence answers queries but does not refuse late sends
)

var policyName = map[int]string{
	KeepAll: "keep every record", AckDelete: "delete on per-key acknowledgement", AnyTime: "delete at any time",
	Lifetime: "delete after the message lifetime", LifetimeAck: "delete after the lifetime and an acknowledgement",
	WatermarkAck: "acknowledged watermark", WatermarkHigh: "watermark at highest admitted, closed read as not applied",
	WatermarkHighUn: "watermark at highest admitted, closed read as unknown", WatermarkEarly: "watermark acknowledged before adoption is durable",
	EpochFence: "epoch fence (new A epoch closes older unheld keys)", EpochFenceOff: "epoch fence enforced on queries only (mutation)",
}

// Reply and message kinds of this model.
const (
	rSend = iota
	rQuery
	rAck // A -> B: acknowledgement; key = highest acknowledged index
	rApplied
	rRefused
	rClosed // reply to send: below the watermark, B no longer knows the key
	rQApplied
	rQFenced
	rQClosed // below the watermark: admitted or fenced, B no longer knows which
	rKinds
)

var rName = [rKinds]string{"send", "query", "ack", "reply-applied", "reply-refused", "reply-closed", "query-applied", "query-fenced", "query-closed"}

// RState is one reclamation state.
type RState struct {
	A    [RK]int8
	Vol  [RK]bool // A's result is not yet durable (WatermarkEarly)
	Conn [RK]int8
	QC   [RK]int8
	Tag  [RK]int8 // A epoch at gate
	Next int8
	Ep   int8
	Ack  int8 // A has sent acknowledgements up to this count (watermark) or for these keys (bit set, AckDelete)

	Adm, Fen, Ever [RK]int8
	Gone           [RK]bool // B reclaimed the record
	WM             int8     // keys below WM are closed
	MinEp          int8     // keys tagged below MinEp are closed unless held
	Acked          int8     // B has received acknowledgements up to (watermark) or for (bits) keys

	Net [rKinds][RK][REp]int8

	Drops, Dups, Crashes, Timeouts int8
}

// RDesign is one reclamation variant.
type RDesign struct {
	Policy                         int
	Drops, Dups, Crashes, Timeouts int8
}

func (d RDesign) faults() RDesign { d.Drops, d.Dups, d.Crashes, d.Timeouts = 2, 1, 1, 1; return d }

// RInit is the initial reclamation state.
func RInit() RState { return RState{Ep: 1, MinEp: 1} }

// RTerminal: every key is settled.
func RTerminal(s RState) bool {
	for k := 0; k < RK; k++ {
		if s.A[k] != aApplied && s.A[k] != aNotApplied {
			return false
		}
	}
	return true
}

// RCheck returns the safety violation of a state.
func RCheck(s RState) string {
	for k := 0; k < RK; k++ {
		switch {
		case s.Ever[k] > 1:
			return fmt.Sprintf("S1 duplicate: B accepted key %d twice", k)
		case s.A[k] == aNotApplied && s.Ever[k] > 0:
			return fmt.Sprintf("S2 contradicted: A holds not-applied for key %d, which B accepted", k)
		case s.A[k] == aApplied && s.Ever[k] == 0:
			return fmt.Sprintf("S3 invented: key %d", k)
		}
	}
	return ""
}

func (s RState) in(k, key int, ep int8) bool { return s.Net[k][key][ep-1] > 0 }
func (s *RState) put(k, key int, ep int8) {
	if s.Net[k][key][ep-1] < netCap {
		s.Net[k][key][ep-1]++
	}
}
func (s RState) rows() int8 {
	var n int8
	for k := 0; k < RK; k++ {
		if (s.Adm[k] > 0 || s.Fen[k] > 0) && !s.Gone[k] {
			n++
		}
	}
	return n
}

// closed reports whether B treats key as closed without a record. send says
// which path asks: the EpochFenceOff mutation closes old-epoch keys for
// queries but forgets to refuse their late sends (an asymmetry between the
// two gates that read the same predicate).
func (s RState) closed(d RDesign, key int, send bool) bool {
	if int8(key) < s.WM {
		return true
	}
	held := (s.Adm[key] > 0 || s.Fen[key] > 0) && !s.Gone[key]
	switch d.Policy {
	case EpochFence:
		return !held && s.Tag[key] < s.MinEp
	case EpochFenceOff:
		return !held && s.Tag[key] < s.MinEp && !send
	}
	return false
}

func (s RState) settledDurably(k int) bool {
	return (s.A[k] == aApplied || s.A[k] == aNotApplied) && !s.Vol[k]
}

// RSuccessors enumerates reclamation transitions.
func RSuccessors(d RDesign) func(RState) []Step[RState] {
	return func(s RState) []Step[RState] {
		var out []Step[RState]
		add := func(n RState, label string, fault bool) {
			out = append(out, Step[RState]{n, label, fault, RCheck(n)})
		}
		if int(s.Next) < RK {
			n := s
			k := n.Next
			n.Next++
			n.A[k], n.Conn[k], n.Tag[k] = aGated, cPending, s.Ep
			add(n, fmt.Sprintf("gate k%d", k), false)
		}
		for key := 0; key < int(s.Next); key++ {
			if s.Vol[key] {
				n := s
				n.Vol[key] = false
				add(n, fmt.Sprintf("A commits result k%d", key), false)
			}
			if s.Conn[key] == cPending {
				n := s
				n.Conn[key] = cLive
				n.put(rSend, key, s.Ep)
				add(n, fmt.Sprintf("A transmits k%d", key), false)
			}
			if s.Conn[key] != cDead && s.A[key] == aGated {
				lost := !s.in(rSend, key, s.Ep) && !s.in(rApplied, key, s.Ep) && !s.in(rRefused, key, s.Ep) && !s.in(rClosed, key, s.Ep)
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
			if s.QC[key] == cLive && !s.in(rQuery, key, s.Ep) && !s.in(rQApplied, key, s.Ep) && !s.in(rQFenced, key, s.Ep) && !s.in(rQClosed, key, s.Ep) {
				n := s
				n.QC[key] = cDead
				add(n, fmt.Sprintf("A detects query loss k%d", key), false)
			}
			if s.A[key] == aGated && s.Conn[key] == cDead && s.QC[key] == cDead {
				n := s
				n.QC[key] = cLive
				n.put(rQuery, key, s.Ep)
				add(n, fmt.Sprintf("A queries k%d", key), false)
			}
		}
		// Acknowledgements.
		switch d.Policy {
		case AckDelete, LifetimeAck:
			for key := 0; key < RK; key++ {
				if s.Ack&(1<<key) == 0 && s.settledDurably(key) {
					n := s
					n.Ack |= 1 << key
					n.put(rAck, key, s.Ep)
					add(n, fmt.Sprintf("A acknowledges k%d", key), false)
				}
			}
		case WatermarkAck, WatermarkEarly:
			p := s.Ack
			for int(p) < RK && (s.settledDurably(int(p)) || (d.Policy == WatermarkEarly && s.A[p] != aGated && s.A[p] != aNone)) {
				p++
			}
			if p > s.Ack {
				n := s
				n.Ack = p
				n.put(rAck, int(p)-1, s.Ep)
				add(n, fmt.Sprintf("A acknowledges prefix %d", p), false)
			}
		}
		if s.Crashes < d.Crashes && int(s.Ep) < REp {
			n := s
			n.Ep++
			n.Crashes++
			for k := range n.Conn {
				n.Conn[k], n.QC[k] = cDead, cDead
				if n.Vol[k] {
					n.Vol[k] = false
					n.A[k] = aGated
				}
			}
			if d.Policy == WatermarkEarly {
				// The acknowledgement counter is recomputed from durable state.
				p := int8(0)
				for int(p) < RK && n.settledDurably(int(p)) {
					p++
				}
				n.Ack = p
			}
			if d.Policy == EpochFence || d.Policy == EpochFenceOff {
				// The new owner registers its epoch with B before sending; the
				// registration is one durable write at B.
				n.MinEp = n.Ep
			}
			add(n, "A crashes", true)
		}
		// Reclamation.
		for key := 0; key < RK; key++ {
			held := (s.Adm[key] > 0 || s.Fen[key] > 0) && !s.Gone[key]
			if !held {
				continue
			}
			inflight := false
			for e := int8(1); e <= REp; e++ {
				inflight = inflight || s.in(rSend, key, e)
			}
			acked := s.Acked&(1<<key) != 0
			ok := false
			switch d.Policy {
			case AckDelete:
				ok = acked
			case AnyTime:
				ok = true
			case Lifetime:
				ok = !inflight
			case LifetimeAck:
				ok = !inflight && acked
			}
			if ok {
				n := s
				n.Gone[key] = true
				add(n, fmt.Sprintf("B reclaims k%d", key), false)
			}
		}
		if d.Policy == WatermarkHigh || d.Policy == WatermarkHighUn {
			hi := int8(0)
			for k := 0; k < RK; k++ {
				if s.Adm[k] > 0 {
					hi = int8(k)
				}
			}
			if hi > s.WM {
				n := s
				n.WM = hi
				for k := int8(0); k < hi; k++ {
					n.Gone[k] = true
				}
				add(n, fmt.Sprintf("B advances watermark to %d", hi), false)
			}
		}
		// Network.
		for k := 0; k < rKinds; k++ {
			for key := 0; key < RK; key++ {
				for e := int8(1); e <= REp; e++ {
					if !s.in(k, key, e) {
						continue
					}
					if s.Drops < d.Drops {
						n := s
						n.Net[k][key][e-1]--
						n.Drops++
						add(n, fmt.Sprintf("drop %s k%d", rName[k], key), true)
					}
					if s.Dups < d.Dups && s.Net[k][key][e-1] < netCap {
						n := s
						n.Net[k][key][e-1]++
						n.Dups++
						add(n, fmt.Sprintf("duplicate %s k%d", rName[k], key), true)
					}
					n := s
					n.Net[k][key][e-1]--
					add(n, rdeliver(&n, d, k, key, e), false)
				}
			}
		}
		return out
	}
}

func rdeliver(s *RState, d RDesign, k, key int, e int8) string {
	name := fmt.Sprintf("deliver %s k%d", rName[k], key)
	held := (s.Adm[key] > 0 || s.Fen[key] > 0) && !s.Gone[key]
	switch k {
	case rSend:
		switch {
		case int8(key) < s.WM:
			s.put(rClosed, key, e)
			name += " (below watermark)"
		case s.closed(d, key, true):
			s.put(rRefused, key, e)
			name += " (epoch closed)"
		case held && s.Fen[key] > 0:
			s.put(rRefused, key, e)
		case held:
			s.put(rApplied, key, e)
		default:
			s.Adm[key], s.Fen[key], s.Gone[key] = 1, 0, false
			s.Ever[key]++
			s.put(rApplied, key, e)
			name += " (B admits)"
		}
	case rQuery:
		switch {
		case int8(key) < s.WM:
			s.put(rQClosed, key, e)
		case held && s.Adm[key] > 0:
			s.put(rQApplied, key, e)
		case held || s.closed(d, key, false):
			s.put(rQFenced, key, e)
		default:
			s.Fen[key], s.Adm[key], s.Gone[key] = 1, 0, false
			s.put(rQFenced, key, e)
			name += " (B fences)"
		}
	case rAck:
		switch d.Policy {
		case AckDelete, LifetimeAck:
			s.Acked |= 1 << key
		case WatermarkAck, WatermarkEarly:
			if w := int8(key) + 1; w > s.WM {
				for j := s.WM; j < w; j++ {
					s.Gone[j] = true
				}
				s.WM = w
			}
		}
	default:
		query := k >= rQApplied
		live := s.Conn[key] == cLive
		if query {
			live = s.QC[key] == cLive
		}
		if e != s.Ep || !live || s.A[key] != aGated {
			if query && e == s.Ep {
				s.QC[key] = cDead
			}
			return name + " (discarded)"
		}
		s.Conn[key], s.QC[key] = cDead, cDead
		vol := d.Policy == WatermarkEarly
		switch k {
		case rApplied, rQApplied:
			s.A[key], s.Vol[key] = aApplied, vol
		case rRefused, rQFenced:
			s.A[key], s.Vol[key] = aNotApplied, vol
		case rQClosed, rClosed:
			if d.Policy == WatermarkHighUn || d.Policy == WatermarkAck || d.Policy == WatermarkEarly {
				name += " (stays unknown)"
			} else {
				s.A[key], s.Vol[key] = aNotApplied, vol
				name += " (read as not applied)"
			}
		}
	}
	return name
}
