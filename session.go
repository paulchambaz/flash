package flash

import (
	"math"
	"time"
)

// Each card goes through two regimes:
//
//	NEW ──enters W──▶ LEARNING ──criterion──▶ REVIEW ──lapse──▶ RELEARNING ──criterion──▶ REVIEW
//
// Phase 1 (acquisition) is rule-based: successive relearning with a criterion
// of κ spaced successes, inside a working set W of at most K cards (≈ the
// capacity of working memory). Phase 2 (memorisation) is the DSR model in
// fsrs.go. There is no global switch: each card moves on its own, and the cap
// K only gates NEW → LEARNING, never the total number of cards studied.

type Phase int

const (
	PhaseNew Phase = iota
	PhaseLearning
	PhaseReview
	PhaseRelearning
)

func (p Phase) String() string {
	switch p {
	case PhaseLearning:
		return "learning"
	case PhaseReview:
		return "review"
	case PhaseRelearning:
		return "relearning"
	default:
		return "new"
	}
}

const (
	// MinLag: a failed card waits for at least this many other answers, so it
	// is retrieved from long-term memory rather than read back from the
	// immediate memory of the reference just shown.
	MinLag = 2
	// firstStepDelay: delay after the first success; each further step is 10×
	// longer (1 min, 10 min, …).
	firstStepDelay = time.Minute
	// earlyGap: a review card can be pulled in early only if it was not seen
	// in the last hour.
	earlyGap = time.Hour
	// minReviewInterval: a review interval never brings a card back within the
	// same sitting.
	minReviewInterval = earlyGap
)

// stepDelay returns the wait after the j-th success in acquisition (j ≥ 1).
func stepDelay(j int) time.Duration {
	return time.Duration(float64(firstStepDelay) * math.Pow(10, float64(j-1)))
}

// parked: a learning card on a long timer no longer occupies the working set.
func parked(c CardState) bool { return Acquiring(c) && c.Step >= 2 }

// Acquiring: the card is in phase 1 (first learning, or re-learning after a lapse).
func Acquiring(c CardState) bool { return c.Phase == PhaseLearning || c.Phase == PhaseRelearning }

// inWorkingSet: cards being actively learned, counted against K.
func inWorkingSet(c CardState) bool {
	return Acquiring(c) && c.Step < 2
}

// Source tells why a card was picked.
type Source string

const (
	SourceLearning Source = "learning" // acquisition or relearning
	SourceDue      Source = "due"      // review due today
	SourceNew      Source = "new"      // first time seen
	SourceEarly    Source = "early"    // everything due is done: early review
)

type Counts struct {
	New      int `json:"new"`
	Learning int `json:"learning"` // working set + parked
	Due      int `json:"due"`
	// Working is the number of cards in the working set, capped at WorkingMax.
	Working    int `json:"working"`
	WorkingMax int `json:"working_max"`
}

func countCards(cards []CardState, now time.Time, p Params) Counts {
	n := Counts{WorkingMax: p.WorkingSet}
	for _, c := range cards {
		if inWorkingSet(c) {
			n.Working++
		}
		switch c.Phase {
		case PhaseNew:
			n.New++
		case PhaseLearning, PhaseRelearning:
			n.Learning++
		case PhaseReview:
			if c.DueDate == nil || !c.DueDate.After(now) {
				n.Due++
			}
		}
	}
	return n
}

func dueAt(c CardState, now time.Time) bool { return c.DueDate == nil || !c.DueDate.After(now) }

func cardR(c CardState, now time.Time) float64 {
	if c.LastReview == nil {
		return 0
	}
	return retrievability(now.Sub(*c.LastReview).Hours()/24, c.Stability)
}

// pickNext returns the index of the next card to show, or -1 for an empty deck.
// turn is the number of answers given so far in the deck. Order:
//
//  1. a parked card whose timer expired
//  2. a working-set card whose lag (and timer) is satisfied
//  3. a due review, lowest retrievability first
//  4. a new card, if the working set has room
//  5. an early review, lowest retrievability first
//  6. anything else, so the user is never kept waiting
func pickNext(cards []CardState, turn int64, now time.Time, p Params) (int, Source) {
	if len(cards) == 0 {
		return -1, ""
	}
	best := func(pred func(CardState) bool, less func(a, b CardState) bool) int {
		idx := -1
		for i, c := range cards {
			if pred(c) && (idx < 0 || less(c, cards[idx])) {
				idx = i
			}
		}
		return idx
	}
	byDue := func(a, b CardState) bool { return a.DueDate.Before(*b.DueDate) }
	byLastTurn := func(a, b CardState) bool { return a.LastTurn < b.LastTurn }
	byR := func(a, b CardState) bool { return cardR(a, now) < cardR(b, now) }
	lagOK := func(c CardState) bool { return turn-c.LastTurn >= MinLag }

	if i := best(func(c CardState) bool { return parked(c) && dueAt(c, now) }, byDue); i >= 0 {
		return i, SourceLearning
	}
	if i := best(func(c CardState) bool { return inWorkingSet(c) && lagOK(c) && dueAt(c, now) }, byLastTurn); i >= 0 {
		return i, SourceLearning
	}
	if i := best(func(c CardState) bool { return c.Phase == PhaseReview && dueAt(c, now) }, byR); i >= 0 {
		return i, SourceDue
	}
	working := 0
	for _, c := range cards {
		if inWorkingSet(c) {
			working++
		}
	}
	if working < p.WorkingSet {
		// New cards come in deck order.
		if i := best(func(c CardState) bool { return c.Phase == PhaseNew }, func(a, b CardState) bool { return a.ID < b.ID }); i >= 0 {
			return i, SourceNew
		}
	}
	if i := best(func(c CardState) bool {
		return c.Phase == PhaseReview && c.LastReview != nil && now.Sub(*c.LastReview) >= earlyGap
	}, byR); i >= 0 {
		return i, SourceEarly
	}

	// Fallback: nothing is ready. Prefer the card that will be ready soonest,
	// avoid repeating the card just answered, and only then take a new card.
	justAnswered := func(c CardState) bool { return c.Reps > 0 && c.LastTurn == turn && len(cards) > 1 }
	i := best(func(c CardState) bool { return c.Phase != PhaseNew && !justAnswered(c) }, func(a, b CardState) bool {
		return dueTime(a).Before(dueTime(b))
	})
	if i < 0 {
		i = best(func(c CardState) bool { return !justAnswered(c) }, func(a, b CardState) bool { return a.ID < b.ID })
	}
	if i < 0 {
		i = 0
	}
	src := SourceEarly
	if inWorkingSet(cards[i]) || parked(cards[i]) {
		src = SourceLearning
	} else if cards[i].Phase == PhaseNew {
		src = SourceNew
	}
	return i, src
}

