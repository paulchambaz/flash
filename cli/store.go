package main

// store is the card state backend: a local SQLite DB or a remote server.
type store interface {
	next(deck string) (nextCard, error)
	submitReview(cardID int64, correct bool, accuracy, keywordsScore float64) (schedResult, error)
	close() error
}
