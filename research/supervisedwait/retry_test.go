// Package supervisedwait is the Phase 4G bounded model of retried supervisors
// and reciprocal waits (docs/foundational/phase4g). It is independent of the
// executor: it shares no code with internal/executor, author or runtime, and
// it checks a specification, not an implementation.
//
// retry_test.go asks which messages a worker should admit from a supervisor
// that is itself retried, and where the worker's reply should go.
// detect_test.go asks whether the store can decide that open runs can never
// progress.
package supervisedwait

import (
	"fmt"
	"strings"
	"testing"
)

// Question A. A supervisor P (generation 1, then 2 after its own supervisor
// retries it) sends a request to worker W and waits for the reply. W serves up
// to two requests: receive one, reply. P generation 1 may fail at any point;
// the outer supervisor retries it once. Each request carries the generation
// that sent it; each reply records which request it answers.

type req struct{ Src int8 } // the sending generation of P

type rep struct {
	Target  int8 // the P generation the reply is admitted to
	Answers int8 // the generation whose request it answers
}

type pState struct {
	Gen, PC int8 // PC: 0 send request, 1 await reply, 2 done
	Failed  bool
	Got     int8 // the generation whose request the consumed reply answered; 0 if none
}

type wState struct {
	Served  int8
	Holding int8 // a consumed request's source generation awaiting its reply; 0 if none
}

type rstate struct {
	P      pState
	W      wState
	WInbox []req
	PInbox []rep
	Retry  bool // the outer supervisor has retried P
}

func (s rstate) key() string {
	return fmt.Sprintf("%v|%v|%v|%v|%v", s.P, s.W, s.WInbox, s.PInbox, s.Retry)
}

func (s rstate) clone() rstate {
	n := s
	n.WInbox = append([]req(nil), s.WInbox...)
	n.PInbox = append([]rep(nil), s.PInbox...)
	return n
}

type rdesign struct {
	name string
	// admitReq: whether W admits a request from this P generation.
	admitReq func(src int8) bool
	// target: the P generation a reply to a request from src is sent to.
	target func(s rstate, src int8) int8
}

func gen1Only(src int8) bool { return src == 1 }
func anyGen(int8) bool       { return true }

func toCurrent(s rstate, _ int8) int8  { return s.P.Gen }
func toSource(_ rstate, src int8) int8 { return src }

var rdesigns = []rdesign{
	{"R1 admit generation 1 only (today's author rule)", gen1Only, toSource},
	{"R2 admit any generation; reply to the supervisor's current generation", anyGen, toCurrent},
	{"R3 selected: admit any generation of the declared supervisor; reply to the request's source generation", anyGen, toSource},
}

type rstep struct {
	next      rstate
	label     string
	violation string
}

func rsuccessors(s rstate, d rdesign) []rstep {
	var out []rstep
	p := s.P
	if !p.Failed && p.PC < 2 {
		switch p.PC {
		case 0:
			n := s.clone()
			if d.admitReq(p.Gen) {
				n.WInbox = append(n.WInbox, req{p.Gen})
			}
			// A refused send is a known refusal; the program moves on and waits.
			n.P.PC = 1
			out = append(out, rstep{n, fmt.Sprintf("P%d sends request (admitted=%v)", p.Gen, d.admitReq(p.Gen)), ""})
		case 1:
			for i, r := range s.PInbox {
				if r.Target != p.Gen {
					continue
				}
				n := s.clone()
				n.PInbox = append(n.PInbox[:i:i], n.PInbox[i+1:]...)
				n.P.PC, n.P.Got = 2, r.Answers
				v := ""
				if r.Answers != p.Gen {
					v = fmt.Sprintf("misattributed reply: P%d consumed the answer to P%d's request as its own", p.Gen, r.Answers)
				}
				out = append(out, rstep{n, fmt.Sprintf("P%d consumes reply to P%d", p.Gen, r.Answers), v})
			}
		}
		if p.Gen == 1 {
			n := s.clone()
			n.P.Failed = true
			out = append(out, rstep{n, "P1 fails", ""})
		}
	}
	if p.Failed && !s.Retry {
		n := s.clone()
		// A new generation: initial state. Replies admitted to generation 1
		// stay with generation 1.
		n.P = pState{Gen: 2}
		n.Retry = true
		out = append(out, rstep{n, "outer supervisor retries P", ""})
	}
	if s.W.Holding == 0 && s.W.Served < 2 && len(s.WInbox) > 0 {
		n := s.clone()
		n.W.Holding = n.WInbox[0].Src
		n.WInbox = n.WInbox[1:]
		out = append(out, rstep{n, fmt.Sprintf("W takes request from P%d", s.WInbox[0].Src), ""})
	}
	if s.W.Holding != 0 {
		n := s.clone()
		t := d.target(s, s.W.Holding)
		// Admission to a P generation that is no longer open is refused, as
		// for any closed target run; W sees a known refusal.
		admitted := t == s.P.Gen && !s.P.Failed && s.P.PC < 2
		if admitted {
			n.PInbox = append(n.PInbox, rep{t, s.W.Holding})
		}
		n.W.Holding = 0
		n.W.Served++
		out = append(out, rstep{n, fmt.Sprintf("W replies to P%d's request, sent to P%d (admitted=%v)", s.W.Holding, t, admitted), ""})
	}
	return out
}

func TestRetriedSupervisor(t *testing.T) {
	for _, d := range rdesigns {
		start := rstate{P: pState{Gen: 1}}
		type node struct {
			s     rstate
			trace []string
		}
		seen := map[string]bool{start.key(): true}
		queue := []node{{start, nil}}
		var violation, progress []string
		states := 0
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			states++
			if progress == nil && cur.s.P.Gen == 2 && cur.s.P.Got == 2 {
				progress = cur.trace
			}
			for _, st := range rsuccessors(cur.s, d) {
				tr := append(append([]string(nil), cur.trace...), st.label)
				if st.violation != "" {
					if violation == nil {
						violation = append(tr, "=> "+st.violation)
					}
					continue
				}
				if k := st.next.key(); !seen[k] {
					seen[k] = true
					queue = append(queue, node{st.next, tr})
				}
			}
		}
		t.Logf("%s: %d states", d.name, states)
		if violation != nil {
			t.Logf("  violation:\n    %s", strings.Join(violation, "\n    "))
		}
		if progress != nil {
			t.Logf("  retried supervisor answered:\n    %s", strings.Join(progress, "\n    "))
		}
		switch d.name[:2] {
		case "R1":
			if violation != nil || progress != nil {
				t.Errorf("R1: expected safe but never answering a retried supervisor")
			}
		case "R2":
			if violation == nil {
				t.Errorf("R2: expected a misattributed reply")
			}
		case "R3":
			if violation != nil || progress == nil {
				t.Errorf("R3: expected safe and answering a retried supervisor")
			}
		}
	}
}
