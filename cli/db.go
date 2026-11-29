package main

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type DB struct {
	conn     *sql.DB
	defaults params           // from flash.cfg; deck front matter overrides them
	now      func() time.Time // injectable clock for tests
}

type CardState struct {
	ID         int64
	Deck       string
	Concept    string
	Reference  string
	Phase      phase
	Step       int     // successes so far in the current acquisition run
	Fails      int     // failures before graduation (difficulty evidence)
	Stability  float64 // days (review phase)
	Difficulty float64 // 1..10 (review phase)
	Reps       int
	Lapses     int
	LastTurn   int64 // deck turn at which the card was last answered
	LastReview *time.Time
	DueDate    *time.Time
}

type Review struct {
	CardID          int64
	ReviewedAt      time.Time
	KeywordsScore   float64
	Accuracy        float64
	Correct         bool
	Phase           phase // phase before the answer
	Grade           grade
	Retrievability  float64 // predicted R at answer time (review phase), else -1
	StabilityBefore float64
	StabilityAfter  float64
	IntervalDays    float64
}

func openDB(path string, defaults params) (*DB, error) {
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	if _, err := conn.Exec("PRAGMA journal_mode=WAL"); err != nil {
		return nil, fmt.Errorf("wal mode: %w", err)
	}
	// One connection: keeps :memory: databases shared and serialises writes.
	conn.SetMaxOpenConns(1)
	db := &DB{conn: conn, defaults: defaults.withDefaults(), now: time.Now}
	return db, db.migrate()
}

func (db *DB) close() error { return db.conn.Close() }

