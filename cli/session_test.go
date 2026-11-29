package main

import (
	"testing"
	"time"
)

// sim drives the pure session logic with a fake clock.
type sim struct {
	t     *testing.T
	cards []CardState
	turn  int64
	now   time.Time
	p     params
	// answerTime: time spent per card (typing + LLM evaluation).
	answerTime time.Duration
	shown      []int64
	sources    []cardSource
}

func newSim(t *testing.T, n int, p params) *sim {
	cards := make([]CardState, n)
	for i := range cards {
		cards[i] = CardState{ID: int64(i + 1), Concept: "c"}
	}
	return &sim{t: t, cards: cards, now: time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC), p: p, answerTime: 20 * time.Second}
}

// step shows the next card and answers it with answer(card).
func (s *sim) step(answer func(c CardState) bool) (*CardState, cardSource, schedResult) {
	s.t.Helper()
	i, src := pickNext(s.cards, s.turn, s.now, s.p)
	if i < 0 {
		s.t.Fatal("pickNext returned no card")
	}
	c := &s.cards[i]
	s.now = s.now.Add(s.answerTime)
	s.turn++
	sr := applyAnswer(c, answer(*c), 0.95, s.now, s.turn, s.p)
	s.shown = append(s.shown, c.ID)
	s.sources = append(s.sources, src)
	return c, src, sr
}

func (s *sim) working() int {
	n := 0
	for _, c := range s.cards {
		if inWorkingSet(c) {
			n++
		}
	}
	return n
}

func (s *sim) allGraduated() bool {
	for _, c := range s.cards {
		if c.Phase != phaseReview {
			return false
		}
	}
	return true
}

// learner fails a card the first time it sees it, then always succeeds:
// the typical first pass on a deck you did not write.
func learner(c CardState) bool { return c.Reps > 0 }

func TestFirstPassWorkingSetCap(t *testing.T) {
	p := defaultParams()
	s := newSim(t, 20, p)
	for range 400 {
		if s.allGraduated() {
			break
		}
		s.step(learner)
		if w := s.working(); w > p.WorkingSet {
			t.Fatalf("working set %d exceeds K=%d", w, p.WorkingSet)
		}
	}
	if !s.allGraduated() {
		t.Fatalf("not all cards graduated after %d answers", len(s.shown))
	}
	// Each card: 1 failure + κ successes.
	if want := 20 * (1 + p.Criterion); len(s.shown) > want+20 {
		t.Errorf("first pass took %d answers, want about %d", len(s.shown), want)
	}
	for i := 1; i < len(s.shown); i++ {
		if s.shown[i] == s.shown[i-1] {
			t.Errorf("card %d shown twice in a row at answer %d", s.shown[i], i)
		}
	}
}

func TestFailedCardComesBackAfterLag(t *testing.T) {
	s := newSim(t, 10, defaultParams())
	first, _, _ := s.step(func(CardState) bool { return false })
	for k := 0; k < minLag; k++ {
		c, _, _ := s.step(func(CardState) bool { return false })
		if c.ID == first.ID {
			t.Fatalf("failed card came back after %d cards, want %d", k, minLag)
		}
	}
	if c, src, _ := s.step(learner); c.ID != first.ID || src != sourceLearning {
		t.Errorf("after %d cards, got card %d (%s), want failed card %d", minLag, c.ID, src, first.ID)
	}
}

