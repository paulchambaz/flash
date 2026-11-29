package main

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

type phase int

const (
	phaseNew phase = iota
	phaseLearning
	phaseReview
	phaseRelearning
)

func (p phase) String() string {
	switch p {
	case phaseLearning:
		return "learning"
	case phaseReview:
		return "review"
	case phaseRelearning:
		return "relearning"
	default:
		return "new"
	}
}

const (
	// minLag: a failed card waits for at least this many other answers, so it
	// is retrieved from long-term memory rather than read back from the
	// immediate memory of the reference just shown.
	minLag = 2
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
func parked(c CardState) bool { return acquiring(c) && c.Step >= 2 }

// acquiring: the card is in phase 1 (first learning, or re-learning after a lapse).
func acquiring(c CardState) bool { return c.Phase == phaseLearning || c.Phase == phaseRelearning }

// inWorkingSet: cards being actively learned, counted against K.
func inWorkingSet(c CardState) bool {
	return acquiring(c) && c.Step < 2
}

// cardSource tells why a card was picked.
type cardSource string

const (
	sourceLearning cardSource = "learning" // acquisition or relearning
	sourceDue      cardSource = "due"      // review due today
	sourceNew      cardSource = "new"      // first time seen
	sourceEarly    cardSource = "early"    // everything due is done: early review
)

type sessionCounts struct {
	New      int `json:"new"`
	Learning int `json:"learning"` // working set + parked
	Due      int `json:"due"`
	// Working is the number of cards in the working set, capped at WorkingMax.
	Working    int `json:"working"`
	WorkingMax int `json:"working_max"`
}

func countCards(cards []CardState, now time.Time, p params) sessionCounts {
	n := sessionCounts{WorkingMax: p.WorkingSet}
	for _, c := range cards {
		if inWorkingSet(c) {
			n.Working++
		}
		switch c.Phase {
		case phaseNew:
			n.New++
		case phaseLearning, phaseRelearning:
			n.Learning++
		case phaseReview:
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
func pickNext(cards []CardState, turn int64, now time.Time, p params) (int, cardSource) {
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
	lagOK := func(c CardState) bool { return turn-c.LastTurn >= minLag }

	if i := best(func(c CardState) bool { return parked(c) && dueAt(c, now) }, byDue); i >= 0 {
		return i, sourceLearning
	}
	if i := best(func(c CardState) bool { return inWorkingSet(c) && lagOK(c) && dueAt(c, now) }, byLastTurn); i >= 0 {
		return i, sourceLearning
	}
	if i := best(func(c CardState) bool { return c.Phase == phaseReview && dueAt(c, now) }, byR); i >= 0 {
		return i, sourceDue
	}
	working := 0
	for _, c := range cards {
		if inWorkingSet(c) {
			working++
		}
	}
	if working < p.WorkingSet {
		// New cards come in deck order.
		if i := best(func(c CardState) bool { return c.Phase == phaseNew }, func(a, b CardState) bool { return a.ID < b.ID }); i >= 0 {
			return i, sourceNew
		}
	}
	if i := best(func(c CardState) bool {
		return c.Phase == phaseReview && c.LastReview != nil && now.Sub(*c.LastReview) >= earlyGap
	}, byR); i >= 0 {
		return i, sourceEarly
	}

	// Fallback: nothing is ready. Prefer the card that will be ready soonest,
	// avoid repeating the card just answered, and only then take a new card.
	justAnswered := func(c CardState) bool { return c.Reps > 0 && c.LastTurn == turn && len(cards) > 1 }
	i := best(func(c CardState) bool { return c.Phase != phaseNew && !justAnswered(c) }, func(a, b CardState) bool {
		return dueTime(a).Before(dueTime(b))
	})
	if i < 0 {
		i = best(func(c CardState) bool { return !justAnswered(c) }, func(a, b CardState) bool { return a.ID < b.ID })
	}
	if i < 0 {
		i = 0
	}
	src := sourceEarly
	if inWorkingSet(cards[i]) || parked(cards[i]) {
		src = sourceLearning
	} else if cards[i].Phase == phaseNew {
		src = sourceNew
	}
	return i, src
}

func dueTime(c CardState) time.Time {
	if c.DueDate == nil {
		return time.Time{}
	}
	return *c.DueDate
}

// schedResult describes what happened to a card after an answer.
type schedResult struct {
	phase        phase
	grade        grade
	stability    float64 // days (0 while in acquisition)
	difficulty   float64
	intervalDays float64
	nextDue      time.Time
	// inSession: the card is still in phase 1 and will come back this sitting.
	inSession bool
	// retrievability at the time of the answer (review phase only, else -1).
	retrievability float64
}

// applyAnswer updates a card after an answer and returns the outcome.
// The card's LastTurn, LastReview, Reps are updated too.
func applyAnswer(c *CardState, correct bool, accuracy float64, now time.Time, turn int64, p params) schedResult {
	g := gradeOf(correct, accuracy)
	res := schedResult{grade: g, retrievability: -1}

	switch c.Phase {
	case phaseNew, phaseLearning, phaseRelearning:
		// Phase 1, the same for a new card and a lapsed one: the card enters
		// the DSR model only after Criterion spaced successes in a row.
		relearning := c.Phase == phaseRelearning
		if !relearning {
			c.Phase = phaseLearning
		}
		if !correct {
			c.Step = 0
			c.Fails++
			c.DueDate = timePtr(now)
		} else {
			c.Step++
			if c.Step >= p.Criterion {
				c.Step = 0
				c.Phase = phaseReview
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

	case phaseReview:
		elapsed := 0.0
		if c.LastReview != nil {
			elapsed = now.Sub(*c.LastReview).Hours() / 24
		}
		r := retrievability(elapsed, c.Stability)
		res.retrievability = r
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
				c.Stability = math.Min(c.Stability, stabilityShortTerm(c.Stability, gradeAgain))
			} else {
				c.Stability = stabilityAfterLapse(c.Stability, c.Difficulty, r)
			}
			c.Difficulty = nextDifficulty(c.Difficulty, gradeAgain)
			c.Lapses++
			c.Phase = phaseRelearning
			c.Step = 0
			c.DueDate = timePtr(now)
		}

	}

	c.Reps++
	c.LastTurn = turn
	c.LastReview = timePtr(now)

	res.phase = c.Phase
	res.stability = c.Stability
	res.difficulty = c.Difficulty
	res.nextDue = *c.DueDate
	res.intervalDays = c.DueDate.Sub(now).Hours() / 24
	res.inSession = c.Phase == phaseLearning || c.Phase == phaseRelearning
	return res
}

func reviewInterval(stability float64, p params) time.Duration {
	days := intervalDays(stability, p.Retention, minReviewInterval.Hours()/24, p.MaxIntervalDays)
	return time.Duration(days * float64(24*time.Hour))
}

func timePtr(t time.Time) *time.Time { return &t }

// nextCard is what a client needs to show the next question.
type nextCard struct {
	Card   *CardState    `json:"card"`
	Source cardSource    `json:"source"`
	Counts sessionCounts `json:"counts"`
	// Criterion is the number of successes that validates a new card.
	Criterion int `json:"criterion"`
}
