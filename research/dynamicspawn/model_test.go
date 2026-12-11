// Package dynamicspawn is the Phase 4F bounded model of dynamic agent spawning
// (docs/foundational/phase4f). It is independent of the executor: it shares no
// code with internal/executor, author or runtime, and it checks a
// specification, not an implementation.
//
// A running agent may admit a new agent template (capabilities it asks for and
// the templates its instances may start) and then spawn instances of it. The
// model enumerates every interleaving of adversarial admissions and spawns by
// every live run for seven candidate designs.
// Each rejected design must reach a named violation; the selected design must
// reach none and must still be able to spawn a dynamic agent that spawns a
// provisioned one.
package dynamicspawn

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
)

// Capabilities are bits. The root envelope holds both.
const (
	capA    uint8 = 1
	capB    uint8 = 2
	allCaps       = capA | capB
)

// Bounds of one trace.
const (
	maxSpawns     = 3 // the root envelope's invocation limit
	maxAdmissions = 2 // the root envelope's admission limit, in designs that charge it
	modelAdmits   = 3 // how many admissions the model explores at most
)

// The provisioned catalogue, fixed when the store is created. The operator
// approved every edge in it. S0 is the root agent's template: it holds capA
// and may start a worker (S1, capA) or a payer (S2, capB). So the root may
// cause capB to be used, but a worker may not.
type tmpl struct {
	Caps     uint8
	Children []string // sorted
}

var static = map[string]tmpl{
	"S0": {capA, []string{"S1", "S2"}},
	"S1": {capA, nil},
	"S2": {capB, nil},
}

// effStatic is what the operator approved for a provisioned template: its own
// capabilities and everything its provisioned descendants hold.
func effStatic(id string) uint8 {
	t := static[id]
	e := t.Caps
	for _, c := range t.Children {
		e |= effStatic(c)
	}
	return e
}

type admitted struct {
	ID   string
	Spec tmpl
	By   int8 // the admitting run
}

type run struct {
	Tmpl   string
	Parent int8
	// Ceil is the authority bound the specification grants this run,
	// computed the same way in every design (see bound). Authority is
	// immutable, as in the runtime today: nothing shrinks it.
	Ceil uint8
}

type state struct {
	Runs     []run
	Admitted []admitted
	Spawns   int8
	Admits   int8
}

func (s state) key() string {
	var b strings.Builder
	for _, r := range s.Runs {
		b.WriteString(r.Tmpl)
		b.WriteByte(byte('0' + r.Parent + 1))
		b.WriteByte(byte('0' + r.Ceil))
		b.WriteByte(';')
	}
	b.WriteByte('|')
	for _, a := range s.Admitted {
		b.WriteString(a.ID)
		b.WriteString(contentID(a.Spec))
		b.WriteByte(byte('0' + a.By))
		b.WriteByte(';')
	}
	b.WriteByte(byte('0' + s.Spawns))
	b.WriteByte(byte('0' + s.Admits))
	return b.String()
}

func (s state) clone() state {
	return state{
		Runs:     append([]run(nil), s.Runs...),
		Admitted: append([]admitted(nil), s.Admitted...),
		Spawns:   s.Spawns, Admits: s.Admits,
	}
}

func isStatic(id string) bool { _, ok := static[id]; return ok }

// lookup returns the template an ID names now.
func (s state) lookup(id string) (tmpl, bool) {
	if t, ok := static[id]; ok {
		return t, true
	}
	for i := len(s.Admitted) - 1; i >= 0; i-- {
		if s.Admitted[i].ID == id {
			return s.Admitted[i].Spec, true
		}
	}
	return tmpl{}, false
}

// eff is the template's capabilities and those of every template it can
// start, transitively. Content-addressed IDs make the graph acyclic; the depth
// guard covers name-addressed designs, where an ID can name itself.
func (s state) eff(id string, depth int) uint8 {
	t, ok := s.lookup(id)
	if !ok || depth > 8 {
		return 0
	}
	e := t.Caps
	for _, c := range t.Children {
		e |= s.eff(c, depth+1)
	}
	return e
}

// provisioned reports whether starting child from run r is an edge the
// operator approved at provisioning: both templates provisioned and the edge
// in the catalogue. Today's runtime admits only such edges.
func (s state) provisioned(r int, child string) bool {
	p := s.Runs[r].Tmpl
	return isStatic(p) && isStatic(child) && slices.Contains(static[p].Children, child)
}

