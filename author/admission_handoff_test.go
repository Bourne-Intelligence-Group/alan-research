package author_test

import (
	"path/filepath"
	"testing"

	"github.com/JakeFAU/alan-research/runtime"
)

// Phase 2E Task 3 regression. Composition provisioning reads through the
// admission version gate (validateHandoff -> readNamespace) before the store
// record can be written. The executor's own suites run on legacy formats, so
// only a public Create of a paired-handoff composition exercised this path. The
// first full run on the Task 3 branch failed here with
// "format 103 without its admission log". The public default must create and
// replay a digest store.
func TestPhase2EPairedHandoffDigestDefault(t *testing.T) {
	p, err := pairedHandoffProvision(t, pairedEdges())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "pair.sqlite")
	s, err := runtime.Create(t.Context(), path, p, runtime.DefaultLimits())
	if err != nil {
		t.Fatal("public Create:", err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := runtime.Replay(t.Context(), path, runtime.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if r.Admission == nil || r.Admission.Length < 1 {
		t.Fatalf("public paired-handoff Create is not a digest store: %+v", r.Admission)
	}
}
