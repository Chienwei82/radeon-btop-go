package model

import "testing"

func TestIntervalLimitsAreShared(t *testing.T) {
	if MinIntervalMs != 100 || MaxIntervalMs != 10_000 {
		t.Fatalf("ms limits = %d..%d, want 100..10000", MinIntervalMs, MaxIntervalMs)
	}
	if MinIntervalS != 0.1 || MaxIntervalS != 10 {
		t.Fatalf("s limits = %v..%v, want 0.1..10", MinIntervalS, MaxIntervalS)
	}
}

func TestClampIntervalMs(t *testing.T) {
	for _, tc := range []struct {
		in, want int
	}{
		{-1, MinIntervalMs},
		{0, MinIntervalMs},
		{99, MinIntervalMs},
		{100, 100},
		{250, 250},
		{10_000, 10_000},
		{10_001, MaxIntervalMs},
		{600_000, MaxIntervalMs},
	} {
		if got := ClampIntervalMs(tc.in); got != tc.want {
			t.Errorf("ClampIntervalMs(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestClampIntervalS(t *testing.T) {
	for _, tc := range []struct {
		in, want float64
	}{
		{-1, MinIntervalS},
		{0.05, MinIntervalS},
		{0.1, 0.1},
		{2.5, 2.5},
		{10, 10},
		{600, MaxIntervalS},
	} {
		if got := ClampIntervalS(tc.in); got != tc.want {
			t.Errorf("ClampIntervalS(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
