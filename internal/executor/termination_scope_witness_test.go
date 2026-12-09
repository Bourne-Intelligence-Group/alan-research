package executor

import (
	"strings"
	"testing"
)

// TestStrongTerminationNeedsCollectionSemantics retains the counterexample
// behind the hypothesis of Theorem 2.6 (Strong Termination Bound). The bound
// L*(M+2)^d is proved only for programs that validate under
// CollectionSemanticVersion (alan/1g/v1), whose validator refuses backward
// jump and branch targets. The earlier raw semantics alan/1d/v1 has no such
// refusal: {jump 0; end succeeded} validates, has L=2, M=0, d=0 and so a
// stated bound of 2, yet every reduction succeeds and leaves the run open at
// pc 0. The same code under alan/1g/v1 is refused at validation.
// Source: audit finding RC-20261130-5 (alan-audits).
func TestStrongTerminationNeedsCollectionSemantics(t *testing.T) {
	code := []Instruction{{Op: "jump", Target: 0}, {Op: "end", Outcome: "succeeded"}}
	raw := Program{Semantics: SemanticVersion, Code: code}
	if err := validateProgram(raw); err != nil {
		t.Fatalf("alan/1d/v1 should accept the backward jump: %v", err)
	}
	s := Projection{PC: 0, Data: map[string]Value{}, Status: "open"}
	id := RunID{Subject: "loop", Generation: 1}
	const steps = 1000 // far past the bound of 2 the theorem would give
	for seq := int64(1); seq <= steps; seq++ {
		r, err := Reduce(raw, s, nil, id, seq, DefaultLimits())
		if err != nil {
			t.Fatalf("reduction %d failed: %v", seq, err)
		}
		s = r.Projection
	}
	if s.Status != "open" || s.PC != 0 {
		t.Fatalf("after %d reductions status=%q pc=%d, want open at 0", steps, s.Status, s.PC)
	}

	// validateProgram ends with validateCollections, which holds the refusal.
	// It is called directly so the witness needs no compiler metadata.
	scoped := Program{Semantics: CollectionSemanticVersion, Code: code}
	if err := validateCollections(scoped); err == nil || !strings.Contains(err.Error(), "unbounded backward branch") {
		t.Fatalf("alan/1g/v1 must refuse the backward jump, got %v", err)
	}
}