func (db *DB) migrate() error {
	if _, err := db.conn.Exec(`
		CREATE TABLE IF NOT EXISTS cards (
			id          INTEGER PRIMARY KEY AUTOINCREMENT,
			deck        TEXT    NOT NULL,
			concept     TEXT    NOT NULL,
			reference   TEXT    NOT NULL,
			stability   REAL    NOT NULL DEFAULT 0,
			difficulty  REAL    NOT NULL DEFAULT 0,
			reps        INTEGER NOT NULL DEFAULT 0,
			lapses      INTEGER NOT NULL DEFAULT 0,
			last_review DATETIME,
			due_date    DATETIME,
			UNIQUE(deck, concept)
		);
		CREATE TABLE IF NOT EXISTS reviews (
			id               INTEGER PRIMARY KEY AUTOINCREMENT,
			card_id          INTEGER NOT NULL REFERENCES cards(id),
			reviewed_at      DATETIME NOT NULL,
			keywords_score   REAL NOT NULL,
			accuracy         REAL NOT NULL,
			correct          BOOLEAN NOT NULL,
			stability_before REAL NOT NULL,
			stability_after  REAL NOT NULL,
			interval_days    REAL NOT NULL
		);
		CREATE TABLE IF NOT EXISTS schema_version (
			version INTEGER PRIMARY KEY
		);
		CREATE TABLE IF NOT EXISTS deck_settings (
			deck  TEXT NOT NULL,
			key   TEXT NOT NULL,
			value TEXT NOT NULL,
			PRIMARY KEY (deck, key)
		);
		CREATE TABLE IF NOT EXISTS deck_state (
			deck TEXT PRIMARY KEY,
			turn INTEGER NOT NULL DEFAULT 0
		);
	`); err != nil {
		return err
	}

	for _, col := range []struct{ table, def string }{
		{"cards", "ref_hash TEXT NOT NULL DEFAULT ''"},
		{"cards", "phase INTEGER NOT NULL DEFAULT 0"},
		{"cards", "step INTEGER NOT NULL DEFAULT 0"},
		{"cards", "fails INTEGER NOT NULL DEFAULT 0"},
		{"cards", "last_turn INTEGER NOT NULL DEFAULT 0"},
		{"reviews", "phase INTEGER NOT NULL DEFAULT -1"},
		{"reviews", "grade INTEGER NOT NULL DEFAULT 0"},
		{"reviews", "retrievability REAL NOT NULL DEFAULT -1"},
	} {
		if err := db.addColumn(col.table, col.def); err != nil {
			return err
		}
	}

	var version int
	db.conn.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_version`).Scan(&version)

	steps := []func() error{db.migrateV1, db.migrateV2, db.migrateV3}
	for i := version; i < len(steps); i++ {
		if err := steps[i](); err != nil {
			return fmt.Errorf("migrate v%d: %w", i+1, err)
		}
		if _, err := db.conn.Exec(`INSERT OR IGNORE INTO schema_version VALUES (?)`, i+1); err != nil {
			return err
		}
	}
	return nil
}

func (db *DB) addColumn(table, def string) error {
	_, err := db.conn.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + def)
	if err != nil && !strings.Contains(err.Error(), "duplicate column name") {
		return err
	}
	return nil
}

// migrateV1 converts legacy FSRS stability (days, > 1) to minutes.
func (db *DB) migrateV1() error {
	const maxMin = 7 * 24 * 60.0
	return db.rescaleStability(`stability > 1.0`, func(s float64) float64 {
		return math.Max(1, math.Min(maxMin, s*24*60))
	})
}

// migrateV2 converts log-scale [0,1] stability to half-life minutes (10080^s).
func (db *DB) migrateV2() error {
	const pace = 7 * 24 * 60.0
	return db.rescaleStability(`stability > 0 AND stability < 1.0`, func(s float64) float64 {
		return math.Max(1, math.Min(pace, math.Pow(pace, s)))
	})
}

// migrateV3 moves to the two-regime model. Reviewed cards become review cards
// (half-life minutes → stability days, prior difficulty), the others new.
// Due dates are kept, so nothing is lost or suddenly due.
func (db *DB) migrateV3() error {
	if _, err := db.conn.Exec(`
		UPDATE cards SET phase = ?, step = 0, fails = 0,
		       stability = MAX(stability / 1440.0, 0.04), difficulty = ?
		WHERE reps > 0`, phaseReview, defaultParams().Difficulty); err != nil {
		return err
	}
	_, err := db.conn.Exec(`
		UPDATE cards SET phase = ?, step = 0, fails = 0, stability = 0, difficulty = 0
		WHERE reps = 0`, phaseNew)
	return err
}

func (db *DB) rescaleStability(where string, f func(float64) float64) error {
	rows, err := db.conn.Query(`SELECT id, stability FROM cards WHERE ` + where)
	if err != nil {
		return err
	}
	type row struct {
		id   int64
		stab float64
	}
	var cards []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.stab); err != nil {
			rows.Close()
			return err
		}
		cards = append(cards, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, c := range cards {
		if _, err := db.conn.Exec(`UPDATE cards SET stability = ? WHERE id = ?`, f(c.stab), c.id); err != nil {
			return err
		}
	}
	return nil
}

func refHash(reference string) string {
	sum := sha256.Sum256([]byte(reference))
	return fmt.Sprintf("%x", sum)[:16]
}

const resetCardSQL = `phase = 0, step = 0, fails = 0, stability = 0, difficulty = 0,
	reps = 0, lapses = 0, last_turn = 0, last_review = NULL, due_date = NULL`

func (db *DB) syncCards(deck string, cards []Card) error {
	incoming := make(map[string]Card, len(cards))
	for _, c := range cards {
		incoming[c.Concept] = c
	}

	rows, err := db.conn.Query(`SELECT id, concept, ref_hash FROM cards WHERE deck = ?`, deck)
	if err != nil {
		return err
	}
	type existing struct {
		id   int64
		hash string
	}
	inDB := make(map[string]existing)
	for rows.Next() {
		var e existing
		var concept string
		if err := rows.Scan(&e.id, &concept, &e.hash); err != nil {
			rows.Close()
			return err
		}
		inDB[concept] = e
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for concept, e := range inDB {
		if _, ok := incoming[concept]; !ok {
			if _, err := db.conn.Exec(`DELETE FROM reviews WHERE card_id = ?`, e.id); err != nil {
				return err
			}
			if _, err := db.conn.Exec(`DELETE FROM cards WHERE id = ?`, e.id); err != nil {
				return err
			}
		}
	}

	for _, c := range cards {
		h := refHash(c.Reference)
		if e, ok := inDB[c.Concept]; !ok {
			if _, err := db.conn.Exec(
				`INSERT INTO cards (deck, concept, reference, ref_hash) VALUES (?, ?, ?, ?)`,
				deck, c.Concept, c.Reference, h,
			); err != nil {
				return err
			}
		} else if e.hash != h {
			if _, err := db.conn.Exec(`DELETE FROM reviews WHERE card_id = ?`, e.id); err != nil {
				return err
			}
			if _, err := db.conn.Exec(`UPDATE cards SET reference = ?, ref_hash = ?, `+resetCardSQL+` WHERE id = ?`,
				c.Reference, h, e.id); err != nil {
				return err
			}
		}
	}
	return nil
}

// saveSettings replaces the deck's front-matter settings. They are validated
// first, so a bad deck header is reported at sync time.
func (db *DB) saveSettings(deck string, settings map[string]string) error {
	if _, err := db.defaults.apply(settings); err != nil {
		return err
	}
	if _, err := db.conn.Exec(`DELETE FROM deck_settings WHERE deck = ?`, deck); err != nil {
		return err
	}
	for k, v := range settings {
		if _, err := db.conn.Exec(`INSERT INTO deck_settings (deck, key, value) VALUES (?, ?, ?)`,
			deck, strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)); err != nil {
			return err
		}
	}
	return nil
}

// deckParams returns the defaults overridden by the deck's settings.
func (db *DB) deckParams(deck string) (params, error) {
	rows, err := db.conn.Query(`SELECT key, value FROM deck_settings WHERE deck = ?`, deck)
	if err != nil {
		return params{}, err
	}
	defer rows.Close()
	settings := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return params{}, err
		}
		settings[k] = v
	}
	if err := rows.Err(); err != nil {
		return params{}, err
	}
	return db.defaults.apply(settings)
}

const cardColumns = `id, deck, concept, reference, phase, step, fails, stability, difficulty,
	reps, lapses, last_turn, last_review, due_date`

type rowScanner interface{ Scan(dest ...any) error }

func scanCard(r rowScanner) (CardState, error) {
	var c CardState
	var lastReview, dueDate sql.NullString
	if err := r.Scan(&c.ID, &c.Deck, &c.Concept, &c.Reference, &c.Phase, &c.Step, &c.Fails,
		&c.Stability, &c.Difficulty, &c.Reps, &c.Lapses, &c.LastTurn, &lastReview, &dueDate); err != nil {
		return CardState{}, err
	}
	var err error
	if c.LastReview, err = scanNullTime(lastReview); err != nil {
		return CardState{}, err
	}
	if c.DueDate, err = scanNullTime(dueDate); err != nil {
		return CardState{}, err
	}
	return c, nil
}

func (db *DB) queryCards(query string, args ...any) ([]CardState, error) {
	rows, err := db.conn.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CardState
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (db *DB) deckCards(deck string) ([]CardState, error) {
	return db.queryCards(`SELECT `+cardColumns+` FROM cards WHERE deck = ? ORDER BY id`, deck)
}

// dueCards lists cards that are new or due now (any phase).
func (db *DB) dueCards(deck string) ([]CardState, error) {
	return db.queryCards(`
		SELECT `+cardColumns+` FROM cards
		WHERE deck = ? AND (due_date IS NULL OR due_date <= ?)
		ORDER BY CASE WHEN due_date IS NULL THEN 1 ELSE 0 END, due_date ASC, id ASC
	`, deck, db.now().UTC())
}

func (db *DB) getCard(id int64) (CardState, error) {
	return scanCard(db.conn.QueryRow(`SELECT `+cardColumns+` FROM cards WHERE id = ?`, id))
}

func (db *DB) deckTurn(deck string) (int64, error) {
	var turn int64
	err := db.conn.QueryRow(`SELECT turn FROM deck_state WHERE deck = ?`, deck).Scan(&turn)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return turn, err
}

// next picks the card to show now. Card is nil only for an empty deck.
func (db *DB) next(deck string) (nextCard, error) {
	cards, err := db.deckCards(deck)
	if err != nil {
		return nextCard{}, err
	}
	p, err := db.deckParams(deck)
	if err != nil {
		return nextCard{}, err
	}
	turn, err := db.deckTurn(deck)
	if err != nil {
		return nextCard{}, err
	}
	now := db.now().UTC()
	out := nextCard{Counts: countCards(cards, now, p), Criterion: p.Criterion}
	if i, src := pickNext(cards, turn, now, p); i >= 0 {
		out.Card = &cards[i]
		out.Source = src
	}
	return out, nil
}

func (db *DB) submitReview(cardID int64, correct bool, accuracy, keywordsScore float64) (schedResult, error) {
	card, err := db.getCard(cardID)
	if err != nil {
		return schedResult{}, fmt.Errorf("get card: %w", err)
	}
	p, err := db.deckParams(card.Deck)
	if err != nil {
		return schedResult{}, fmt.Errorf("deck params: %w", err)
	}

	tx, err := db.conn.Begin()
	if err != nil {
		return schedResult{}, err
	}
	defer tx.Rollback()

	var turn int64
	if err := tx.QueryRow(`
		INSERT INTO deck_state (deck, turn) VALUES (?, 1)
		ON CONFLICT(deck) DO UPDATE SET turn = turn + 1
		RETURNING turn`, card.Deck).Scan(&turn); err != nil {
		return schedResult{}, fmt.Errorf("advance turn: %w", err)
	}

	now := db.now().UTC()
	before := card
	sr := applyAnswer(&card, correct, accuracy, now, turn, p)

	if _, err := tx.Exec(`
		UPDATE cards
		SET phase=?, step=?, fails=?, stability=?, difficulty=?, reps=?, lapses=?,
		    last_turn=?, last_review=?, due_date=?
		WHERE id=?`,
		card.Phase, card.Step, card.Fails, card.Stability, card.Difficulty, card.Reps, card.Lapses,
		card.LastTurn, card.LastReview, card.DueDate, card.ID); err != nil {
		return schedResult{}, fmt.Errorf("update card: %w", err)
	}
	if err := addReview(tx, Review{
		CardID:          cardID,
		ReviewedAt:      now,
		KeywordsScore:   keywordsScore,
		Accuracy:        accuracy,
		Correct:         correct,
		Phase:           before.Phase,
		Grade:           sr.grade,
		Retrievability:  sr.retrievability,
		StabilityBefore: before.Stability,
		StabilityAfter:  card.Stability,
		IntervalDays:    sr.intervalDays,
	}); err != nil {
		return schedResult{}, fmt.Errorf("add review: %w", err)
	}
	return sr, tx.Commit()
}

func addReview(tx *sql.Tx, r Review) error {
	_, err := tx.Exec(`
		INSERT INTO reviews
			(card_id, reviewed_at, keywords_score, accuracy, correct, phase, grade,
			 retrievability, stability_before, stability_after, interval_days)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, r.CardID, r.ReviewedAt, r.KeywordsScore, r.Accuracy, r.Correct, r.Phase, r.Grade,
		r.Retrievability, r.StabilityBefore, r.StabilityAfter, r.IntervalDays)
	return err
}

