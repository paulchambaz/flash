package flash

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func newTestDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(":memory:", DefaultParams())
	if err != nil {
		t.Fatalf("openDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestMigrateIdempotent(t *testing.T) {
	db := newTestDB(t)
	if err := db.migrate(); err != nil {
		t.Errorf("second migrate() = %v", err)
	}
}

func TestSyncCardsInsert(t *testing.T) {
	db := newTestDB(t)
	cards := []Card{
		{Concept: "A", Reference: "Ref A"},
		{Concept: "B", Reference: "Ref B"},
	}
	if err := db.Sync("deck", cards); err != nil {
		t.Fatal(err)
	}
	n, err := db.Total("deck")
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("deckTotal = %d, want 2", n)
	}
}

func TestSyncCardsDeleteRemoved(t *testing.T) {
	db := newTestDB(t)
	cards := []Card{
		{Concept: "A", Reference: "Ref A"},
		{Concept: "B", Reference: "Ref B"},
	}
	if err := db.Sync("deck", cards); err != nil {
		t.Fatal(err)
	}

	// Remove B
	if err := db.Sync("deck", cards[:1]); err != nil {
		t.Fatal(err)
	}
	n, _ := db.Total("deck")
	if n != 1 {
		t.Errorf("deckTotal after delete = %d, want 1", n)
	}
}

func TestSyncCardsRefHashChange(t *testing.T) {
	db := newTestDB(t)
	if err := db.Sync("deck", []Card{{Concept: "A", Reference: "old"}}); err != nil {
		t.Fatal(err)
	}

	// Submit a review so reps > 0 and due_date is in the future
	due, _ := db.DueCards("deck")
	if len(due) == 0 {
		t.Fatal("expected 1 due card")
	}
	cardID := due[0].ID
	db.SubmitReview(cardID, true, 1.0, 1.0)

	// Verify card is no longer immediately due
	due2, _ := db.DueCards("deck")
	if len(due2) != 0 {
		t.Fatal("card should not be due immediately after review")
	}

	// Modify reference → card should be fully reset and due again
	if err := db.Sync("deck", []Card{{Concept: "A", Reference: "new content"}}); err != nil {
		t.Fatal(err)
	}

	card, err := db.GetCard(cardID)
	if err != nil {
		t.Fatal(err)
	}
	if card.Reference != "new content" {
		t.Errorf("Reference = %q, want %q", card.Reference, "new content")
	}
	if card.Reps != 0 {
		t.Errorf("Reps = %d, want 0 after ref change", card.Reps)
	}
	if card.DueDate != nil {
		t.Errorf("DueDate should be nil after ref change, got %v", card.DueDate)
	}
	if card.LastReview != nil {
		t.Errorf("LastReview should be nil after ref change, got %v", card.LastReview)
	}

	// Card is immediately due again (due_date IS NULL)
	due3, _ := db.DueCards("deck")
	if len(due3) != 1 {
		t.Errorf("expected card to be due again after ref change, got %d due cards", len(due3))
	}
}

func TestDueCards(t *testing.T) {
	db := newTestDB(t)
	if err := db.Sync("deck", []Card{
		{Concept: "A", Reference: "Ref A"},
		{Concept: "B", Reference: "Ref B"},
	}); err != nil {
		t.Fatal(err)
	}

	due, err := db.DueCards("deck")
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 2 {
		t.Errorf("dueCards = %d, want 2 (new cards with NULL due_date are always due)", len(due))
	}
}

func TestSubmitReviewUpdatesCard(t *testing.T) {
	db := newTestDB(t)
	if err := db.Sync("deck", []Card{{Concept: "A", Reference: "Ref A"}}); err != nil {
		t.Fatal(err)
	}
	due, _ := db.DueCards("deck")
	id := due[0].ID

	sr, err := db.SubmitReview(id, true, 1.0, 1.0)
	if err != nil {
		t.Fatalf("submitReview: %v", err)
	}
	if sr.IntervalDays == 0 {
		t.Error("expected non-zero intervalDays")
	}

	card, err := db.GetCard(id)
	if err != nil {
		t.Fatal(err)
	}
	if card.Reps != 1 {
		t.Errorf("Reps = %d, want 1", card.Reps)
	}
	if card.LastReview == nil {
		t.Error("LastReview should not be nil")
	}
	if card.DueDate == nil {
		t.Error("DueDate should not be nil")
	}
}

