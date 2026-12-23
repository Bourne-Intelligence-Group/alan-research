package keyedretry

import (
	"math/big"
	"math/rand/v2"
	"testing"
	"time"
)

// TestArithmetic compares every function with exact integers, at the limits
// and at random points between them.
func TestArithmetic(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(5, 3))
	pick := func(lo, hi int64) int64 {
		switch rng.IntN(5) {
		case 0:
			return lo
		case 1:
			return hi
		case 2:
			return lo + min(rng.Int64N(4), hi-lo)
		case 3:
			return hi - min(rng.Int64N(4), hi-lo)
		}
		return lo + rng.Int64N(hi-lo+1)
	}
	b := big.NewInt
	add := func(x, y *big.Int) *big.Int { return new(big.Int).Add(x, y) }
	open := 0
	for range 200_000 {
		window := pick(2, MaxSpan)
		lifetime := pick(1, window-1)
		pause := pick(1, MaxSpan)
		first := pick(0, MaxReading)
		now := pick(max(0, first-3), min(MaxReading, first+window+3))
		if !ValidSpans(window, lifetime, pause) || !ValidReading(first) || !ValidReading(now) {
			t.Fatal("generator")
		}
		want := now >= first && add(b(now), b(lifetime)).Cmp(add(b(first), b(window))) < 0
		if WindowOpen(first, now, window, lifetime) != want {
			t.Fatalf("WindowOpen(%d, %d, %d, %d)", first, now, window, lifetime)
		}
		if want {
			open++
		}
		n := 1 + rng.IntN(32)
		exact := new(big.Int).Lsh(b(pause), uint(n-1))
		if exact.Cmp(b(window)) > 0 {
			exact = b(window)
		}
		if got := Due(now, pause, window, n); add(b(now), exact).Cmp(b(got)) != 0 {
			t.Fatalf("Due(%d, %d, %d, %d) = %d", now, pause, window, n, got)
		}
		left := Remaining(first, now, lifetime)
		exact = new(big.Int).Sub(add(b(first), b(lifetime)), b(now))
		if now < first || exact.Sign() < 0 {
			exact = b(0)
		}
		if exact.Cmp(b(left)) != 0 {
			t.Fatalf("Remaining(%d, %d, %d) = %d", first, now, lifetime, left)
		}
		if d := time.Duration(left) * time.Millisecond; d < 0 || d.Milliseconds() != left {
			t.Fatalf("%d ms does not fit a Duration", left)
		}
	}
	if open == 0 {
		t.Error("vacuous")
	}
}
