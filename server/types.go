package server

import (
	"time"

	"github.com/paulchambaz/flash"
)

type ReviewRequest struct {
	CardID        int64   `json:"card_id"`
	Correct       bool    `json:"correct"`
	Accuracy      float64 `json:"accuracy"`
	KeywordsScore float64 `json:"keywords_score"`
}

type ReviewResponse struct {
	Phase           string    `json:"phase"`
	Stability       float64   `json:"stability"`
	Difficulty      float64   `json:"difficulty"`
	IntervalDays    float64   `json:"interval_days"`
	NextDue         time.Time `json:"next_due"`
	ReshowInSession bool      `json:"reshow_in_session"`
}

func NewReviewResponse(sr flash.Schedule) ReviewResponse {
	return ReviewResponse{
		Phase:           sr.Phase.String(),
		Stability:       sr.Stability,
		Difficulty:      sr.Difficulty,
		IntervalDays:    sr.IntervalDays,
		NextDue:         sr.NextDue,
		ReshowInSession: sr.InSession,
	}
}

func (rr ReviewResponse) Schedule() flash.Schedule {
	ph := flash.PhaseNew
	for _, p := range []flash.Phase{flash.PhaseLearning, flash.PhaseReview, flash.PhaseRelearning} {
		if p.String() == rr.Phase {
			ph = p
		}
	}
	return flash.Schedule{
		Phase:          ph,
		Stability:      rr.Stability,
		Difficulty:     rr.Difficulty,
		IntervalDays:   rr.IntervalDays,
		NextDue:        rr.NextDue,
		InSession:      rr.ReshowInSession,
		Retrievability: -1,
	}
}
