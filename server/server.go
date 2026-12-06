// Package server is the HTTP API of flash over a collection. It owns the paths
// under /decks and /activity, so it can be mounted in a larger server.
package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/paulchambaz/flash"
)

// Server answers the API. Every request needs the bearer token.
type Server struct {
	decks *flash.Collection
	eval  flash.EvalConfig
	token string
}

// New serves decks; an empty token refuses every request.
func New(decks *flash.Collection, eval flash.EvalConfig, token string) *Server {
	return &Server{decks: decks, eval: eval, token: token}
}

// Register adds the routes of the API to mux.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /decks", s.auth(s.handleListDecks))
	mux.HandleFunc("GET /decks/{deck}", s.auth(s.handleShowDeck))
	mux.HandleFunc("GET /decks/{deck}/stats", s.auth(s.handleDeckStats))
	mux.HandleFunc("GET /decks/{deck}/content", s.auth(s.handlePullDeck))
	mux.HandleFunc("DELETE /decks/{deck}", s.auth(s.handleDeleteDeck))
	mux.HandleFunc("POST /decks/{deck}/push", s.auth(s.handlePush))
	mux.HandleFunc("GET /decks/{deck}/next", s.auth(s.handleNext))
	mux.HandleFunc("GET /decks/{deck}/total", s.auth(s.handleDeckTotal))
	mux.HandleFunc("POST /decks/{deck}/cards/review", s.auth(s.handleReview))
	mux.HandleFunc("POST /decks/{deck}/cards/evaluate", s.auth(s.handleEvaluate))
	mux.HandleFunc("POST /decks/{deck}/reset", s.auth(s.handleReset))
	mux.HandleFunc("GET /activity", s.auth(s.handleActivity))
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.token == "" || r.Header.Get("Authorization") != "Bearer "+s.token {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		if deck := r.PathValue("deck"); deck != "" && !flash.ValidDeckName(deck) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid deck name"})
			return
		}
		next(w, r)
	}
}

const maxDeckBytes = 10 << 20

func fail(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func (s *Server) handlePush(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxDeckBytes))
	if err != nil {
		fail(w, http.StatusBadRequest, "read body: "+err.Error())
		return
	}
	n, err := s.decks.Push(r.PathValue("deck"), body, false)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.As(err, &flash.DeckError{}) {
			status = http.StatusBadRequest
		}
		fail(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"synced": n})
}

// reply writes v, or the error of the call that produced it.
func reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleNext(w http.ResponseWriter, r *http.Request) {
	n, err := s.decks.Next(r.PathValue("deck"))
	reply(w, n, err)
}

func (s *Server) handleDeckTotal(w http.ResponseWriter, r *http.Request) {
	info, err := s.decks.Info(r.PathValue("deck"))
	reply(w, map[string]int{"total": info.Total}, err)
}

func (s *Server) handleShowDeck(w http.ResponseWriter, r *http.Request) {
	info, err := s.decks.Info(r.PathValue("deck"))
	reply(w, info, err)
}

func (s *Server) handleReview(w http.ResponseWriter, r *http.Request) {
	var req ReviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, "decode body: "+err.Error())
		return
	}
	db, err := s.decks.DB(r.PathValue("deck"))
	if err != nil {
		reply(w, nil, err)
		return
	}
	sr, err := db.SubmitReview(req.CardID, req.Correct, req.Accuracy, req.KeywordsScore)
	reply(w, NewReviewResponse(sr), err)
}

func (s *Server) handleReset(w http.ResponseWriter, r *http.Request) {
	reply(w, map[string]bool{"reset": true}, s.decks.Reset(r.PathValue("deck")))
}

func (s *Server) handleDeleteDeck(w http.ResponseWriter, r *http.Request) {
	reply(w, map[string]bool{"deleted": true}, s.decks.Delete(r.PathValue("deck")))
}

func (s *Server) handleListDecks(w http.ResponseWriter, _ *http.Request) {
	items, err := s.decks.List()
	reply(w, items, err)
}

func (s *Server) handleDeckStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.decks.Stats(r.PathValue("deck"))
	reply(w, stats, err)
}

func (s *Server) handlePullDeck(w http.ResponseWriter, r *http.Request) {
	body, err := s.decks.Content(r.PathValue("deck"))
	if os.IsNotExist(err) {
		fail(w, http.StatusNotFound, "deck not found")
		return
	}
	if err != nil {
		reply(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write(body)
}

func (s *Server) handleActivity(w http.ResponseWriter, _ *http.Request) {
	days, err := s.decks.Activity()
	reply(w, days, err)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type evaluateRequest struct {
	CardID    int64   `json:"card_id"`
	Answer    string  `json:"answer"`
	Threshold float64 `json:"threshold"`
}

type evaluateResponse struct {
	Correct         bool      `json:"correct"`
	Accuracy        float64   `json:"accuracy"`
	KeywordsScore   float64   `json:"keywords_score"`
	Phase           string    `json:"phase"`
	ReshowInSession bool      `json:"reshow_in_session"`
	NextDue         time.Time `json:"next_due"`
}

func (s *Server) handleEvaluate(w http.ResponseWriter, r *http.Request) {
	deck := r.PathValue("deck")
	var req evaluateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "decode body: " + err.Error()})
		return
	}

	db, err := s.decks.DB(deck)
	if err != nil {
		reply(w, nil, err)
		return
	}
	card, err := db.GetCard(req.CardID)
	if err != nil {
		fail(w, http.StatusNotFound, "card not found")
		return
	}

	cfg := s.eval
	if req.Threshold > 0 {
		cfg.Threshold = req.Threshold
	}
	result, err := flash.NewEvaluator(cfg).Grade(r.Context(), card.Concept, card.Reference, req.Answer)
	if err != nil {
		fail(w, http.StatusInternalServerError, "eval: "+err.Error())
		return
	}
	sr, err := db.SubmitReview(card.ID, result.Correct, result.Accuracy, result.KeywordsScore)
	if err != nil {
		fail(w, http.StatusInternalServerError, "submit review: "+err.Error())
		return
	}

	writeJSON(w, http.StatusOK, evaluateResponse{
		Correct:         result.Correct,
		Accuracy:        result.Accuracy,
		KeywordsScore:   result.KeywordsScore,
		Phase:           sr.Phase.String(),
		ReshowInSession: sr.InSession,
		NextDue:         sr.NextDue,
	})
}
