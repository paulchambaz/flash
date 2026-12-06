package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type flashServer struct {
	token    string
	dataDir  string
	evalCfg  evalConfig
	params   params // default deck settings
	mu       sync.RWMutex
	dbs      map[string]*DB
	web      bool       // serve the browser UI at /
	answerMu sync.Mutex // makes check-then-record atomic for web answers
}

type reviewRequest struct {
	CardID        int64   `json:"card_id"`
	Correct       bool    `json:"correct"`
	Accuracy      float64 `json:"accuracy"`
	KeywordsScore float64 `json:"keywords_score"`
}

type reviewResponse struct {
	Phase           string    `json:"phase"`
	Stability       float64   `json:"stability"`
	Difficulty      float64   `json:"difficulty"`
	IntervalDays    float64   `json:"interval_days"`
	NextDue         time.Time `json:"next_due"`
	ReshowInSession bool      `json:"reshow_in_session"`
}

func newReviewResponse(sr schedResult) reviewResponse {
	return reviewResponse{
		Phase:           sr.phase.String(),
		Stability:       sr.stability,
		Difficulty:      sr.difficulty,
		IntervalDays:    sr.intervalDays,
		NextDue:         sr.nextDue,
		ReshowInSession: sr.inSession,
	}
}

func (rr reviewResponse) schedResult() schedResult {
	ph := phaseNew
	for _, p := range []phase{phaseLearning, phaseReview, phaseRelearning} {
		if p.String() == rr.Phase {
			ph = p
		}
	}
	return schedResult{
		phase:          ph,
		stability:      rr.Stability,
		difficulty:     rr.Difficulty,
		intervalDays:   rr.IntervalDays,
		nextDue:        rr.NextDue,
		inSession:      rr.ReshowInSession,
		retrievability: -1,
	}
}

func runServe(cfg appConfig) error {
	if cfg.ServeToken == "" {
		return fmt.Errorf("serve_token must be set in flash.cfg or FLASH_SERVE_TOKEN")
	}
	dataDir := cfg.ServeData
	if dataDir == "" {
		dataDir = "."
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}

	s := &flashServer{
		token:   cfg.ServeToken,
		dataDir: dataDir,
		evalCfg: evalConfigFrom(cfg),
		params:  cfg.Params,
		dbs:     make(map[string]*DB),
		web:     cfg.ServeWeb,
	}

	addr := fmt.Sprintf("%s:%d", cfg.ServeHost, cfg.ServePort)
	log.Printf("flash serve on %s  data=%s", addr, dataDir)
	if s.web {
		log.Print("web UI enabled on / without authentication: protect all but /decks and /activity in the reverse proxy")
	}
	return http.ListenAndServe(addr, s.routes())
}

func (s *flashServer) routes() http.Handler {
	mux := http.NewServeMux()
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
	if s.web {
		s.webRoutes(mux)
	}
	return mux
}

func (s *flashServer) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+s.token {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		if deck := r.PathValue("deck"); deck != "" && !validDeckName(deck) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid deck name"})
			return
		}
		next(w, r)
	}
}

// validDeckName rejects names that would escape the data directory.
func validDeckName(name string) bool {
	return name != "" && len(name) <= 200 && !strings.HasPrefix(name, ".") &&
		!strings.ContainsAny(name, "/\\\x00")
}

