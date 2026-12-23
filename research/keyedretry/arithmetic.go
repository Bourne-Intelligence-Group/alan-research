package keyedretry

// The arithmetic of 02-production-design.md §4.4, in whole milliseconds. It is
// a reference for the runtime. With inputs inside the limits below, no
// intermediate value leaves the range of int64.
const (
	MaxSpan    int64 = 3650 * 24 * 60 * 60 * 1000 // 3,650 days
	MaxReading int64 = 253_402_300_799_999        // the end of the year 9999
)

// ValidReading says whether a clock reading may be used at all.
func ValidReading(r int64) bool { return r >= 0 && r <= MaxReading }

// Observe takes a reading against the mark (K10). A reading that may not be used
// counts as the nearest limit. It returns the new mark and whether the clock
// was seen to run backwards.
func Observe(mark, reading int64) (int64, bool) {
	r := min(max(reading, 0), MaxReading)
	return r, r < mark
}

// ValidSpans says whether a declaration may be used.
func ValidSpans(window, lifetime, pause int64) bool {
	return lifetime > 0 && lifetime < window && window <= MaxSpan && pause > 0 && pause <= MaxSpan
}

// WindowOpen is K4, now + lifetime < first + window, by subtraction. A reading
// below the first is never inside the window.
func WindowOpen(first, now, window, lifetime int64) bool {
	return now >= first && now-first < window-lifetime
}

// Due is the earliest reading for the send after number n (from 1), made at
// reading latest. The pause doubles for each send and stops growing at the
// window, after which no send is allowed anyway.
func Due(latest, pause, window int64, n int) int64 {
	p := min(pause, window)
	for i := 1; i < n && p < window; i++ {
		if p > window/2 {
			p = window
		} else {
			p *= 2
		}
	}
	return latest + p
}

// Remaining is what is left of a send's lifetime. Zero means do not call.
func Remaining(reading, now, lifetime int64) int64 {
	if now < reading || now-reading >= lifetime {
		return 0
	}
	return lifetime - (now - reading)
}