func (db *DB) resetDeck(deck string) error {
	if _, err := db.conn.Exec(`
		DELETE FROM reviews WHERE card_id IN (SELECT id FROM cards WHERE deck = ?)
	`, deck); err != nil {
		return err
	}
	if _, err := db.conn.Exec(`DELETE FROM deck_state WHERE deck = ?`, deck); err != nil {
		return err
	}
	_, err := db.conn.Exec(`UPDATE cards SET `+resetCardSQL+` WHERE deck = ?`, deck)
	return err
}

func (db *DB) deckTotal(deck string) (int, error) {
	var n int
	err := db.conn.QueryRow(`SELECT COUNT(*) FROM cards WHERE deck = ?`, deck).Scan(&n)
	return n, err
}

// dueCount: cards that are new or due now.
func (db *DB) dueCount(deck string) (int, error) {
	var n int
	err := db.conn.QueryRow(`
		SELECT COUNT(*) FROM cards
		WHERE deck = ? AND (due_date IS NULL OR due_date <= ?)
	`, deck, db.now().UTC()).Scan(&n)
	return n, err
}

func scanNullTime(s sql.NullString) (*time.Time, error) {
	if !s.Valid {
		return nil, nil
	}
	for _, f := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05 -0700 MST",
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
	} {
		if t, err := time.Parse(f, s.String); err == nil {
			return &t, nil
		}
	}
	return nil, fmt.Errorf("cannot parse time: %q", s.String)
}