func (s *flashServer) getDB(deck string) (*DB, error) {
	s.mu.RLock()
	db, ok := s.dbs[deck]
	s.mu.RUnlock()
	if ok {
		return db, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	// Double-check after acquiring write lock
	if db, ok = s.dbs[deck]; ok {
		return db, nil
	}
	dbPath := filepath.Join(s.dataDir, deck+".db")
	db, err := openDB(dbPath, s.params)
	if err != nil {
		return nil, err
	}
	s.dbs[deck] = db
	return db, nil
}

const maxDeckBytes = 10 << 20

// deckError is a problem with the submitted deck rather than with the server.
type deckError struct{ error }

// pushDeck validates a deck file, then stores it and syncs its cards. A file
// that does not parse leaves the previous one untouched.
func (s *flashServer) pushDeck(deck string, body []byte, requireCards bool) (int, error) {
	tmp, err := os.CreateTemp(s.dataDir, ".push-*")
	if err != nil {
		return 0, fmt.Errorf("write deck: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(body)
	if err := errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return 0, fmt.Errorf("write deck: %w", err)
	}

	cards, settings, err := parseDeckFile(tmp.Name())
	if err != nil {
		return 0, deckError{fmt.Errorf("parse deck: %w", err)}
	}
	if _, err := s.params.withDefaults().apply(settings); err != nil {
		return 0, deckError{fmt.Errorf("deck settings: %w", err)}
	}
	if requireCards && len(cards) == 0 {
		return 0, deckError{errors.New("no cards found in this file")}
	}
	if err := os.Rename(tmp.Name(), filepath.Join(s.dataDir, deck+".md")); err != nil {
		return 0, fmt.Errorf("write deck: %w", err)
	}

	db, err := s.getDB(deck)
	if err != nil {
		return 0, err
	}
	if err := db.syncCards(deck, cards); err != nil {
		return 0, err
	}
	if err := db.saveSettings(deck, settings); err != nil {
		return 0, fmt.Errorf("deck settings: %w", err)
	}
	return len(cards), nil
}

func (s *flashServer) handlePush(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxDeckBytes))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "read body: " + err.Error()})
		return
	}
	n, err := s.pushDeck(r.PathValue("deck"), body, false)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.As(err, &deckError{}) {
			status = http.StatusBadRequest
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"synced": n})
}

func (s *flashServer) handleNext(w http.ResponseWriter, r *http.Request) {
	deck := r.PathValue("deck")
	db, err := s.getDB(deck)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	n, err := db.next(deck)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (s *flashServer) handleDeckTotal(w http.ResponseWriter, r *http.Request) {
	deck := r.PathValue("deck")
	db, err := s.getDB(deck)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	n, err := db.deckTotal(deck)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"total": n})
}

func (s *flashServer) handleReview(w http.ResponseWriter, r *http.Request) {
	deck := r.PathValue("deck")
	var req reviewRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "decode body: " + err.Error()})
		return
	}

	db, err := s.getDB(deck)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	sr, err := db.submitReview(req.CardID, req.Correct, req.Accuracy, req.KeywordsScore)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, newReviewResponse(sr))
}

func (s *flashServer) handleReset(w http.ResponseWriter, r *http.Request) {
	deck := r.PathValue("deck")
	db, err := s.getDB(deck)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := db.resetDeck(deck); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"reset": true})
}

type deckShowResponse struct {
	Total      int        `json:"total"`
	Due        int        `json:"due"`
	LastReview *time.Time `json:"last_review"`
}

func (s *flashServer) handleShowDeck(w http.ResponseWriter, r *http.Request) {
	deck := r.PathValue("deck")
	db, err := s.getDB(deck)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	total, err := db.deckTotal(deck)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	due, err := db.dueCount(deck)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	last, err := db.lastReviewTime(deck)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, deckShowResponse{Total: total, Due: due, LastReview: last})
}

