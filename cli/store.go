package main

// store is the card state backend: a local SQLite DB or a remote server.
type store interface {
	Next(deck string) (Next, error)
	SubmitReview(cardID int64, correct bool, accuracy, keywordsScore float64) (Schedule, error)
	Close() error
}
