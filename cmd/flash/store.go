package main

import "github.com/paulchambaz/flash"

// store is the card state backend: a local SQLite DB or a remote server.
type store interface {
	Next(deck string) (flash.Next, error)
	SubmitReview(cardID int64, correct bool, accuracy, keywordsScore float64) (flash.Schedule, error)
	Close() error
}