func TestParkedCardPriority(t *testing.T) {
	p := defaultParams()
	s := newSim(t, 30, p)
	// Bring card 1 to step 2 (parked on a 10-min timer).
	c := &s.cards[0]
	applyAnswer(c, true, 1, s.now, 1, p)
	applyAnswer(c, true, 1, s.now.Add(2*time.Minute), 2, p)
	if !parked(*c) || inWorkingSet(*c) {
		t.Fatalf("card should be parked, got phase %v step %d", c.Phase, c.Step)
	}
	s.turn = 2
	s.now = s.now.Add(3 * time.Minute)
	if i, _ := pickNext(s.cards, s.turn, s.now, p); i == 0 {
		t.Fatal("parked card shown before its timer expired")
	}
	s.now = s.now.Add(10 * time.Minute)
	if i, src := pickNext(s.cards, s.turn, s.now, p); i != 0 || src != sourceLearning {
		t.Errorf("expired parked card should come first, got index %d (%s)", i, src)
	}
	// Third success validates the card.
	sr := applyAnswer(c, true, 1, s.now, 3, p)
	if c.Phase != phaseReview || sr.inSession {
		t.Errorf("card should graduate after %d successes, got phase %v", p.Criterion, c.Phase)
	}
	if got := sr.nextDue.Sub(s.now); got < 23*time.Hour || got > 25*time.Hour {
		t.Errorf("graduation with 0 fails should give ≈1 day, got %v", got)
	}
}

func TestCriterionTwo(t *testing.T) {
	p := defaultParams()
	p.Criterion = 2
	c := CardState{ID: 1}
	now := time.Now()
	applyAnswer(&c, true, 1, now, 1, p)
	if c.Phase != phaseLearning {
		t.Fatalf("one success: phase %v, want learning", c.Phase)
	}
	applyAnswer(&c, true, 1, now.Add(time.Minute), 2, p)
	if c.Phase != phaseReview {
		t.Errorf("two successes with κ=2: phase %v, want review", c.Phase)
	}
}

func TestFailureResetsAcquisition(t *testing.T) {
	p := defaultParams()
	c := CardState{ID: 1}
	now := time.Now()
	applyAnswer(&c, true, 1, now, 1, p)
	applyAnswer(&c, true, 1, now, 2, p)
	applyAnswer(&c, false, 0, now, 3, p)
	if c.Step != 0 || c.Fails != 1 || !inWorkingSet(c) {
		t.Errorf("failure should reset to step 0 in the working set: %+v", c)
	}
}

func TestDueReviewBeforeNew(t *testing.T) {
	p := defaultParams()
	now := time.Now()
	past := now.Add(-48 * time.Hour)
	cards := []CardState{
		{ID: 1},
		{ID: 2, Phase: phaseReview, Stability: 1, Difficulty: 5, Reps: 3, LastReview: &past, DueDate: timePtr(now.Add(-time.Hour))},
	}
	if i, src := pickNext(cards, 10, now, p); i != 1 || src != sourceDue {
		t.Errorf("got %d (%s), want due review first", i, src)
	}
}

func TestDueReviewsLowestRFirst(t *testing.T) {
	p := defaultParams()
	now := time.Now()
	recent, old := now.Add(-24*time.Hour), now.Add(-10*24*time.Hour)
	due := timePtr(now.Add(-time.Minute))
	cards := []CardState{
		{ID: 1, Phase: phaseReview, Stability: 1, Reps: 1, LastReview: &recent, DueDate: due},
		{ID: 2, Phase: phaseReview, Stability: 1, Reps: 1, LastReview: &old, DueDate: due},
	}
	if i, _ := pickNext(cards, 10, now, p); i != 1 {
		t.Errorf("got card %d, want the one most likely forgotten", cards[i].ID)
	}
}

func TestNeverRunsDry(t *testing.T) {
	p := defaultParams()
	s := newSim(t, 5, p)
	for range 200 {
		if s.allGraduated() {
			break
		}
		s.step(learner)
	}
	if !s.allGraduated() {
		t.Fatal("deck not validated")
	}
	// Everything validated, nothing due: the session keeps going.
	early := 0
	for range 50 {
		_, src, _ := s.step(learner)
		if src == sourceEarly {
			early++
		}
	}
	if early == 0 {
		t.Error("expected early reviews once everything is done")
	}
}

func TestEarlyReviewBarelyMovesSchedule(t *testing.T) {
	p := defaultParams()
	now := time.Now()
	last := now.Add(-2 * time.Hour)
	c := CardState{ID: 1, Phase: phaseReview, Stability: 10, Difficulty: 5, Reps: 5, LastReview: &last, DueDate: timePtr(now.Add(9 * 24 * time.Hour))}
	sr := applyAnswer(&c, true, 1, now, 1, p)
	if c.Stability != 10 {
		t.Errorf("early review inflated S: 10 → %v", c.Stability)
	}
	if sr.inSession || c.Phase != phaseReview {
		t.Error("early review should keep the card in review")
	}
}