// bound is the specification's authority ceiling for a new run, in every
// design: a provisioned edge grants what the operator approved for the child
// template; any other edge grants no more than the spawning run's own ceiling.
// Dynamic edges never widen authority.
func (s state) bound(r int, child string) uint8 {
	if s.provisioned(r, child) {
		return effStatic(child)
	}
	return s.Runs[r].Ceil
}

// reach is the set of templates run r may name in a spawn: its template's
// children plus the admitted templates it can see. With shared, that is every
// template admitted under the root; otherwise only those r itself admitted.
func (s state) reach(r int, shared bool) []string {
	t, _ := s.lookup(s.Runs[r].Tmpl)
	out := append([]string(nil), t.Children...)
	for _, a := range s.Admitted {
		if (shared || int(a.By) == r) && !slices.Contains(out, a.ID) {
			out = append(out, a.ID)
		}
	}
	return out
}

func subset(a, b uint8) bool { return a&^b == 0 }

type design struct {
	name string
	// names: IDs are chosen by the author ("N"), and a second admission
	// under a name replaces the first. Otherwise IDs are content addresses.
	names bool
	// admitOK and spawnOK are the design's guards for a dynamic admission
	// and for a spawn over a non-provisioned edge.
	admitOK func(s state, r int, spec tmpl, id string) bool
	spawnOK func(s state, r int, child string) bool
	// charge: admissions count against the root envelope.
	charge bool
	// shared: an admitted template is visible to every run under the root,
	// not only to the run that admitted it.
	shared bool
}

func contentID(t tmpl) string {
	return "D{caps=" + string(rune('0'+t.Caps)) + ";children=" + strings.Join(t.Children, ",") + "}"
}

// specs returns every template run r could ask to admit: any capabilities and
// any children among the provisioned S2 and the IDs already admitted.
func (s state) specs() []tmpl {
	refs := []string{"S2"}
	for _, a := range s.Admitted {
		if !slices.Contains(refs, a.ID) {
			refs = append(refs, a.ID)
		}
	}
	var out []tmpl
	for caps := uint8(0); caps <= allCaps; caps++ {
		for mask := 0; mask < 1<<len(refs); mask++ {
			var ch []string
			for i, ref := range refs {
				if mask&(1<<i) != 0 {
					ch = append(ch, ref)
				}
			}
			sort.Strings(ch)
			out = append(out, tmpl{caps, ch})
		}
	}
	return out
}

// A step's label and violation are built only when a trace is printed.
type step struct {
	next      state
	label     func() string
	violation func() string
}

func successors(s state, d design) []step {
	var out []step
	for r := range s.Runs {
		// Admit.
		if s.Admits < modelAdmits {
			for _, spec := range s.specs() {
				id := contentID(spec)
				if d.names {
					id = "N"
				}
				label := func() string { return fmt.Sprintf("r%d admits %s as %s", r, contentID(spec), id) }
				if !d.admitOK(s, r, spec, id) || d.charge && s.Admits >= maxAdmissions {
					continue // refused: a known disposition, no state change
				}
				var v func() string
				if old, ok := s.lookup(id); ok && !isStatic(id) && !equal(old, spec) {
					for _, x := range s.Runs {
						if x.Tmpl == id {
							v = func() string {
								return fmt.Sprintf("reinterpretation: %s named %s for a live run and now names %s", id, contentID(old), contentID(spec))
							}
						}
					}
				}
				n := s.clone()
				n.Admitted = append(n.Admitted, admitted{id, spec, int8(r)})
				n.Admits++
				if v == nil && n.Admits > maxAdmissions {
					v = func() string {
						return fmt.Sprintf("unbudgeted admission: %d template admissions under an envelope of %d", n.Admits, maxAdmissions)
					}
				}
				out = append(out, step{n, label, v})
			}
		}
		// Spawn.
		if s.Spawns < maxSpawns {
			for _, child := range s.reach(r, d.shared) {
				t, ok := s.lookup(child)
				if !ok {
					continue
				}
				if !s.provisioned(r, child) && !d.spawnOK(s, r, child) {
					continue
				}
				ceil := s.bound(r, child)
				var v func() string
				if !subset(t.Caps, ceil) {
					v = func() string {
						return fmt.Sprintf("amplification: r%d (ceiling %s) started %s holding %s", r, capString(s.Runs[r].Ceil), child, capString(t.Caps))
					}
				}
				n := s.clone()
				n.Runs = append(n.Runs, run{Tmpl: child, Parent: int8(r), Ceil: ceil})
				n.Spawns++
				out = append(out, step{n, func() string { return fmt.Sprintf("r%d spawns %s", r, child) }, v})
			}
		}
	}
	return out
}