func TestResetDeck(t *testing.T) {
	db := newTestDB(t)
	if err := db.Sync("deck", []Card{{Concept: "A", Reference: "Ref A"}}); err != nil {
		t.Fatal(err)
	}
	due, _ := db.DueCards("deck")
	db.SubmitReview(due[0].ID, true, 1.0, 1.0)

	if err := db.Reset("deck"); err != nil {
		t.Fatal(err)
	}

	card, _ := db.GetCard(due[0].ID)
	if card.Reps != 0 {
		t.Errorf("Reps after reset = %d, want 0", card.Reps)
	}
	if card.DueDate != nil {
		t.Error("DueDate should be nil after reset")
	}
}

func TestLastReviewTimeScanNullTime(t *testing.T) {
	db := newTestDB(t)
	if err := db.Sync("deck", []Card{{Concept: "A", Reference: "Ref A"}}); err != nil {
		t.Fatal(err)
	}

	// No reviews yet
	lt, err := db.LastReview("deck")
	if err != nil {
		t.Fatalf("lastReviewTime with no reviews: %v", err)
	}
	if lt != nil {
		t.Errorf("expected nil, got %v", lt)
	}

	// Submit a review and check the timestamp
	due, _ := db.DueCards("deck")
	before := time.Now().Add(-time.Second)
	db.SubmitReview(due[0].ID, true, 1.0, 1.0)
	after := time.Now().Add(time.Second)

	lt, err = db.LastReview("deck")
	if err != nil {
		t.Fatalf("lastReviewTime after review: %v", err)
	}
	if lt == nil {
		t.Fatal("expected non-nil lastReviewTime")
	}
	if lt.Before(before) || lt.After(after) {
		t.Errorf("lastReviewTime %v out of expected range [%v, %v]", lt, before, after)
	}
}

func TestDeckStats(t *testing.T) {
	db := newTestDB(t)
	if err := db.Sync("deck", []Card{
		{Concept: "A", Reference: "Ref A"},
		{Concept: "B", Reference: "Ref B"},
	}); err != nil {
		t.Fatal(err)
	}

	stats, err := db.Stats("deck")
	if err != nil {
		t.Fatalf("deckStats: %v", err)
	}
	if stats.Total != 2 {
		t.Errorf("Total = %d, want 2", stats.Total)
	}
	if stats.New != 2 {
		t.Errorf("New = %d, want 2 (no reviews yet)", stats.New)
	}
	if stats.LastReview != nil {
		t.Errorf("LastReview should be nil, got %v", stats.LastReview)
	}

	// Submit a review and check LastReview is populated (validates scanNullTime fix)
	due, _ := db.DueCards("deck")
	db.SubmitReview(due[0].ID, true, 1.0, 1.0)
	db.SubmitReview(due[0].ID, false, 0.3, 0.3)

	stats2, err := db.Stats("deck")
	if err != nil {
		t.Fatalf("deckStats after reviews: %v", err)
	}
	if stats2.LastReview == nil {
		t.Error("LastReview should not be nil after review")
	}
	if stats2.ReviewCount == 0 {
		t.Error("ReviewCount should be > 0")
	}
}

func TestScanNullTimeGoStringFormat(t *testing.T) {
	// Go's time.Time.String() format is what modernc.org/sqlite stores when
	// a time.Time is passed as a query parameter (pre-fix behavior).
	cases := []struct {
		s    string
		want string // expected RFC3339 output
	}{
		{"2026-06-22 09:19:31.069793657 +0000 UTC", "2026-06-22T09:19:31.069793657Z"},
		{"2026-06-22 09:12:41.194191739 +0000 UTC", "2026-06-22T09:12:41.194191739Z"},
		{"2025-12-31 23:59:59 +0000 UTC", "2025-12-31T23:59:59Z"},
	}
	for _, c := range cases {
		ns := sql.NullString{String: c.s, Valid: true}
		got, err := scanNullTime(ns)
		if err != nil {
			t.Errorf("scanNullTime(%q) error: %v", c.s, err)
			continue
		}
		if got == nil {
			t.Errorf("scanNullTime(%q) = nil, want %q", c.s, c.want)
			continue
		}
		if got.UTC().Format(time.RFC3339Nano) != c.want {
			t.Errorf("scanNullTime(%q) = %q, want %q", c.s, got.UTC().Format(time.RFC3339Nano), c.want)
		}
	}

	// NULL → nil, no error
	ns := sql.NullString{Valid: false}
	got, err := scanNullTime(ns)
	if err != nil || got != nil {
		t.Errorf("scanNullTime(NULL) = %v, %v; want nil, nil", got, err)
	}
}