func TestLapseAndRelearning(t *testing.T) {
	p := defaultParams()
	now := time.Now()
	last := now.Add(-20 * 24 * time.Hour)
	c := CardState{ID: 1, Phase: phaseReview, Stability: 20, Difficulty: 5, Reps: 5, LastReview: &last}
	sr := applyAnswer(&c, false, 0, now, 1, p)
	if c.Phase != phaseRelearning || !sr.inSession || c.Lapses != 1 {
		t.Fatalf("lapse should send the card to relearning: %+v", c)
	}
	lapsed := c.Stability
	if lapsed >= 20 {
		t.Errorf("lapse should cut stability: %v", lapsed)
	}
	if !inWorkingSet(c) {
		t.Error("relearning cards count in the working set")
	}
	// Same criterion as a new card: back to review only after κ successes.
	for k := 1; k < p.Criterion; k++ {
		sr = applyAnswer(&c, true, 1, now.Add(time.Duration(k)*time.Minute), int64(3+k), p)
		if c.Phase != phaseRelearning || !sr.inSession {
			t.Fatalf("success %d/%d should stay in relearning: %+v", k, p.Criterion, c)
		}
	}
	sr = applyAnswer(&c, true, 1, now.Add(20*time.Minute), 9, p)
	s0, _ := graduationState(0, p.Difficulty)
	if c.Phase != phaseReview || c.Stability < lapsed || c.Stability < s0 {
		t.Errorf("after κ successes S must be >= lapsed %v and >= fresh %v: %+v", lapsed, s0, c)
	}
	if sr.intervalDays < 0.9 {
		t.Errorf("re-validated card should be due in about a day, got %v days", sr.intervalDays)
	}
}

func TestRelearningFailureResets(t *testing.T) {
	p := defaultParams()
	now := time.Now()
	c := CardState{ID: 1, Phase: phaseRelearning, Step: 1, Stability: 0.04, Difficulty: 5}
	applyAnswer(&c, false, 0, now, 1, p)
	if c.Step != 0 || c.Phase != phaseRelearning || c.Fails != 1 {
		t.Errorf("failure should reset the run: %+v", c)
	}
}

func TestMaxIntervalCap(t *testing.T) {
	p := defaultParams()
	now := time.Now()
	last := now.Add(-80 * 24 * time.Hour)
	c := CardState{ID: 1, Phase: phaseReview, Stability: 80, Difficulty: 3, Reps: 9, LastReview: &last}
	sr := applyAnswer(&c, true, 1, now, 1, p)
	if sr.intervalDays > p.MaxIntervalDays+1e-9 {
		t.Errorf("interval %v exceeds max %v", sr.intervalDays, p.MaxIntervalDays)
	}
}

func TestPickNextEmptyAndSingle(t *testing.T) {
	p := defaultParams()
	if i, _ := pickNext(nil, 0, time.Now(), p); i != -1 {
		t.Errorf("empty deck: got %d, want -1", i)
	}
	// A single card is shown again even right after its answer.
	s := newSim(t, 1, p)
	for range 10 {
		s.step(learner)
	}
}

func TestCountCards(t *testing.T) {
	now := time.Now()
	cards := []CardState{
		{Phase: phaseNew},
		{Phase: phaseLearning},
		{Phase: phaseRelearning},
		{Phase: phaseReview, DueDate: timePtr(now.Add(-time.Hour))},
		{Phase: phaseReview, DueDate: timePtr(now.Add(time.Hour))},
	}
	p := defaultParams()
	got := countCards(cards, now, p)
	if got != (sessionCounts{New: 1, Learning: 2, Due: 1, Working: 2, WorkingMax: p.WorkingSet}) {
		t.Errorf("counts = %+v", got)
	}
}