func (s *flashServer) deleteDeck(deck string) error {
	s.mu.Lock()
	if db, ok := s.dbs[deck]; ok {
		_ = db.close()
		delete(s.dbs, deck)
	}
	s.mu.Unlock()

	var errs []error
	for _, ext := range []string{".db", ".md"} {
		path := filepath.Join(s.dataDir, deck+ext)
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *flashServer) handleDeleteDeck(w http.ResponseWriter, r *http.Request) {
	if err := s.deleteDeck(r.PathValue("deck")); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

type deckListItem struct {
	Name  string `json:"name"`
	Total int    `json:"total"`
	Due   int    `json:"due"`
}

func (s *flashServer) listDecks() ([]deckListItem, error) {
	entries, err := os.ReadDir(s.dataDir)
	if err != nil {
		return nil, err
	}
	var items []deckListItem
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".db" {
			name := strings.TrimSuffix(e.Name(), ".db")
			db, err := s.getDB(name)
			if err != nil {
				continue
			}
			total, _ := db.deckTotal(name)
			due, _ := db.dueCount(name)
			items = append(items, deckListItem{Name: name, Total: total, Due: due})
		}
	}
	if items == nil {
		items = []deckListItem{}
	}
	return items, nil
}

func (s *flashServer) handleListDecks(w http.ResponseWriter, r *http.Request) {
	items, err := s.listDecks()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *flashServer) handleDeckStats(w http.ResponseWriter, r *http.Request) {
	deck := r.PathValue("deck")
	db, err := s.getDB(deck)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	stats, err := db.deckStats(deck)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *flashServer) handlePullDeck(w http.ResponseWriter, r *http.Request) {
	deck := r.PathValue("deck")
	mdPath := filepath.Join(s.dataDir, deck+".md")
	body, err := os.ReadFile(mdPath)
	if err != nil {
		if os.IsNotExist(err) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "deck not found"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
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

func (s *flashServer) handleEvaluate(w http.ResponseWriter, r *http.Request) {
	deck := r.PathValue("deck")
	var req evaluateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "decode body: " + err.Error()})
		return
	}

	db, err := s.getDB(deck)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	card, err := db.getCard(req.CardID)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "card not found"})
		return
	}

	cfg := s.evalCfg
	if req.Threshold > 0 {
		cfg.threshold = req.Threshold
	}
	ev := newEvaluator(cfg)
	result, err := ev.evaluate(card.Concept, card.Reference, req.Answer)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "eval: " + err.Error()})
		return
	}

	sr, err := db.submitReview(card.ID, result.correct, result.accuracy, result.keywordsScore)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "submit review: " + err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, evaluateResponse{
		Correct:         result.correct,
		Accuracy:        result.accuracy,
		KeywordsScore:   result.keywordsScore,
		Phase:           sr.phase.String(),
		ReshowInSession: sr.inSession,
		NextDue:         sr.nextDue,
	})
}

type DayActivity struct {
	Date string `json:"date"`
	Done int    `json:"done"`
	Due  int    `json:"due"`
}

func computeActivity(reviews []ReviewEntry, days int) []DayActivity {
	cardMap := make(map[int64][]ReviewEntry)
	for _, r := range reviews {
		cardMap[r.CardID] = append(cardMap[r.CardID], r)
	}

	now := time.Now().UTC()
	jan1 := time.Date(now.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
	weekday := int(jan1.Weekday()) // 0=Sun … 6=Sat
	if weekday == 0 {
		weekday = 7 // treat Sunday as 7 so Monday=1 is the anchor
	}
	start := jan1.AddDate(0, 0, 1-weekday) // back to Monday of that week
	out := make([]DayActivity, days)
	for i := range out {
		d := start.AddDate(0, 0, i)
		out[i].Date = d.Format("2006-01-02")
		if d.After(now) {
			continue
		}
		dEnd := d.Add(24 * time.Hour)

		done, missed := 0, 0
		for _, rr := range cardMap {
			reviewedOnD := false
			for _, r := range rr {
				rt := r.ReviewedAt.UTC()
				if !rt.Before(d) && rt.Before(dEnd) {
					reviewedOnD = true
					break
				}
			}
			if reviewedOnD {
				done++
				continue
			}
			var lastBefore *ReviewEntry
			for j := range rr {
				if rr[j].ReviewedAt.UTC().Before(d) {
					lastBefore = &rr[j]
				}
			}
			if lastBefore != nil {
				dueAt := lastBefore.ReviewedAt.UTC().Add(
					time.Duration(float64(24*time.Hour) * lastBefore.IntervalDays))
				if !dueAt.After(dEnd) {
					missed++
				}
			}
		}
		out[i].Done = done
		out[i].Due = done + missed
	}
	return out
}

func (s *flashServer) activity() ([]DayActivity, error) {
	entries, err := os.ReadDir(s.dataDir)
	if err != nil {
		return nil, err
	}
	var all []ReviewEntry
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".db") {
			continue
		}
		deck := strings.TrimSuffix(e.Name(), ".db")
		db, err := s.getDB(deck)
		if err != nil {
			continue
		}
		rr, err := db.allReviews()
		if err != nil {
			continue
		}
		all = append(all, rr...)
	}
	return computeActivity(all, 378), nil
}

func (s *flashServer) handleActivity(w http.ResponseWriter, r *http.Request) {
	days, err := s.activity()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, days)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// deckNameFromPath strips directory and extension: "path/to/deck.md" → "deck"
func deckNameFromPath(s string) string {
	return strings.TrimSuffix(filepath.Base(s), filepath.Ext(s))
}