func TestGetCardRoundtrip(t *testing.T) {
	db := newTestDB(t)
	if err := db.Sync("deck", []Card{{Concept: "Q", Reference: "R"}}); err != nil {
		t.Fatal(err)
	}
	due, _ := db.DueCards("deck")
	id := due[0].ID

	card, err := db.GetCard(id)
	if err != nil {
		t.Fatal(err)
	}
	if card.Concept != "Q" {
		t.Errorf("Concept = %q, want %q", card.Concept, "Q")
	}
	if card.Reference != "R" {
		t.Errorf("Reference = %q, want %q", card.Reference, "R")
	}
	if card.Reps != 0 {
		t.Errorf("Reps = %d, want 0", card.Reps)
	}
}

func TestSubmitReviewAdvancesTurnAndPhase(t *testing.T) {
	db := newTestDB(t)
	if err := db.Sync("deck", []Card{{Concept: "A", Reference: "Ref A"}, {Concept: "B", Reference: "Ref B"}}); err != nil {
		t.Fatal(err)
	}
	n, err := db.Next("deck")
	if err != nil || n.Card == nil {
		t.Fatalf("next: %v %+v", err, n)
	}
	if n.Source != SourceNew || n.Card.Concept != "A" {
		t.Errorf("first card = %q (%s), want A (new)", n.Card.Concept, n.Source)
	}
	sr, err := db.SubmitReview(n.Card.ID, false, 0.2, 0.2)
	if err != nil {
		t.Fatal(err)
	}
	if sr.Phase != PhaseLearning || !sr.InSession {
		t.Errorf("failed new card: phase %v inSession %v", sr.Phase, sr.InSession)
	}
	turn, _ := db.deckTurn("deck")
	if turn != 1 {
		t.Errorf("turn = %d, want 1", turn)
	}
	card, _ := db.GetCard(n.Card.ID)
	if card.Fails != 1 || card.LastTurn != 1 || card.Phase != PhaseLearning {
		t.Errorf("card after failure = %+v", card)
	}
	// The failed card waits for other cards: B comes next.
	n2, _ := db.Next("deck")
	if n2.Card.Concept != "B" {
		t.Errorf("next = %q, want B", n2.Card.Concept)
	}
	if n2.Counts.Learning != 1 || n2.Counts.New != 1 {
		t.Errorf("counts = %+v", n2.Counts)
	}
}

func TestDeckSettingsRoundtrip(t *testing.T) {
	db := newTestDB(t)
	if err := db.SaveSettings("deck", map[string]string{"working_set": "6", "retention": "0.85"}); err != nil {
		t.Fatal(err)
	}
	p, err := db.Params("deck")
	if err != nil {
		t.Fatal(err)
	}
	if p.WorkingSet != 6 || p.Retention != 0.85 || p.Criterion != 3 || p.MaxIntervalDays != 90 {
		t.Errorf("params = %+v", p)
	}
	// Removing the front matter goes back to the defaults.
	if err := db.SaveSettings("deck", nil); err != nil {
		t.Fatal(err)
	}
	if p, _ := db.Params("deck"); p != DefaultParams() {
		t.Errorf("params after clear = %+v", p)
	}
	if err := db.SaveSettings("deck", map[string]string{"retention": "3"}); err == nil {
		t.Error("invalid setting should be rejected")
	}
}

func TestResetDeckClearsLearningState(t *testing.T) {
	db := newTestDB(t)
	db.Sync("deck", []Card{{Concept: "A", Reference: "Ref A"}})
	n, _ := db.Next("deck")
	db.SubmitReview(n.Card.ID, true, 1, 1)
	if err := db.Reset("deck"); err != nil {
		t.Fatal(err)
	}
	card, _ := db.GetCard(n.Card.ID)
	if card.Phase != PhaseNew || card.Step != 0 || card.LastTurn != 0 {
		t.Errorf("card after reset = %+v", card)
	}
	if turn, _ := db.deckTurn("deck"); turn != 0 {
		t.Errorf("turn after reset = %d", turn)
	}
}

