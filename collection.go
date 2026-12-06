package flash

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Collection is a directory of decks: <name>.md holds the cards as pushed,
// <name>.db their state. It is safe for concurrent use.
type Collection struct {
	dir    string
	params Params // default deck settings
	mu     sync.Mutex
	dbs    map[string]*DB
	record sync.Mutex // makes check-then-record atomic
}

var (
	ErrDeckName = errors.New("invalid deck name")
	// ErrStale: the card was answered or removed since it was asked.
	ErrStale = errors.New("card changed since it was asked")
)

// DeckError is a problem with a submitted deck rather than with the storage.
type DeckError struct{ error }

// DeckInfo is the short description of a deck.
type DeckInfo struct {
	Total      int        `json:"total"`
	Due        int        `json:"due"`
	LastReview *time.Time `json:"last_review"`
}

// DeckListItem is one deck of a collection.
type DeckListItem struct {
	Name  string `json:"name"`
	Total int    `json:"total"`
	Due   int    `json:"due"`
}

// OpenCollection opens dir, creating it if needed.
func OpenCollection(dir string, p Params) (*Collection, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	return &Collection{dir: dir, params: p.withDefaults(), dbs: map[string]*DB{}}, nil
}

// Close closes every open database.
func (c *Collection) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var errs []error
	for name, db := range c.dbs {
		errs = append(errs, db.Close())
		delete(c.dbs, name)
	}
	return errors.Join(errs...)
}

// ValidDeckName rejects names that would escape the data directory.
func ValidDeckName(name string) bool {
	return name != "" && len(name) <= 200 && !strings.HasPrefix(name, ".") &&
		!strings.ContainsAny(name, "/\\\x00")
}

func (c *Collection) path(deck, ext string) string { return filepath.Join(c.dir, deck+ext) }

// Exists reports whether the deck has a database on disk.
func (c *Collection) Exists(deck string) bool {
	if !ValidDeckName(deck) {
		return false
	}
	_, err := os.Stat(c.path(deck, ".db"))
	return !errors.Is(err, fs.ErrNotExist)
}

