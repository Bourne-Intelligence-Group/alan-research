// Package settlement holds the Phase 4J bounded models of durable cross-store
// settlement (docs/foundational/phase4j). Like research/peerfence it is
// independent of the executor: it imports nothing from internal/executor,
// author, runtime or the other research packages, and it checks
// specifications, not an implementation.
//
// The engine below is a breadth-first explorer over a comparable state type.
// Each model supplies a successor function that labels every transition,
// marks adversarial transitions as faults, and names a violation when a
// transition breaks a safety property. Liveness is checked on the fault-free
// subgraph: a state is stuck when no fault-free path leads to a terminal
// state.
package settlement

import "strings"

// Step is one labelled transition.
type Step[S comparable] struct {
	Next  S
	Label string
	// Fault marks an adversarial transition. Faults are explored for safety
	// but excluded from the liveness subgraph ("once faults stop").
	Fault     bool
	Violation string
}

// Result summarizes one exploration.
type Result[S comparable] struct {
	States    int
	Violation string   // first violation found in breadth-first order
	Trace     []string // shortest trace to it
	// Stuck counts reachable states from which no fault-free path reaches a
	// terminal state. StuckTrace is a shortest trace to one of them.
	Stuck      int
	StuckTrace []string
	// Radius is the largest, over reachable states that can still settle, of
	// the shortest fault-free distance to a terminal state.
	Radius int
	// Labels holds every transition label explored.
	Labels map[string]bool
	// All holds every reachable state, in breadth-first order, for epistemic
	// queries.
	All      []S
	Terminal []bool
	Live     []bool
	parent   []int
	label    []string
}

// TraceTo returns the shortest trace to the reachable state at index i.
func (r *Result[S]) TraceTo(i int) []string {
	var t []string
	for ; i > 0; i = r.parent[i] {
		t = append(t, r.label[i])
	}
	for a, b := 0, len(t)-1; a < b; a, b = a+1, b-1 {
		t[a], t[b] = t[b], t[a]
	}
	return t
}

// Reached reports whether some explored label contains sub.
func (r *Result[S]) Reached(sub string) bool {
	for l := range r.Labels {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

// Explore enumerates every state reachable from init, stopping at the first
// safety violation. limit bounds the state count; exceeding it panics, so a
// bound that silently truncates the search cannot pass for a result.
func Explore[S comparable](init S, succ func(S) []Step[S], terminal func(S) bool, limit int) *Result[S] {
	r := &Result[S]{Labels: map[string]bool{}}
	index := map[S]int{init: 0}
	r.All = []S{init}
	r.parent = []int{-1}
	r.label = []string{""}
	var good [][]int32
	good = append(good, nil)
	for i := 0; i < len(r.All); i++ {
		for _, st := range succ(r.All[i]) {
			r.Labels[st.Label] = true
			j, seen := index[st.Next]
			if !seen {
				if len(r.All) >= limit {
					panic("settlement: state limit exceeded")
				}
				j = len(r.All)
				index[st.Next] = j
				r.All = append(r.All, st.Next)
				r.parent = append(r.parent, i)
				r.label = append(r.label, st.Label)
				good = append(good, nil)
			}
			if st.Violation != "" && r.Violation == "" {
				r.Violation = st.Violation
				r.Trace = append(r.TraceTo(i), st.Label)
			}
			if r.Violation != "" {
				// Breadth-first order makes this the shortest counterexample.
				// Liveness is not computed for a design that is already unsafe.
				r.States = len(r.All)
				r.Terminal = make([]bool, r.States)
				r.Live = make([]bool, r.States)
				for x, st := range r.All {
					r.Terminal[x] = terminal(st)
					r.Live[x] = true // not computed
				}
				return r
			}
			if !st.Fault {
				good[i] = append(good[i], int32(j))
			}
		}
	}
	n := len(r.All)
	r.States = n
	r.Terminal = make([]bool, n)
	for i, s := range r.All {
		r.Terminal[i] = terminal(s)
	}
	// Backward breadth-first search from terminal states over fault-free
	// edges gives each state's shortest distance to settlement.
	rev := make([][]int32, n)
	for i, js := range good {
		for _, j := range js {
			rev[j] = append(rev[j], int32(i))
		}
	}
	dist := make([]int, n)
	for i := range dist {
		dist[i] = -1
	}
	var queue []int32
	for i := 0; i < n; i++ {
		if r.Terminal[i] {
			dist[i] = 0
			queue = append(queue, int32(i))
		}
	}
	for q := 0; q < len(queue); q++ {
		j := queue[q]
		for _, i := range rev[j] {
			if dist[i] < 0 {
				dist[i] = dist[j] + 1
				queue = append(queue, i)
			}
		}
	}
	r.Live = make([]bool, n)
	for i := 0; i < n; i++ {
		r.Live[i] = dist[i] >= 0
		if !r.Live[i] {
			if r.Stuck == 0 {
				r.StuckTrace = r.TraceTo(i)
			}
			r.Stuck++
		} else if dist[i] > r.Radius {
			r.Radius = dist[i]
		}
	}
	return r
}
