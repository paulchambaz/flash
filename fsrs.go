package flash

import "math"

// Long-term memory model (phase 2): DSR — difficulty, stability, retrievability —
// in the FSRS-6 form. Stability S is in days: the time for retrievability to
// fall from 1 to 0.9. Difficulty D ∈ [1, 10].
//
// The model is only applied to cards that have passed the acquisition phase
// (see session.go). Same-day learning steps are handled by rule, not by this
// model, because FSRS predicts same-day recall poorly.

// fsrsW holds the FSRS-6 default parameters (fsrs-rs / py-fsrs v6), fitted on a
// large corpus of Anki reviews. Index meaning:
//
//	w0..w3   initial stability per first grade (unused: graduation sets S₀)
//	w4, w5   initial difficulty
//	w6, w7   difficulty update and mean reversion
//	w8..w10  stability growth after a successful recall
//	w11..w14 stability after a lapse
//	w15, w16 hard penalty, easy bonus
//	w17..w19 same-day stability (lapse cap only)
//	w20      forgetting-curve decay
var fsrsW = [21]float64{
	0.212, 1.2931, 2.3065, 8.2956,
	6.4133, 0.8334, 3.0194, 0.001,
	1.8722, 0.1666, 0.796,
	1.4835, 0.0614, 0.2629, 1.6483,
	0.6014, 1.8729,
	0.5425, 0.0912, 0.0658,
	0.1542,
}

type Grade int

const (
	GradeAgain Grade = 1
	GradeHard  Grade = 2
	GradeGood  Grade = 3
	GradeEasy  Grade = 4
)

// hardAccuracy: a correct answer below this LLM accuracy counts as Hard.
// Easy is never assigned: a typed answer graded by an LLM carries no signal
// of effortless recall, and the easy bonus would inflate intervals.
const hardAccuracy = 0.85

func gradeOf(correct bool, accuracy float64) Grade {
	switch {
	case !correct:
		return GradeAgain
	case accuracy < hardAccuracy:
		return GradeHard
	default:
		return GradeGood
	}
}

const (
	minStability = 0.01 // days
	minDiff      = 1.0
	maxDiff      = 10.0
)

func fsrsDecay() float64  { return -fsrsW[20] }
func fsrsFactor() float64 { return math.Pow(0.9, 1/fsrsDecay()) - 1 }

// retrievability R(t, S) = (1 + F·t/S)^C — power-law forgetting curve,
// with F chosen so that R(S, S) = 0.9.
func retrievability(elapsedDays, stability float64) float64 {
	if stability <= 0 {
		return 0
	}
	if elapsedDays < 0 {
		elapsedDays = 0
	}
	return math.Pow(1+fsrsFactor()*elapsedDays/stability, fsrsDecay())
}

// intervalDays returns the time until R drops to the target retention:
// I = (S/F)·(r^(1/C) − 1), bounded to [minDays, maxDays].
func intervalDays(stability, retention, minDays, maxDays float64) float64 {
	i := stability / fsrsFactor() * (math.Pow(retention, 1/fsrsDecay()) - 1)
	return math.Max(minDays, math.Min(maxDays, i))
}

func clampDifficulty(d float64) float64 { return math.Max(minDiff, math.Min(maxDiff, d)) }

// nextDifficulty: linear step by grade, damped near 10, with a slight
// mean reversion toward the initial difficulty of an Easy card.
func nextDifficulty(d float64, g Grade) float64 {
	delta := -fsrsW[6] * float64(g-3)
	damped := d + delta*(10-d)/9
	target := fsrsW[4] - math.Exp(fsrsW[5]*3) + 1 // D₀(Easy), unclamped as in FSRS
	return clampDifficulty(fsrsW[7]*target + (1-fsrsW[7])*damped)
}

// stabilityAfterRecall: S' = S·(1 + e^w8·(11−D)·S^−w9·(e^(w10·(1−R)) − 1)·h)
//
// (11−D): hard cards consolidate slower. S^−w9: diminishing returns.
// e^(w10(1−R))−1: spacing effect — recalling a nearly forgotten card
// strengthens storage far more than recalling a fresh one.
func stabilityAfterRecall(s, d, r float64, g Grade) float64 {
	mult := 1.0
	switch g {
	case GradeHard:
		mult = fsrsW[15]
	case GradeEasy:
		mult = fsrsW[16]
	}
	growth := math.Exp(fsrsW[8]) * (11 - d) * math.Pow(s, -fsrsW[9]) * (math.Exp(fsrsW[10]*(1-r)) - 1) * mult
	return math.Max(minStability, s*(1+growth))
}

// stabilityShortTerm handles a review less than a day after the previous one
// (early review): S' = S·e^(w17·(G−3+w18))·S^−w19, never decreasing on success.
// Grinding the same card within a day therefore cannot inflate its schedule.
func stabilityShortTerm(s float64, g Grade) float64 {
	inc := math.Exp(fsrsW[17]*(float64(g)-3+fsrsW[18])) * math.Pow(s, -fsrsW[19])
	if g >= GradeGood {
		inc = math.Max(inc, 1)
	}
	return math.Max(minStability, s*inc)
}

// stabilityAfterLapse: S' = min(w11·D^−w12·((S+1)^w13 − 1)·e^(w14·(1−R)), S/e^(w17·w18)).
func stabilityAfterLapse(s, d, r float64) float64 {
	long := fsrsW[11] * math.Pow(d, -fsrsW[12]) * (math.Pow(s+1, fsrsW[13]) - 1) * math.Exp(fsrsW[14]*(1-r))
	short := s / math.Exp(fsrsW[17]*fsrsW[18])
	return math.Max(minStability, math.Min(long, short))
}

// Graduation from acquisition to long-term memory. The number of failures n
// before reaching the criterion is the evidence of difficulty: the first
// answer to a card you did not write is almost always wrong and says nothing.
const (
	graduationStability = 1.0 // S_base, days
	graduationBeta      = 0.3 // S₀ = S_base·e^(−β·n)
	graduationDelta     = 0.5 // D₀ = D_deck + δ·n
)

func graduationState(fails int, deckDifficulty float64) (stability, difficulty float64) {
	n := float64(fails)
	return graduationStability * math.Exp(-graduationBeta*n), clampDifficulty(deckDifficulty + graduationDelta*n)
}
