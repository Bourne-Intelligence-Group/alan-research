package executor

// Phase 2E ruling (2026-12-08, docs/foundational/phase2e/task2-red.md): the
// executor's existing suites keep running on current formats, so they remain
// the E4 old-format regression. Phase 2E tests set Provision.admissionFormat.
func init() { testLegacyDefault = true }
