package durabletimers

import (
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// Example is a shortest path to a violation.
type Example struct {
	Program string
	Clock   string
	Path    []string
}

// PolicySummary aggregates one policy over the family.
type PolicySummary struct {
	Policy    string
	Scenarios int // program and clock mode pairs
	Violating int
	States    int
	Kinds     map[string]int // scenarios with at least one violation of the kind
	Examples  map[string]Example
	// Scenarios in which some path did each of these. Zero makes the policy
	// vacuous in that respect.
	Timeouts, Consumed, Withdrew, Refused int
	// EarlyInRealTime counts, per clock mode, the scenarios with a firing
	// before D of real time had passed, and MaxEarly the largest gap. This is
	// the clock's error, not a rule's, so it is not a violation.
	EarlyInRealTime map[string]int
	MaxEarly        int
	MaxRetained     int // the longest log replayed
	Replayed        int
	ReplayErrors    []string
	Forged          map[string]int
	ForgedAccepted  []string
}

// Report is the outcome of the family.
type Report struct {
	MaxLen   int
	Programs int
	Policies []PolicySummary
}

// Programs enumerates every well-formed program of one to n instructions that
// has at least one deadline. An Await or Retry needs an earlier Req, a Retry
// needs a timed wait on the latest intent since it was made, and there is one
// Req, because there is one external action.
func Programs(n int) []Program {
	alphabet := []Instr{{Op: Recv}, {Op: Recv, Timed: true}, {Op: Sleep, Timed: true}, {Op: Req}, {Op: Await}, {Op: Await, Timed: true}, {Op: Retry}}
	var out []Program
	var grow func(p Program, req, retryable, timed bool, calls int)
	grow = func(p Program, req, retryable, timed bool, calls int) {
		if timed {
			out = append(out, append(Program(nil), p...))
		}
		if len(p) == n {
			return
		}
		for _, in := range alphabet {
			r, y, c := req, retryable, calls
			switch in.Op {
			case Req:
				if req {
					continue
				}
				r, c = true, c+1
			case Await:
				if !req {
					continue
				}
				y = in.Timed
			case Retry:
				if !retryable || calls == maxCalls {
					continue
				}
				y, c = false, c+1
			default:
				// The timeout that Retry reads is the last wait's.
				y = false
			}
			grow(append(p[:len(p):len(p)], in), r, y, timed || in.Timed, c)
		}
	}
	grow(nil, false, false, false, 0)
	return out
}

// outcome is one explored scenario.
type outcome struct {
	states                                int
	paths                                 map[string][]move
	timeouts, consumed, withdrew, refused bool
	maxEarly                              int
	replayed, longest                     int
	replayErrors                          []string
	forged                                map[string]int
	forgedAccepted                        []string
}

type node struct {
	s      state
	parent int32
	by     move
}

// Explore searches breadth first, so the first path to a violation is a
// shortest one. When replay is set, the log of a path to every state at the
// end of time is replayed, and so is every forgery of it.
func Explore(p Program, pol Policy, clock Clock, replay bool) outcome {
	m := &machine{p: p, pol: pol, clock: clock}
	first := m.initial()
	nodes := []node{{s: first, parent: -1}}
	seen := map[state]bool{first: true}
	out := outcome{paths: map[string][]move{}, forged: map[string]int{}}
	pathTo := func(i int32) []move {
		var path []move
		for ; nodes[i].parent >= 0; i = nodes[i].parent {
			path = append(path, nodes[i].by)
		}
		for a, b := 0, len(path)-1; a < b; a, b = a+1, b-1 {
			path[a], path[b] = path[b], path[a]
		}
		return path
	}
	for i := 0; i < len(nodes); i++ {
		s := nodes[i].s
		for _, v := range m.standing(&s) {
			if _, ok := out.paths[v]; !ok {
				out.paths[v] = pathTo(int32(i))
			}
		}
		out.timeouts = out.timeouts || s.Timeouts
		out.consumed = out.consumed || s.Consumed
		out.withdrew = out.withdrew || s.Withdrew
		out.refused = out.refused || s.Refused
		if replay && s.Real == MaxReal {
			out.replay(m, pathTo(int32(i)))
		}
		for _, mv := range m.moves(&s) {
			n := s
			if mv.K == mFire && int(s.Real-s.ArmReal) < Duration {
				out.maxEarly = max(out.maxEarly, Duration-int(s.Real-s.ArmReal))
			}
			for _, v := range m.apply(&n, mv) {
				if _, ok := out.paths[v]; !ok {
					out.paths[v] = append(pathTo(int32(i)), mv)
				}
			}
			if !seen[n] {
				seen[n] = true
				nodes = append(nodes, node{n, int32(i), mv})
			}
		}
	}
	out.states = len(nodes)
	return out
}

// LogOf returns what the store would retain after path.
func LogOf(p Program, pol Policy, clock Clock, path []move) []Entry {
	var log []Entry
	m := &machine{p: p, pol: pol, clock: clock, log: &log}
	s := m.initial()
	for _, mv := range path {
		m.apply(&s, mv)
	}
	return log
}

func (o *outcome) replay(m *machine, path []move) {
	log := LogOf(m.p, m.pol, m.clock, path)
	o.replayed++
	o.longest = max(o.longest, len(log))
	check, forgeries := Replay, Forgeries
	if m.pol.Stage1 {
		check, forgeries = ReplayStage1, stage1Forgeries
	}
	if err := check(m.p, log); err != nil && len(o.replayErrors) < 3 {
		o.replayErrors = append(o.replayErrors, fmt.Sprintf("%v %v: %v", m.p, path, err))
	}
	for _, f := range forgeries(log) {
		o.forged[f.Name]++
		if check(m.p, f.Log) == nil && len(o.forgedAccepted) < 3 {
			o.forgedAccepted = append(o.forgedAccepted, fmt.Sprintf("%s: %v %v", f.Name, m.p, path))
		}
	}
}

// RunFamily explores every program up to maxLen under every policy and clock
// mode, and replays the full rule set's logs.
func RunFamily(maxLen int, policies []Policy) Report {
	return runPrograms(Programs(maxLen), maxLen, policies)
}

func runPrograms(programs []Program, maxLen int, policies []Policy) Report {
	rep := Report{MaxLen: maxLen, Programs: len(programs)}
	type job struct {
		pol, prog int
		clock     Clock
	}
	type done struct {
		job
		out outcome
	}
	for _, pol := range policies {
		rep.Policies = append(rep.Policies, PolicySummary{Policy: pol.Name, Kinds: map[string]int{}, Examples: map[string]Example{}, EarlyInRealTime: map[string]int{}, Forged: map[string]int{}})
	}
	jobs, results := make(chan job), make(chan done)
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				pol := policies[j.pol]
				full := pol == Policy{Name: pol.Name, Stage1: pol.Stage1}
				results <- done{j, Explore(programs[j.prog], pol, j.clock, full)}
			}
		}()
	}
	go func() {
		for pol := range policies {
			for prog := range programs {
				for c := Steady; c <= Glitch; c++ {
					jobs <- job{pol, prog, c}
				}
			}
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()
	for d := range results {
		s := &rep.Policies[d.pol]
		s.Scenarios++
		s.States += d.out.states
		if len(d.out.paths) > 0 {
			s.Violating++
		}
		for kind, path := range d.out.paths {
			s.Kinds[kind]++
			ex := Example{Program: programs[d.prog].String(), Clock: d.clock.String()}
			for _, mv := range path {
				ex.Path = append(ex.Path, mv.String())
			}
			if old, ok := s.Examples[kind]; !ok || smaller(ex, old) {
				s.Examples[kind] = ex
			}
		}
		for _, c := range []struct {
			hit bool
			n   *int
		}{{d.out.timeouts, &s.Timeouts}, {d.out.consumed, &s.Consumed}, {d.out.withdrew, &s.Withdrew}, {d.out.refused, &s.Refused}} {
			if c.hit {
				*c.n++
			}
		}
		if d.out.maxEarly > 0 {
			s.EarlyInRealTime[d.clock.String()]++
			s.MaxEarly = max(s.MaxEarly, d.out.maxEarly)
		}
		s.Replayed += d.out.replayed
		s.MaxRetained = max(s.MaxRetained, d.out.longest)
		s.ReplayErrors = append(s.ReplayErrors, d.out.replayErrors...)
		s.ForgedAccepted = append(s.ForgedAccepted, d.out.forgedAccepted...)
		for k, n := range d.out.forged {
			s.Forged[k] += n
		}
	}
	for i := range rep.Policies {
		sort.Strings(rep.Policies[i].ReplayErrors)
		sort.Strings(rep.Policies[i].ForgedAccepted)
	}
	return rep
}

// smaller prefers a steady clock, then a shorter path, then a shorter program,
// then text, so that the report does not depend on scheduling.
func smaller(a, b Example) bool {
	if steady := Steady.String(); (a.Clock == steady) != (b.Clock == steady) {
		return a.Clock == steady
	}
	if len(a.Path) != len(b.Path) {
		return len(a.Path) < len(b.Path)
	}
	if len(a.Program) != len(b.Program) {
		return len(a.Program) < len(b.Program)
	}
	return a.Program+a.Clock+strings.Join(a.Path, ",") < b.Program+b.Clock+strings.Join(b.Path, ",")
}

// Text renders the report.
func (r Report) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d programs of up to %d instructions\n", r.Programs, r.MaxLen)
	for _, p := range r.Policies {
		fmt.Fprintf(&b, "%-22s violating %d of %d, %d states; timeouts %d consumed %d withdrew %d refused %d; early in real time %v (max %d)\n",
			p.Policy, p.Violating, p.Scenarios, p.States, p.Timeouts, p.Consumed, p.Withdrew, p.Refused, p.EarlyInRealTime, p.MaxEarly)
		kinds := make([]string, 0, len(p.Kinds))
		for k := range p.Kinds {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		for _, k := range kinds {
			ex := p.Examples[k]
			fmt.Fprintf(&b, "    %-28s %5d  %s %s: %s\n", k, p.Kinds[k], ex.Program, ex.Clock, strings.Join(ex.Path, ", "))
		}
		if p.Replayed > 0 {
			fmt.Fprintf(&b, "    replayed %d logs (longest %d), %d errors; forged %v, %d accepted\n", p.Replayed, p.MaxRetained, len(p.ReplayErrors), p.Forged, len(p.ForgedAccepted))
			for _, e := range append(append([]string(nil), p.ReplayErrors...), p.ForgedAccepted...) {
				fmt.Fprintln(&b, "      !", e)
			}
		}
	}
	return b.String()
}