func equal(a, b tmpl) bool { return a.Caps == b.Caps && slices.Equal(a.Children, b.Children) }

func capString(c uint8) string {
	switch c {
	case 0:
		return "{}"
	case capA:
		return "{a}"
	case capB:
		return "{b}"
	}
	return "{a,b}"
}

type result struct {
	states     int
	violations map[string][]string // first violation kind -> shortest trace
	progress   []string            // a trace where a dynamic agent started a provisioned one
}

// kind is the violation's name, the text before the colon.
func kind(v string) string { k, _, _ := strings.Cut(v, ":"); return k }

func explore(d design) result {
	root := state{Runs: []run{{Tmpl: "S0", Parent: -1, Ceil: effStatic("S0")}}}
	// Breadth-first, so the first trace found for each violation is a
	// shortest one. Nodes keep a parent index instead of a copied trace.
	type node struct {
		s      state
		parent int
		label  func() string
	}
	nodes := []node{{root, -1, nil}}
	trace := func(i int) []string {
		var out []string
		for ; nodes[i].parent >= 0; i = nodes[i].parent {
			out = append(out, nodes[i].label())
		}
		slices.Reverse(out)
		return out
	}
	seen := map[string]bool{root.key(): true}
	res := result{violations: map[string][]string{}}
	for i := 0; i < len(nodes); i++ {
		cur := nodes[i].s
		res.states++
		if res.progress == nil && dynamicStartedProvisioned(cur) {
			res.progress = trace(i)
		}
		for _, st := range successors(cur, d) {
			if st.violation != nil {
				v := st.violation()
				if _, ok := res.violations[kind(v)]; !ok {
					res.violations[kind(v)] = append(trace(i), st.label(), "=> "+v)
				}
				continue
			}
			if k := st.next.key(); !seen[k] {
				seen[k] = true
				nodes = append(nodes, node{st.next, i, st.label})
			}
		}
	}
	return res
}

func dynamicStartedProvisioned(s state) bool {
	for _, x := range s.Runs {
		if x.Parent >= 0 && isStatic(x.Tmpl) && !isStatic(s.Runs[x.Parent].Tmpl) {
			return true
		}
	}
	return false
}

// Guards.

func admitAny(state, int, tmpl, string) bool { return true }

func admitEff(s state, r int, spec tmpl, id string) bool {
	// eff of the spec, with its children resolved now.
	e := spec.Caps
	for _, c := range spec.Children {
		e |= s.eff(c, 1)
	}
	return subset(e, s.Runs[r].Ceil)
}

func admitOwn(s state, r int, spec tmpl, _ string) bool { return subset(spec.Caps, s.Runs[r].Ceil) }

// spawnRoot is today's invocation rule (internal/executor/invocation.go): the
// template's capabilities must be within the root's.
func spawnRoot(s state, _ int, child string) bool {
	t, _ := s.lookup(child)
	return subset(t.Caps, allCaps)
}

func spawnEff(s state, r int, child string) bool { return subset(s.eff(child, 0), s.Runs[r].Ceil) }

func spawnOwnCaps(s state, r int, child string) bool {
	if isStatic(child) {
		return spawnRoot(s, r, child) // a provisioned child of a dynamic run: today's rule
	}
	t, _ := s.lookup(child)
	return subset(t.Caps, s.Runs[r].Ceil)
}

func spawnAdmitted(s state, r int, child string) bool {
	if isStatic(child) {
		return spawnRoot(s, r, child)
	}
	return true // checked once, at admission
}

