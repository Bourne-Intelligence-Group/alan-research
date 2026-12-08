//go:build phase2e_red

package executor

// Phase 2E Task 2 seam. These stand-ins let the red tests compile, so each
// test reports its own reason instead of the package failing to build.
// They exist only under the phase2e_red tag. Each one is deleted by the task
// that implements the real symbol (Task 3: admissionReportOf and
// admissionReport; Task 4: MigrateAdmissionLog), and the tag is then removed
// from every test that has gone green.

import (
	"context"
	"errors"
)

var errPhase2ENotImplemented = errors.New("phase 2E: not implemented")

// MigrateAdmissionLog is the explicit migration (02-format §5, F5). The real
// operation is a library call plus a CLI subcommand (02-format §8 decision 2).
func MigrateAdmissionLog(ctx context.Context, path string, limits Limits) error {
	return errPhase2ENotImplemented
}

// admissionReport is what Replay reports for a digest format (02-format §3.5,
// §8 decision 4). Task 3 replaces this with real ReplayReport fields.
type admissionReport struct {
	Length            int64 // records in the log
	MigrationBoundary int64 // 0 for a store created in a digest format
	Anchors           int   // anchor rows, all reported unverified under (a)
	UnconsumedClosed  int   // unconsumed observations of closed runs
}

func admissionReportOf(ReplayReport) (admissionReport, bool) {
	return admissionReport{}, false
}
