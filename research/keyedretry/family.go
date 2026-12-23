package keyedretry

// Policies is the full rule set, the two baselines and each rule dropped.
func Policies() []Policy {
	return []Policy{
		{Name: "full"},
		{Name: "never resend (today)", NoResend: true},
		{Name: "K1 unrecorded resend", Unrecorded: true},
		{Name: "K2 fresh key", FreshKey: true},
		{Name: "K3 changed bytes", ChangedBytes: true},
		{Name: "K4 no window (H0a)", NoWindow: true},
		{Name: "K4 window from latest send (H0b)", Sliding: true},
		{Name: "K4 lifetime ignored", IgnoreLifetime: true},
		{Name: "K4 one tick late", OneTickLate: true},
		{Name: "K5 any refusal settles", AnyRefusal: true},
		{Name: "K6 stored error settles", ErrorSettles: true},
		{Name: "K5+K6 (H0c)", AnyRefusal: true, ErrorSettles: true},
		{Name: "K7 resend after release", SendAfterEnd: true},
		{Name: "K7 resend after settlement", SendSettled: true},
		{Name: "K8 release by first send", FirstEpoch: true},
		{Name: "K9 other scope", OtherScope: true},
	}
}

// Worlds is each assumption dropped under the full rule set.
func Worlds() []World {
	return []World{
		{Name: "A1 key and effect not atomic", NotAtomic: true},
		{Name: "A2 key forgotten early", EarlyPurge: true},
		{Name: "A3 no bound on lateness", Unbounded: true},
		{Name: "A4 clock steps", BadClock: true},
		{Name: "A5 stored answer untrue", Untruthful: true},
		{Name: "A6 concurrent request executes", Overlap: true},
		{Name: "A7 a send arrives twice", Repeats: true},
	}
}

// Grid is the set of bounds each row is explored under. Max leaves room for a
// key to be forgotten and for a late send to arrive after that. The smoke grid
// is enough for every counterexample.
func Grid(smoke bool) []Bounds {
	windows := [][2]int8{{2, 0}, {3, 1}, {4, 1}, {4, 2}}
	if smoke {
		windows = windows[1:2]
	}
	var out []Bounds
	for _, wl := range windows {
		out = append(out, Bounds{W: wl[0], L: wl[1], Max: wl[0] + wl[1] + 2, Jump: 2})
	}
	return out
}

// Row sums one policy and world over the grid.
type Row struct {
	Policy   string            `json:"policy"`
	World    string            `json:"world,omitempty"`
	Failing  int               `json:"bounds_with_a_violation"`
	Shortest map[string]string `json:"shortest,omitempty"`
	Runs     []Report          `json:"runs"`
}

// Rows explores a policy and world over the grid.
func Rows(p Policy, w World, grid []Bounds) Row {
	row := Row{Policy: p.Name, World: w.Name, Shortest: map[string]string{}}
	for _, b := range grid {
		r := Explore(p, w, b)
		if r.Violating() > 0 {
			row.Failing++
		}
		for kind, path := range r.Shortest {
			if old, ok := row.Shortest[kind]; !ok || len(path) < len(old) {
				row.Shortest[kind] = path
			}
		}
		r.Shortest = nil
		row.Runs = append(row.Runs, r)
	}
	return row
}
