package executor

// Phase 2E E7 (docs/foundational/phase2e/00-contract.md): descriptive cost of
// the admission log. Compares an old-format store (3) with its digest
// counterpart (100) on the same fixture: admitting n unconsumed observations
// one transaction each, then one Replay. These are observations, not claims.
//
//   go test -run '^$' -bench '^BenchmarkAdmissionCost' -benchtime=5x -count=5 ./internal/executor

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkAdmissionCost(b *testing.B) {
	for _, n := range []int{100, 1000} {
		for _, digest := range []bool{false, true} {
			name := "format3"
			if digest {
				name = "format100"
			}
			b.Run(fmt.Sprintf("admit/%s/n=%d", name, n), func(b *testing.B) {
				var size int64
				for b.Loop() {
					b.StopTimer()
					s, path := costStore(b, digest)
					b.StartTimer()
					for i := 0; i < n; i++ {
						if err := s.recordObservation(b.Context(), tamperObservation(fmt.Sprintf("o%05d", i), int64(i))); err != nil {
							b.Fatal(err)
						}
					}
					b.StopTimer()
					if err := s.Close(); err != nil {
						b.Fatal(err)
					}
					size = storeBytes(b, path)
					b.StartTimer()
				}
				b.ReportMetric(float64(size), "store-bytes")
			})
			b.Run(fmt.Sprintf("replay/%s/n=%d", name, n), func(b *testing.B) {
				s, path := costStore(b, digest)
				for i := 0; i < n; i++ {
					if err := s.recordObservation(b.Context(), tamperObservation(fmt.Sprintf("o%05d", i), int64(i))); err != nil {
						b.Fatal(err)
					}
				}
				if err := s.Close(); err != nil {
					b.Fatal(err)
				}
				for b.Loop() {
					if _, err := Replay(b.Context(), path, DefaultLimits()); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func costStore(b *testing.B, digest bool) (*Store, string) {
	b.Helper()
	p := fixture(b, true)
	p.admissionFormat = digest
	path := filepath.Join(b.TempDir(), "executor.sqlite")
	s, err := Create(b.Context(), path, p, DefaultLimits())
	if err != nil {
		b.Fatal(err)
	}
	return s, path
}

// storeBytes is the closed store's size: the database file plus any WAL left.
func storeBytes(b *testing.B, path string) int64 {
	b.Helper()
	var total int64
	for _, suffix := range []string{"", "-wal"} {
		if fi, err := os.Stat(path + suffix); err == nil {
			total += fi.Size()
		}
	}
	return total
}