// DB returns the database of a deck, creating an empty one for an unknown deck.
func (c *Collection) DB(deck string) (*DB, error) {
	if !ValidDeckName(deck) {
		return nil, ErrDeckName
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if db, ok := c.dbs[deck]; ok {
		return db, nil
	}
	db, err := Open(c.path(deck, ".db"), c.params)
	if err != nil {
		return nil, err
	}
	c.dbs[deck] = db
	return db, nil
}

// Push validates a deck file, then stores it and syncs its cards. A file that
// does not parse leaves the previous one untouched. Cards absent from the file
// are deleted, and a card whose reference changed starts over; requireCards
// refuses a file that would empty the deck.
func (c *Collection) Push(deck string, body []byte, requireCards bool) (int, error) {
	if !ValidDeckName(deck) {
		return 0, ErrDeckName
	}
	tmp, err := os.CreateTemp(c.dir, ".push-*")
	if err != nil {
		return 0, fmt.Errorf("write deck: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(body)
	if err := errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return 0, fmt.Errorf("write deck: %w", err)
	}

	cards, settings, err := ParseDeckFile(tmp.Name())
	if err != nil {
		return 0, DeckError{fmt.Errorf("parse deck: %w", err)}
	}
	if _, err := c.params.Apply(settings); err != nil {
		return 0, DeckError{fmt.Errorf("deck settings: %w", err)}
	}
	if requireCards && len(cards) == 0 {
		return 0, DeckError{errors.New("no cards found in this file")}
	}
	if err := os.Rename(tmp.Name(), c.path(deck, ".md")); err != nil {
		return 0, fmt.Errorf("write deck: %w", err)
	}

	db, err := c.DB(deck)
	if err != nil {
		return 0, err
	}
	if err := db.Sync(deck, cards); err != nil {
		return 0, err
	}
	if err := db.SaveSettings(deck, settings); err != nil {
		return 0, fmt.Errorf("deck settings: %w", err)
	}
	return len(cards), nil
}

// Content returns the deck file as last pushed.
func (c *Collection) Content(deck string) ([]byte, error) {
	if !ValidDeckName(deck) {
		return nil, ErrDeckName
	}
	return os.ReadFile(c.path(deck, ".md"))
}

// Delete removes a deck and its progress.
func (c *Collection) Delete(deck string) error {
	if !ValidDeckName(deck) {
		return ErrDeckName
	}
	c.mu.Lock()
	if db, ok := c.dbs[deck]; ok {
		_ = db.Close()
		delete(c.dbs, deck)
	}
	c.mu.Unlock()

	var errs []error
	for _, ext := range []string{".db", ".md"} {
		if err := os.Remove(c.path(deck, ext)); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// names lists the decks that have a database.
func (c *Collection) names() ([]string, error) {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), ".db"); ok && !e.IsDir() {
			names = append(names, name)
		}
	}
	return names, nil
}

// List returns every deck, skipping those that cannot be opened.
func (c *Collection) List() ([]DeckListItem, error) {
	names, err := c.names()
	if err != nil {
		return nil, err
	}
	items := []DeckListItem{}
	for _, name := range names {
		db, err := c.DB(name)
		if err != nil {
			continue
		}
		total, _ := db.Total(name)
		due, _ := db.DueCount(name)
		items = append(items, DeckListItem{Name: name, Total: total, Due: due})
	}
	return items, nil
}

// Info describes one deck.
func (c *Collection) Info(deck string) (DeckInfo, error) {
	db, err := c.DB(deck)
	if err != nil {
		return DeckInfo{}, err
	}
	total, err := db.Total(deck)
	if err != nil {
		return DeckInfo{}, err
	}
	due, err := db.DueCount(deck)
	if err != nil {
		return DeckInfo{}, err
	}
	last, err := db.LastReview(deck)
	if err != nil {
		return DeckInfo{}, err
	}
	return DeckInfo{Total: total, Due: due, LastReview: last}, nil
}

// Next picks the card to show now. Card is nil only for an empty deck.
func (c *Collection) Next(deck string) (Next, error) {
	db, err := c.DB(deck)
	if err != nil {
		return Next{}, err
	}
	return db.Next(deck)
}

// Card returns a card as long as it is still the one that was asked: reps is
// its review count at that time. Otherwise the error is ErrStale.
func (c *Collection) Card(deck string, id int64, reps int) (CardState, error) {
	db, err := c.DB(deck)
	if err != nil {
		return CardState{}, err
	}
	card, err := db.GetCard(id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (card.Deck != deck || card.Reps != reps)) {
		return CardState{}, ErrStale
	}
	return card, err
}

// Record saves a graded answer to the card asked with this review count, so the
// same question can never be recorded twice.
func (c *Collection) Record(deck string, id int64, reps int, r EvalResult) (Schedule, error) {
	c.record.Lock()
	defer c.record.Unlock()
	if _, err := c.Card(deck, id, reps); err != nil {
		return Schedule{}, err
	}
	db, err := c.DB(deck)
	if err != nil {
		return Schedule{}, err
	}
	return db.SubmitReview(id, r.Correct, r.Accuracy, r.KeywordsScore)
}

// Reset forgets the progress of a deck, keeping its cards.
func (c *Collection) Reset(deck string) error {
	db, err := c.DB(deck)
	if err != nil {
		return err
	}
	return db.Reset(deck)
}

// Stats returns the figures of a deck.
func (c *Collection) Stats(deck string) (DeckStats, error) {
	db, err := c.DB(deck)
	if err != nil {
		return DeckStats{}, err
	}
	return db.Stats(deck)
}

// Activity covers the weeks of the current year, over every deck.
func (c *Collection) Activity() ([]DayActivity, error) {
	names, err := c.names()
	if err != nil {
		return nil, err
	}
	var all []ReviewEntry
	for _, name := range names {
		db, err := c.DB(name)
		if err != nil {
			continue
		}
		reviews, err := db.Reviews()
		if err != nil {
			continue
		}
		all = append(all, reviews...)
	}
	return computeActivity(all, 378), nil
}
