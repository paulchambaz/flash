package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	mathml "github.com/filippo-agent/goldmark-mathml"

	"flash/web"
)

// webRoutes adds the browser UI at the root. It has no authentication of its
// own: the reverse proxy must protect everything but the API.
//
// The API owns /decks and /activity, which CLI and Android clients rely on: no
// page may live there. Each route is registered on its own, with no catch-all,
// so the API behaves the same with or without the UI.
func (s *flashServer) webRoutes(mux *http.ServeMux) {
	// Browsers resend basic auth on their own, so refuse cross-origin posts.
	protect := http.NewCrossOriginProtection()
	handle := func(pattern string, h http.Handler) {
		mux.Handle(pattern, protect.Handler(s.withPrefs(h)))
	}
	page := func(pattern string, h http.HandlerFunc) { handle(pattern, h) }

	page("GET /{$}", s.webDecks)
	page("GET /stats", s.webStats)
	page("GET /settings", s.webSettings)
	page("POST /settings", s.webSaveSettings)
	page("POST /upload", s.webUpload)
	page("GET /study/{deck}", s.webDeck(s.webStudy))
	page("POST /study/{deck}/answer", s.webDeck(s.webAnswer))
	page("POST /manage/{deck}/reset", s.webDeck(s.webReset))
	page("POST /manage/{deck}/delete", s.webDeck(s.webDelete))
	handle("GET /assets/", http.StripPrefix("/assets/", http.FileServerFS(web.Assets())))
	handle("GET /assets/temml/", http.StripPrefix("/assets/temml/", http.FileServerFS(mathml.Assets())))
}

// Preferences live in cookies, so each browser has its own, like each phone.
const (
	cookieTheme     = "flash_theme"
	cookieAccent    = "flash_accent"
	cookieThreshold = "flash_threshold"
)

// parsePrefs reads preferences from cookies or a form, ignoring bad values.
func (s *flashServer) parsePrefs(value func(string) string) web.Prefs {
	p := web.Prefs{Theme: web.DefaultTheme, Accent: web.DefaultAccent, Threshold: s.evalCfg.threshold}
	switch v := value(cookieTheme); v {
	case "light", "dark", "black":
		p.Theme = v
	}
	if v, err := strconv.Atoi(value(cookieAccent)); err == nil && v >= 0 && v < web.Accents {
		p.Accent = v
	}
	if v, err := strconv.ParseFloat(value(cookieThreshold), 64); err == nil && v >= 0 && v <= 1 {
		p.Threshold = v
	}
	return p
}

func (s *flashServer) prefs(r *http.Request) web.Prefs {
	return s.parsePrefs(func(name string) string {
		c, err := r.Cookie(name)
		if err != nil {
			return ""
		}
		return c.Value
	})
}

func (s *flashServer) withPrefs(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(web.WithPrefs(r.Context(), s.prefs(r))))
	})
}

func (s *flashServer) webSettings(w http.ResponseWriter, r *http.Request) {
	render(w, r, http.StatusOK, web.Settings())
}

func (s *flashServer) webSaveSettings(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	p := s.parsePrefs(func(name string) string {
		return r.PostFormValue(strings.TrimPrefix(name, "flash_"))
	})
	for name, value := range map[string]string{
		cookieTheme:     p.Theme,
		cookieAccent:    strconv.Itoa(p.Accent),
		cookieThreshold: strconv.FormatFloat(p.Threshold, 'f', 2, 64),
	} {
		http.SetCookie(w, &http.Cookie{
			Name: name, Value: value, Path: "/", MaxAge: 365 * 24 * 3600,
			HttpOnly: true, SameSite: http.SameSiteLaxMode,
		})
	}
	http.Redirect(w, r, "/settings", http.StatusSeeOther)
}

func render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := c.Render(r.Context(), w); err != nil {
		log.Printf("web: render: %v", err)
	}
}

func webError(w http.ResponseWriter, r *http.Request, status int, err error) {
	render(w, r, status, web.Message("Error", "Error: "+err.Error()))
}