func (db *DB) lastReviewTime(deck string) (*time.Time, error) {
	var s sql.NullString
	err := db.conn.QueryRow(`
		SELECT MAX(r.reviewed_at) FROM reviews r
		JOIN cards c ON c.id = r.card_id
		WHERE c.deck = ?
	`, deck).Scan(&s)
	if err != nil {
		return nil, err
	}
	return scanNullTime(s)
}

type DeckStats struct {
	Total        int
	New          int
	Learning     int
	Due          int
	SuccessRate  float64
	ReviewCount  int
	AvgStability float64 // days, over cards in long-term review
	LastReview   *time.Time
}

func (db *DB) deckStats(deck string) (DeckStats, error) {
	var s DeckStats

	row := db.conn.QueryRow(`
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN phase = ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN phase IN (?, ?) THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN due_date IS NULL OR due_date <= ? THEN 1 ELSE 0 END), 0),
			AVG(CASE WHEN phase = ? THEN stability ELSE NULL END)
		FROM cards WHERE deck = ?
	`, phaseNew, phaseLearning, phaseRelearning, db.now().UTC(), phaseReview, deck)
	var avgStab sql.NullFloat64
	if err := row.Scan(&s.Total, &s.New, &s.Learning, &s.Due, &avgStab); err != nil {
		return DeckStats{}, err
	}
	if avgStab.Valid {
		s.AvgStability = avgStab.Float64
	}

	row = db.conn.QueryRow(`
		SELECT COUNT(*), SUM(CASE WHEN correct THEN 1 ELSE 0 END)
		FROM (
			SELECT r.correct FROM reviews r
			JOIN cards c ON c.id = r.card_id
			WHERE c.deck = ?
			ORDER BY r.reviewed_at DESC
			LIMIT 30
		)
	`, deck)
	var total, correct sql.NullInt64
	if err := row.Scan(&total, &correct); err != nil {
		return DeckStats{}, err
	}
	if total.Valid && total.Int64 > 0 {
		s.ReviewCount = int(total.Int64)
		s.SuccessRate = float64(correct.Int64) / float64(total.Int64)
	}

	var err error
	s.LastReview, err = db.lastReviewTime(deck)
	if err != nil {
		return DeckStats{}, err
	}
	return s, nil
}

type ReviewEntry struct {
	CardID       int64
	ReviewedAt   time.Time
	IntervalDays float64
}

func (db *DB) allReviews() ([]ReviewEntry, error) {
	rows, err := db.conn.Query(
		`SELECT card_id, reviewed_at, interval_days FROM reviews ORDER BY card_id, reviewed_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReviewEntry
	for rows.Next() {
		var e ReviewEntry
		var ts sql.NullString
		if err := rows.Scan(&e.CardID, &ts, &e.IntervalDays); err != nil {
			return nil, err
		}
		t, err := scanNullTime(ts)
		if err != nil || t == nil {
			continue
		}
		e.ReviewedAt = *t
		out = append(out, e)
	}
	return out, rows.Err()
}
