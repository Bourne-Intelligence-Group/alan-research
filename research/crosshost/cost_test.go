package crosshost

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/JakeFAU/alan-research/runtime"
)

// TestRetentionCost measures what the receiver retains per key on a real
// research store (Phase 4J, question 1): bytes on disk per fence and per
// admitted send, after the store is closed. A fence of a key that already
// holds a row must add nothing. CROSSHOST_COST_OUT writes the numbers as JSON.
func TestRetentionCost(t *testing.T) {
	if testing.Short() {
		t.Skip("measures store growth")
	}
	const n = 200
	key := func(i int) string { return fmt.Sprintf("[2,\"ns-sender-0001\",\"intent-%06d\"]", i) }
	measure := func(name string, do func(ctx context.Context, s *Server, i int) error, again bool) (base, after, repeat int64) {
		ctx := context.Background()
		dir := t.TempDir()
		path := filepath.Join(dir, "b.db")
		l := runtime.DefaultLimits()
		pb, err := ReceiverProvision(n)
		if err != nil {
			t.Fatal(err)
		}
		st, err := runtime.Create(ctx, path, pb, l)
		if err != nil {
			t.Fatal(err)
		}
		st.Close()
		base = size(t, path)
		open := func() *Server {
			b, err := runtime.Open(ctx, path, l)
			if err != nil {
				t.Fatal(err)
			}
			return &Server{Store: b, Path: path, Limits: l}
		}
		s := open()
		for i := 0; i < n; i++ {
			if err := do(ctx, s, i); err != nil {
				t.Fatalf("%s %d: %v", name, i, err)
			}
		}
		s.Store.Close()
		after = size(t, path)
		if again {
			s = open()
			for i := 0; i < n; i++ {
				if _, err := s.fence(ctx, key(i)); err != nil {
					t.Fatal(err)
				}
			}
			s.Store.Close()
			repeat = size(t, path)
		}
		return base, after, repeat
	}
	fence := func(ctx context.Context, s *Server, i int) error {
		st, err := s.fence(ctx, key(i))
		if err == nil && st != Fenced {
			err = fmt.Errorf("fence returned %s", st)
		}
		return err
	}
	send := func(ctx context.Context, s *Server, i int) error {
		r, err := s.send(ctx, request{Op: "send", TransportID: key(i), Text: fmt.Sprintf("message %06d", i), Attempt: 1})
		if err == nil && r.State != Admitted {
			err = fmt.Errorf("send returned %+v", r)
		}
		return err
	}
	out := map[string]any{"keys": n, "key_bytes": len(key(0))}
	for _, c := range []struct {
		name  string
		do    func(context.Context, *Server, int) error
		again bool
	}{{"fence", fence, true}, {"admitted_send", send, true}} {
		base, after, repeat := measure(c.name, c.do, c.again)
		per := float64(after-base) / n
		t.Logf("%-14s base %7d B, after %d keys %7d B: %.0f B per key; re-fencing every key: %+d B", c.name, base, n, after, per, repeat-after)
		if repeat != after {
			t.Errorf("%s: fencing keys that already hold a row grew the store by %d B", c.name, repeat-after)
		}
		out[c.name] = map[string]any{"base_bytes": base, "after_bytes": after, "bytes_per_key": per, "refence_growth_bytes": repeat - after}
	}
	if p := os.Getenv("CROSSHOST_COST_OUT"); p != "" {
		b, _ := json.MarshalIndent(out, "", "  ")
		if err := os.WriteFile(p, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func size(t *testing.T, path string) int64 {
	t.Helper()
	var total int64
	for _, p := range []string{path, path + "-wal"} {
		fi, err := os.Stat(p)
		if err == nil {
			total += fi.Size()
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	return total
}
