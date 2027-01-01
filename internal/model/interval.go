package model

// Sampling interval floors and ceilings, shared by every layer that touches
// the period: the config validator, the saved-state validator and the
// sampler's clamp. One pair of numbers so the TUI's +/- keys, a hand-written
// interval_ms and a saved state block can never disagree about the range.
//
// The floor exists because a faster tick spends more time in procfs than in
// the data it collects, and the procfs scan is the expensive part; the
// ceiling bounds a key press from parking the loop for hours.
const (
	// MinIntervalMs is the shortest sampling period, in milliseconds.
	MinIntervalMs = 100
	// MaxIntervalMs is the longest sampling period, in milliseconds.
	MaxIntervalMs = 10_000
)

// MinIntervalS is the shortest sampling period, in seconds.
const MinIntervalS = float64(MinIntervalMs) / 1000

// MaxIntervalS is the longest sampling period, in seconds.
const MaxIntervalS = float64(MaxIntervalMs) / 1000

// ClampIntervalMs floors and ceilings a sampling period in milliseconds.
func ClampIntervalMs(ms int) int {
	if ms < MinIntervalMs {
		return MinIntervalMs
	}
	if ms > MaxIntervalMs {
		return MaxIntervalMs
	}
	return ms
}

// ClampIntervalS floors and ceilings a sampling period in seconds.
func ClampIntervalS(s float64) float64 {
	if s < MinIntervalS {
		return MinIntervalS
	}
	if s > MaxIntervalS {
		return MaxIntervalS
	}
	return s
}