// An old-schema database (half-life model, minutes) migrates to the
// two-regime model without losing schedules.
func TestMigrateV3FromHalfLifeModel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	due := time.Now().UTC().Add(48 * time.Hour)
	for _, q := range []string{
		`CREATE TABLE cards (id INTEGER PRIMARY KEY AUTOINCREMENT, deck TEXT NOT NULL, concept TEXT NOT NULL,
			reference TEXT NOT NULL, stability REAL NOT NULL DEFAULT 0, difficulty REAL NOT NULL DEFAULT 0.28,
			reps INTEGER NOT NULL DEFAULT 0, lapses INTEGER NOT NULL DEFAULT 0, last_review DATETIME, due_date DATETIME,
			ref_hash TEXT NOT NULL DEFAULT '', UNIQUE(deck, concept))`,
		`CREATE TABLE reviews (id INTEGER PRIMARY KEY AUTOINCREMENT, card_id INTEGER NOT NULL, reviewed_at DATETIME NOT NULL,
			keywords_score REAL NOT NULL, accuracy REAL NOT NULL, correct BOOLEAN NOT NULL,
			stability_before REAL NOT NULL, stability_after REAL NOT NULL, interval_days REAL NOT NULL)`,
		`CREATE TABLE schema_version (version INTEGER PRIMARY KEY)`,
		`INSERT INTO schema_version VALUES (1), (2)`,
		`INSERT INTO cards (deck, concept, reference) VALUES ('deck', 'New', 'r')`,
	} {
		if _, err := conn.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.Exec(`INSERT INTO cards (deck, concept, reference, stability, difficulty, reps, last_review, due_date)
		VALUES ('deck', 'Old', 'r', 2880, 0.3, 4, ?, ?)`, time.Now().UTC(), due); err != nil {
		t.Fatal(err)
	}
	conn.Close()

	db, err := Open(path, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cards, err := db.deckCards("deck")
	if err != nil {
		t.Fatal(err)
	}
	if cards[0].Phase != PhaseNew {
		t.Errorf("unreviewed card phase = %v, want new", cards[0].Phase)
	}
	old := cards[1]
	if old.Phase != PhaseReview || old.Stability != 2 || old.Difficulty != 5 {
		t.Errorf("reviewed card = %+v, want review, S=2 days, D=5", old)
	}
	if old.DueDate == nil || old.DueDate.Sub(due).Abs() > time.Second {
		t.Errorf("due date changed: %v, want %v", old.DueDate, due)
	}
}

// The working set is derived from each card's stored state, so closing and
// reopening the database must give back the same session.
func TestWorkingSetSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deck.db")
	db, err := Open(path, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	var cards []Card
	for _, c := range []string{"A", "B", "C", "D", "E", "F"} {
		cards = append(cards, Card{Concept: c, Reference: "ref " + c})
	}
	if err := db.Sync("deck", cards); err != nil {
		t.Fatal(err)
	}
	// Answer five cards, mixing failures and successes.
	for i := 0; i < 5; i++ {
		n, err := db.Next("deck")
		if err != nil || n.Card == nil {
			t.Fatalf("next: %v", err)
		}
		if _, err := db.SubmitReview(n.Card.ID, i%2 == 1, 0.9, 0.9); err != nil {
			t.Fatal(err)
		}
	}
	before, err := db.Next("deck")
	if err != nil {
		t.Fatal(err)
	}
	turnBefore, _ := db.deckTurn("deck")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db2, err := Open(path, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	after, err := db2.Next("deck")
	if err != nil {
		t.Fatal(err)
	}
	if after.Card == nil || before.Card == nil || after.Card.ID != before.Card.ID || after.Source != before.Source {
		t.Errorf("next card changed across reopen: %+v -> %+v", before, after)
	}
	if after.Counts != before.Counts {
		t.Errorf("counts changed across reopen: %+v -> %+v", before.Counts, after.Counts)
	}
	if after.Counts.Working > after.Counts.WorkingMax {
		t.Errorf("working set %d exceeds max %d", after.Counts.Working, after.Counts.WorkingMax)
	}
	if turn, _ := db2.deckTurn("deck"); turn != turnBefore {
		t.Errorf("turn = %d, want %d", turn, turnBefore)
	}
}