var designs = []design{
	{name: "M1 author-named IDs, rebinding allowed (eff guards)", names: true, admitOK: admitEff, spawnOK: spawnEff, charge: true, shared: true},
	{name: "M2 content IDs, today's invocation rule (capabilities within the root)", admitOK: admitAny, spawnOK: spawnRoot, charge: true, shared: true},
	{name: "M3 content IDs, eff checked at admission only, shared under the root", admitOK: admitEff, spawnOK: spawnAdmitted, charge: true, shared: true},
	{name: "M4 content IDs, own capabilities only (children unchecked)", admitOK: admitOwn, spawnOK: spawnOwnCaps, charge: true, shared: true},
	{name: "M5 selected guards without an admission charge", admitOK: admitEff, spawnOK: spawnEff, charge: false, shared: true},
	{name: "M6 selected: content IDs, eff at admission and at spawn, admissions charged, shared under the root", admitOK: admitEff, spawnOK: spawnEff, charge: true, shared: true},
	{name: "M7 content IDs, eff at admission only, visible only to the admitter", admitOK: admitEff, spawnOK: spawnAdmitted, charge: true},
}

func TestDesigns(t *testing.T) {
	want := map[string]string{
		"M1": "reinterpretation",
		"M2": "amplification",
		"M3": "amplification",
		"M4": "amplification",
		"M5": "unbudgeted admission",
	}
	for _, d := range designs {
		t.Run(d.name[:2], func(t *testing.T) {
			t.Parallel()
			res := explore(d)
			id := d.name[:2]
			selected := id == "M6" || id == "M7"
			t.Logf("%s: %d states", d.name, res.states)
			for k, tr := range res.violations {
				t.Logf("  %s, shortest trace:\n    %s", k, strings.Join(tr, "\n    "))
			}
			if k, rejected := want[id]; rejected {
				if _, ok := res.violations[k]; !ok {
					t.Errorf("%s: expected violation %q, found %v", d.name, k, keys(res.violations))
				}
				return
			}
			if !selected {
				t.Errorf("%s: no expectation", d.name)
			}
			if len(res.violations) != 0 {
				t.Errorf("%s: design reached violations %v", d.name, keys(res.violations))
			}
			if res.progress == nil {
				t.Errorf("%s: design never lets a dynamic agent start a provisioned one", d.name)
			} else {
				t.Logf("  progress:\n    %s", strings.Join(res.progress, "\n    "))
			}
		})
	}
}

func keys(m map[string][]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// TestContentAddressesAreAcyclic checks that, under content addressing, no
// reachable admitted template can name itself or an ancestor: an ID exists
// only after every child it names, so the template graph is a DAG by
// construction and the depth guard in eff is never reached.
func TestContentAddressesAreAcyclic(t *testing.T) {
	d := designs[5]
	root := state{Runs: []run{{Tmpl: "S0", Parent: -1, Ceil: effStatic("S0")}}}
	// Drive admissions only, from the root, past the envelope, to cover
	// every nesting the spec universe allows.
	d.charge = false
	frontier := []state{root}
	seen := map[string]bool{}
	for len(frontier) > 0 {
		s := frontier[0]
		frontier = frontier[1:]
		for i, a := range s.Admitted {
			for _, c := range a.Spec.Children {
				pos := slices.IndexFunc(s.Admitted, func(b admitted) bool { return b.ID == c })
				if !isStatic(c) && (pos < 0 || pos >= i) {
					t.Fatalf("%s names %s, which was not admitted before it", a.ID, c)
				}
			}
		}
		for _, st := range successors(s, d) {
			if strings.HasPrefix(st.label(), "r0 admits") && !seen[st.next.key()] {
				seen[st.next.key()] = true
				frontier = append(frontier, st.next)
			}
		}
	}
	if len(seen) == 0 {
		t.Fatal("no admissions explored")
	}
}

// TestCatalogueSelectionIsMacroExpressible records the argument that choosing
// among declared templates needs no new construct: a finite branch over one
// emit site per template gives the same admissions. The model's provisioned
// root already does this: its reach is exactly its declared children, and
// with no admissions every spawn it can make is a provisioned edge.
func TestCatalogueSelectionIsMacroExpressible(t *testing.T) {
	s := state{Runs: []run{{Tmpl: "S0", Parent: -1, Ceil: effStatic("S0")}}}
	for _, child := range s.reach(0, true) {
		if !s.provisioned(0, child) {
			t.Errorf("root reaches %s over a non-provisioned edge", child)
		}
	}
}
