package flash

import (
	"math"
	"testing"
)

func near(a, b, eps float64) bool { return math.Abs(a-b) <= eps }

func TestRetrievability(t *testing.T) {
	for _, s := range []float64{0.5, 1, 10, 100} {
		if r := retrievability(0, s); !near(r, 1, 1e-12) {
			t.Errorf("R(0, %v) = %v, want 1", s, r)
		}
		if r := retrievability(s, s); !near(r, 0.9, 1e-9) {
			t.Errorf("R(S, S) = %v, want 0.9 (S=%v)", r, s)
		}
	}
	prev := 1.0
	for d := 1.0; d < 100; d *= 2 {
		r := retrievability(d, 5)
		if r >= prev {
			t.Errorf("R not decreasing at t=%v: %v >= %v", d, r, prev)
		}
		prev = r
	}
}

func TestIntervalDays(t *testing.T) {
	if i := intervalDays(10, 0.9, 0, 1e9); !near(i, 10, 1e-9) {
		t.Errorf("interval at r=0.9 = %v, want S=10", i)
	}
	if lo, hi := intervalDays(10, 0.95, 0, 1e9), intervalDays(10, 0.85, 0, 1e9); !(lo < 10 && hi > 10) {
		t.Errorf("higher retention should shorten intervals: r=.95 → %v, r=.85 → %v", lo, hi)
	}
	if i := intervalDays(1000, 0.9, 0, 90); i != 90 {
		t.Errorf("interval cap: got %v, want 90", i)
	}
	if i := intervalDays(0.001, 0.9, 0.5, 90); i != 0.5 {
		t.Errorf("interval floor: got %v, want 0.5", i)
	}
}

func TestStabilityAfterRecall(t *testing.T) {
	s, d := 5.0, 5.0
	good := stabilityAfterRecall(s, d, 0.9, GradeGood)
	if good <= s {
		t.Errorf("recall should grow stability: %v <= %v", good, s)
	}
	if hard := stabilityAfterRecall(s, d, 0.9, GradeHard); hard >= good {
		t.Errorf("hard %v should grow less than good %v", hard, good)
	}
	// Spacing effect: recalling a nearly forgotten card helps more.
	if late := stabilityAfterRecall(s, d, 0.6, GradeGood); late <= good {
		t.Errorf("recall at R=0.6 (%v) should beat R=0.9 (%v)", late, good)
	}
	// Harder cards consolidate slower.
	if hardCard := stabilityAfterRecall(s, 9, 0.9, GradeGood); hardCard >= good {
		t.Errorf("D=9 growth %v should be below D=5 growth %v", hardCard, good)
	}
}

func TestStabilityShortTerm(t *testing.T) {
	for _, s := range []float64{0.3, 1, 10, 80} {
		good := stabilityShortTerm(s, GradeGood)
		if good < s || good > s*1.15 {
			t.Errorf("same-day Good S=%v → %v, want small or no gain", s, good)
		}
		if again := stabilityShortTerm(s, GradeAgain); again >= s {
			t.Errorf("same-day Again S=%v → %v, want a cut", s, again)
		}
	}
}

func TestStabilityAfterLapse(t *testing.T) {
	for _, s := range []float64{0.5, 3, 30, 300} {
		got := stabilityAfterLapse(s, 5, 0.7)
		if got >= s || got < minStability {
			t.Errorf("lapse S=%v → %v, want in [%v, S)", s, got, minStability)
		}
	}
}

func TestNextDifficulty(t *testing.T) {
	d := 5.0
	if again := nextDifficulty(d, GradeAgain); again <= d {
		t.Errorf("Again should raise D: %v", again)
	}
	if hard := nextDifficulty(d, GradeHard); hard <= d {
		t.Errorf("Hard should raise D: %v", hard)
	}
	if good := nextDifficulty(d, GradeGood); !near(good, d, 0.05) {
		t.Errorf("Good should keep D ≈ %v, got %v", d, good)
	}
	for _, g := range []Grade{GradeAgain, GradeHard, GradeGood, GradeEasy} {
		for _, d := range []float64{1, 10} {
			if n := nextDifficulty(d, g); n < minDiff || n > maxDiff {
				t.Errorf("D out of bounds: %v", n)
			}
		}
	}
}

func TestGradeOf(t *testing.T) {
	cases := []struct {
		correct bool
		acc     float64
		want    Grade
	}{
		{false, 0.9, GradeAgain},
		{true, 0.7, GradeHard},
		{true, 0.84, GradeHard},
		{true, 0.85, GradeGood},
		{true, 1.0, GradeGood},
	}
	for _, c := range cases {
		if got := gradeOf(c.correct, c.acc); got != c.want {
			t.Errorf("gradeOf(%v, %v) = %v, want %v", c.correct, c.acc, got, c.want)
		}
	}
}

func TestGraduationState(t *testing.T) {
	s0, d0 := graduationState(0, 5)
	if s0 != 1 || d0 != 5 {
		t.Errorf("0 fails: S=%v D=%v, want 1 day and deck difficulty", s0, d0)
	}
	s3, d3 := graduationState(3, 5)
	if s3 >= s0 || d3 <= d0 {
		t.Errorf("more fails should mean lower S and higher D: S=%v D=%v", s3, d3)
	}
	if _, d := graduationState(50, 5); d != maxDiff {
		t.Errorf("D should be clamped to %v, got %v", maxDiff, d)
	}
}