func dueTime(c CardState) time.Time {
	if c.DueDate == nil {
		return time.Time{}
	}
	return *c.DueDate
}

// Schedule describes what happened to a card after an answer.
type Schedule struct {
	Phase        Phase
	Grade        Grade
	Stability    float64 // days (0 while in acquisition)
	Difficulty   float64
	IntervalDays float64
	NextDue      time.Time
	// InSession: the card is still in phase 1 and will come back this sitting.
	InSession bool
	// Retrievability at the time of the answer (review phase only, else -1).
	Retrievability float64
}

// applyAnswer updates a card after an answer and returns the outcome.
// The card's LastTurn, LastReview, Reps are updated too.
func applyAnswer(c *CardState, correct bool, accuracy float64, now time.Time, turn int64, p Params) Schedule {
	g := gradeOf(correct, accuracy)
	res := Schedule{Grade: g, Retrievability: -1}

	switch c.Phase {
	case PhaseNew, PhaseLearning, PhaseRelearning:
		// Phase 1, the same for a new card and a lapsed one: the card enters
		// the DSR model only after Criterion spaced successes in a row.
		relearning := c.Phase == PhaseRelearning
		if !relearning {
			c.Phase = PhaseLearning
		}
		if !correct {
			c.Step = 0
			c.Fails++
			c.DueDate = timePtr(now)
		} else {
			c.Step++
			if c.Step >= p.Criterion {
				c.Step = 0
				c.Phase = PhaseReview
				s0, d0 := graduationState(c.Fails, p.Difficulty)
				if relearning {
					// Keep what the lapse left (it knew the card before),
					// but never less than a freshly validated card.
					c.Stability = math.Max(c.Stability, s0)
				} else {
					c.Stability, c.Difficulty = s0, d0
				}
				c.DueDate = timePtr(now.Add(reviewInterval(c.Stability, p)))
			} else {
				c.DueDate = timePtr(now.Add(stepDelay(c.Step)))
			}
		}

	case PhaseReview:
		elapsed := 0.0
		if c.LastReview != nil {
			elapsed = now.Sub(*c.LastReview).Hours() / 24
		}
		r := retrievability(elapsed, c.Stability)
		res.Retrievability = r
		sameDay := elapsed < 1
		if correct {
			if sameDay {
				c.Stability = stabilityShortTerm(c.Stability, g)
			} else {
				c.Stability = stabilityAfterRecall(c.Stability, c.Difficulty, r, g)
			}
			c.Difficulty = nextDifficulty(c.Difficulty, g)
			c.DueDate = timePtr(now.Add(reviewInterval(c.Stability, p)))
		} else {
			if sameDay {
				c.Stability = math.Min(c.Stability, stabilityShortTerm(c.Stability, GradeAgain))
			} else {
				c.Stability = stabilityAfterLapse(c.Stability, c.Difficulty, r)
			}
			c.Difficulty = nextDifficulty(c.Difficulty, GradeAgain)
			c.Lapses++
			c.Phase = PhaseRelearning
			c.Step = 0
			c.DueDate = timePtr(now)
		}

	}

	c.Reps++
	c.LastTurn = turn
	c.LastReview = timePtr(now)

	res.Phase = c.Phase
	res.Stability = c.Stability
	res.Difficulty = c.Difficulty
	res.NextDue = *c.DueDate
	res.IntervalDays = c.DueDate.Sub(now).Hours() / 24
	res.InSession = c.Phase == PhaseLearning || c.Phase == PhaseRelearning
	return res
}

func reviewInterval(stability float64, p Params) time.Duration {
	days := intervalDays(stability, p.Retention, minReviewInterval.Hours()/24, p.MaxIntervalDays)
	return time.Duration(days * float64(24*time.Hour))
}

func timePtr(t time.Time) *time.Time { return &t }

// Next is what a client needs to show the next question.
type Next struct {
	Card   *CardState `json:"card"`
	Source Source     `json:"source"`
	Counts Counts     `json:"counts"`
	// Criterion is the number of successes that validates a new card.
	Criterion int `json:"criterion"`
}