// webDeck only lets existing decks through: opening an unknown one would
// create an empty database.
func (s *flashServer) webDeck(next func(http.ResponseWriter, *http.Request, string, *DB)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deck := r.PathValue("deck")
		if !validDeckName(deck) || !s.deckExists(deck) {
			webError(w, r, http.StatusNotFound, errors.New("deck not found"))
			return
		}
		db, err := s.getDB(deck)
		if err != nil {
			webError(w, r, http.StatusInternalServerError, err)
			return
		}
		next(w, r, deck, db)
	}
}

func (s *flashServer) renderDecks(w http.ResponseWriter, r *http.Request, status int, message string) {
	decks, err := s.deckSummaries()
	if err != nil {
		webError(w, r, http.StatusInternalServerError, err)
		return
	}
	render(w, r, status, web.Decks(decks, message))
}

func (s *flashServer) webDecks(w http.ResponseWriter, r *http.Request) {
	s.renderDecks(w, r, http.StatusOK, "")
}

func (s *flashServer) webUpload(w http.ResponseWriter, r *http.Request) {
	fail := func(message string) { s.renderDecks(w, r, http.StatusBadRequest, message) }

	r.Body = http.MaxBytesReader(w, r.Body, maxDeckBytes)
	file, header, err := r.FormFile("deck")
	if err != nil {
		fail("Upload failed: " + err.Error())
		return
	}
	defer file.Close()

	deck := deckNameFromPath(header.Filename)
	if filepath.Ext(header.Filename) != ".md" || !validDeckName(deck) {
		fail("The deck must be a .md file with a plain name.")
		return
	}
	body, err := io.ReadAll(file)
	if err != nil {
		fail("Upload failed: " + err.Error())
		return
	}
	// requireCards: an empty or wrong file would delete every card of the deck.
	if _, err := s.pushDeck(deck, body, true); err != nil {
		fail(err.Error())
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *flashServer) webReset(w http.ResponseWriter, r *http.Request, deck string, db *DB) {
	if err := db.resetDeck(deck); err != nil {
		webError(w, r, http.StatusInternalServerError, err)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *flashServer) webDelete(w http.ResponseWriter, r *http.Request, deck string, _ *DB) {
	if err := s.deleteDeck(deck); err != nil {
		webError(w, r, http.StatusInternalServerError, err)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *flashServer) webStudy(w http.ResponseWriter, r *http.Request, deck string, db *DB) {
	n, err := db.next(deck)
	if err != nil {
		webError(w, r, http.StatusInternalServerError, err)
		return
	}
	if n.Card == nil {
		render(w, r, http.StatusOK, web.Message(deck, "Deck is empty."))
		return
	}
	c := n.Counts
	q := web.Question{
		Deck:    deck,
		CardID:  n.Card.ID,
		Reps:    n.Card.Reps,
		Concept: n.Card.Concept,
		Counts:  []web.Count{{N: c.New, Label: "new"}, {N: c.Learning, Label: "learning"}, {N: c.Due, Label: "due"}},
		Early:   n.Source == sourceEarly,
		Stage:   n.Card.Phase.String(),
	}
	if acquiring(*n.Card) {
		q.Criterion = n.Criterion
		q.Step = n.Card.Step
	}
	render(w, r, http.StatusOK, web.Study(q))
}

// webAnswer grades an answer. The form carries the card's review count, so the
// same question can never be recorded twice.
func (s *flashServer) webAnswer(w http.ResponseWriter, r *http.Request, deck string, db *DB) {
	// htmx keeps the form, and the typed answer, and shows the message in it.
	fail := func(message string) {
		w.Header().Set("HX-Retarget", "#answer-error")
		w.Header().Set("HX-Reswap", "innerHTML")
		render(w, r, http.StatusOK, templ.Raw(templ.EscapeString(message)))
	}

	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	id, errID := strconv.ParseInt(r.PostFormValue("card_id"), 10, 64)
	reps, errReps := strconv.Atoi(r.PostFormValue("reps"))
	answer := strings.TrimSpace(r.PostFormValue("answer"))
	if errID != nil || errReps != nil || answer == "" {
		fail("Write an answer first.")
		return
	}

	// current reports whether the card is still the one that was asked.
	current := func() (CardState, bool) {
		card, err := db.getCard(id)
		return card, err == nil && card.Deck == deck && card.Reps == reps
	}
	card, ok := current()
	if !ok {
		render(w, r, http.StatusOK, web.Stale(deck))
		return
	}

	cfg := s.evalCfg
	cfg.threshold = s.prefs(r).Threshold
	result, err := newEvaluator(cfg).evaluate(card.Concept, card.Reference, answer)
	if err != nil {
		log.Printf("web: eval: %v", err)
		fail("Could not grade: " + err.Error())
		return
	}

	s.answerMu.Lock()
	defer s.answerMu.Unlock()
	if _, ok := current(); !ok {
		render(w, r, http.StatusOK, web.Stale(deck))
		return
	}
	sr, err := db.submitReview(id, result.correct, result.accuracy, result.keywordsScore)
	if err != nil {
		fail("Could not save the review: " + err.Error())
		return
	}

	reference, err := renderReference(card.Reference, answer, cfg.threshold)
	if err != nil {
		log.Printf("web: render reference: %v", err)
		reference = templ.EscapeString(card.Reference)
	}
	note := "next review in " + formatInterval(sr.intervalDays)
	if sr.inSession {
		note = fmt.Sprintf("again in ~%d cards", minLag)
	}
	render(w, r, http.StatusOK, web.Result(web.Verdict{
		Deck:      deck,
		Concept:   card.Concept,
		Correct:   result.correct,
		Note:      note,
		Answer:    answer,
		Reference: reference,
	}))
}

// deckSummaries gathers the figures shown for each deck.
func (s *flashServer) deckSummaries() ([]web.Deck, error) {
	items, err := s.listDecks()
	if err != nil {
		return nil, err
	}
	decks := make([]web.Deck, 0, len(items))
	for _, item := range items {
		db, err := s.getDB(item.Name)
		if err != nil {
			return nil, err
		}
		st, err := db.deckStats(item.Name)
		if err != nil {
			return nil, err
		}
		d := web.Deck{
			Name: item.Name, Total: st.Total, New: st.New, Learning: st.Learning, Due: st.Due,
			ReviewCount: st.ReviewCount, SuccessRate: st.SuccessRate, Stability: st.AvgStability,
		}
		if st.LastReview != nil {
			d.LastReview = formatDate(*st.LastReview)
		}
		decks = append(decks, d)
	}
	return decks, nil
}

func (s *flashServer) webStats(w http.ResponseWriter, r *http.Request) {
	decks, err := s.deckSummaries()
	if err != nil {
		webError(w, r, http.StatusInternalServerError, err)
		return
	}

	activity, err := s.activity()
	if err != nil {
		webError(w, r, http.StatusInternalServerError, err)
		return
	}
	days := make([]web.Day, len(activity))
	for i, a := range activity {
		days[i] = web.Day{Date: a.Date, Done: a.Done, Due: a.Due}
		if a.Done > 0 {
			// 1..4 by the share of that day's cards that were reviewed.
			days[i].Level = (4*a.Done + a.Due - 1) / a.Due
		}
	}
	render(w, r, http.StatusOK, web.Stats(decks, days, monthLabels(days)))
}

// monthLabels names each week column in which a month starts.
func monthLabels(days []web.Day) []string {
	labels := make([]string, (len(days)+6)/7)
	for i, d := range days {
		date, err := time.Parse("2006-01-02", d.Date)
		if err == nil && date.Day() == 1 {
			labels[i/7] = date.Format("Jan")
		}
	}
	return labels
}

// deckExists reports whether the deck has a database on disk.
func (s *flashServer) deckExists(deck string) bool {
	_, err := os.Stat(filepath.Join(s.dataDir, deck+".db"))
	return !errors.Is(err, fs.ErrNotExist)
}
