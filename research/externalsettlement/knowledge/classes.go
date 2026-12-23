package knowledge

// Class is one of the provider classes of the maintainer's list.
type Class struct {
	Name string
	P    Provider
}

// Classes are pure: each offers one thing, so that its own worth can be seen.
var Classes = []Class{
	{"1 nothing", Provider{}},
	{"2 read, not final", Provider{Lookup: true, Tentative: true}},
	{"3 read, may lag", Provider{Lookup: true, Lag: true}},
	{"4 receipts", Provider{Receipts: true}},
	{"5 final no, by itself", Provider{Lookup: true, Closes: true}},
	{"6 fence on request", Provider{Fence: true}},
	{"7 keys kept for ever", Provider{Keys: true}},
	{"8 keys kept for a time", Provider{Keys: true, Keep: 3}},
	{"9 people", Provider{People: true}},
}

// Environment is a named set of assumptions about time.
type Environment struct {
	Name string
	A    Assume
}

var Environments = []Environment{
	{"no time bound", Assume{}},
	{"known lifetime, true clock", Assume{Life: 1, Clock: true}},
}
