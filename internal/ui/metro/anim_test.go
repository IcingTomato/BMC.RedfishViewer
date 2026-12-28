package metro

import (
	"testing"
	"time"
)

func TestEaseOutCurves(t *testing.T) {
	if EaseOutQuart(0) != 0 || EaseOutQuart(1) != 1 {
		t.Fatalf("EaseOutQuart endpoints invalid")
	}
	if EaseOutQuart(-0.5) != 0 || EaseOutQuart(1.5) != 1 {
		t.Fatalf("EaseOutQuart clamping invalid")
	}
	// Fast-start deceleration: halfway in time should already be well past 0.5.
	if mid := EaseOutQuart(0.5); mid <= 0.9 {
		t.Fatalf("expected EaseOutQuart(0.5) > 0.9, got %v", mid)
	}
	if EaseOutCubic(0) != 0 || EaseOutCubic(1) != 1 {
		t.Fatalf("EaseOutCubic endpoints invalid")
	}
}

func TestTransitionLifecycle(t *testing.T) {
	var tr Transition
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	// Idle before Trigger.
	p, active := tr.ProgressAt(t0)
	if p != 1 || active {
		t.Fatalf("expected idle transition (1, false), got (%v, %v)", p, active)
	}

	// Triggered -> starts at t0 with progress 0.
	tr.Trigger(200 * time.Millisecond)
	p, active = tr.ProgressAt(t0)
	if p != 0 || !active {
		t.Fatalf("expected start (0, true), got (%v, %v)", p, active)
	}

	// Halfway through.
	p, active = tr.ProgressAt(t0.Add(100 * time.Millisecond))
	if !active || p <= 0.5 || p >= 1 {
		t.Fatalf("expected active mid progress in (0.5,1), got (%v, %v)", p, active)
	}

	// Complete and stop scheduling redraws.
	p, active = tr.ProgressAt(t0.Add(250 * time.Millisecond))
	if p != 1 || active {
		t.Fatalf("expected completed (1, false), got (%v, %v)", p, active)
	}
}

func TestWin8DotCurveMonotonic(t *testing.T) {
	prev := float32(-1)
	for i := 0; i <= 20; i++ {
		u := float32(i) / 20
		cur := win8DotCurve(u)
		if cur < prev {
			t.Fatalf("win8DotCurve not monotonic at u=%v: %v < %v", u, cur, prev)
		}
		prev = cur
	}
}
