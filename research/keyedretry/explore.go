package keyedretry

import (
	"fmt"
	"strings"
)

// Report is one exploration.
type Report struct {
	Policy string `json:"policy"`
	World  string `json:"world"`
	W      int8   `json:"w"`
	L      int8   `json:"l"`
	States int    `json:"states"`
	// Kinds counts the violating transitions of each kind and Shortest is a
	// shortest path to one. A violating state is not explored further.
	Kinds    map[string]int    `json:"violations,omitempty"`
	Shortest map[string]string `json:"shortest,omitempty"`
	// LogAccepted counts the violating states whose log the check accepts:
	// violations that the log cannot show.
	LogAccepted map[string]int `json:"log_accepted,omitempty"`
	// What the runs did, so that zero violations can be seen not to be vacuous.
	Resent           int `json:"resent"`
	AppliedByResend  int `json:"applied_settled_by_resend"`
	FailedByResend   int `json:"failed_settled_by_resend"`
	FailedByRefusal  int `json:"failed_settled_by_refusal"`
	ReleasedResent   int `json:"released_after_resend"`
	CannotSettle     int `json:"states_that_cannot_settle"`
	LostButSettles   int `json:"answer_lost_and_can_settle"`
	LostCannotSettle int `json:"answer_lost_and_cannot_settle"`
}

// Violating is the number of violating transitions.
func (r Report) Violating() (n int) {
	for _, c := range r.Kinds {
		n += c
	}
	return n
}

// Explore visits every state reachable under the policy, world and bounds.
func Explore(p Policy, w World, b Bounds) Report {
	r, _ := explore(p, w, b)
	return r
}

func explore(p Policy, w World, b Bounds) (Report, []state) {
	m := machine{p, w, b}
	r := Report{Policy: p.Name, World: w.Name, W: b.W, L: b.L, Kinds: map[string]int{}, Shortest: map[string]string{}, LogAccepted: map[string]int{}}
	type visit struct {
		parent int
		name   string
	}
	var (
		order  []state
		visits []visit
		into   [][]int
	)
	index := map[state]int{}
	push := func(s state, parent int, name string) {
		at, ok := index[s]
		if !ok {
			at = len(order)
			index[s] = at
			order = append(order, s)
			visits = append(visits, visit{parent, name})
			into = append(into, nil)
		}
		if parent >= 0 {
			into[at] = append(into[at], parent)
		}
	}
	path := func(at int, last string) string {
		names := []string{last}
		for ; at >= 0; at = visits[at].parent {
			if visits[at].name != "" {
				names = append(names, visits[at].name)
			}
		}
		for i, j := 0, len(names)-1; i < j; i, j = i+1, j-1 {
			names[i], names[j] = names[j], names[i]
		}
		return strings.Join(names, " > ")
	}
	for _, s := range m.initial() {
		name := ""
		if s.offset != 0 {
			name = "clock starts wrong"
		}
		push(s, -1, name)
	}
	for at := 0; at < len(order); at++ {
		for _, next := range m.steps(order[at]) {
			if next.bad == "" {
				push(next.to, at, next.name)
				continue
			}
			r.Kinds[next.bad]++
			if _, ok := r.Shortest[next.bad]; !ok {
				r.Shortest[next.bad] = path(at, next.name)
			}
			if Check(m.log(&next.to)) == nil {
				r.LogAccepted[next.bad]++
			}
		}
	}
	r.States = len(order)

	// Which states can still reach a settlement.
	can := make([]bool, len(order))
	var work []int
	for at, s := range order {
		if s.result != NoAnswer {
			can[at] = true
			work = append(work, at)
		}
	}
	for len(work) > 0 {
		at := work[len(work)-1]
		work = work[:len(work)-1]
		for _, from := range into[at] {
			if !can[from] {
				can[from] = true
				work = append(work, from)
			}
		}
	}
	for at, s := range order {
		if s.n > 1 {
			r.Resent++
			if s.released {
				r.ReleasedResent++
			}
		}
		if s.result != NoAnswer && s.resultFrom > 0 {
			if s.result == Applied {
				r.AppliedByResend++
			} else {
				r.FailedByResend++
			}
		}
		if s.resultClass == Refused {
			r.FailedByRefusal++
		}
		if s.result == NoAnswer && !s.released && !can[at] {
			r.CannotSettle++
		}
		// The case the phase is about: applied, and the owner that would have
		// heard the answer is gone.
		if s.n == 1 && s.result == NoAnswer && !s.released && s.keys[0].answer == Applied && s.epoch > 1 && s.up {
			if can[at] {
				r.LostButSettles++
			} else {
				r.LostCannotSettle++
			}
		}
	}
	return r, order
}

// Logs is every distinct log in the reachable states of the policy.
func Logs(p Policy, b Bounds) [][]Entry {
	m := machine{Policy: p, Bounds: b}
	_, order := explore(p, World{}, b)
	seen := map[string]bool{}
	var out [][]Entry
	for _, s := range order {
		log := m.log(&s)
		if key := fmt.Sprint(log); !seen[key] {
			seen[key] = true
			out = append(out, log)
		}
	}
	return out
}
