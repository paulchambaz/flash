package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/paulchambaz/flash"
	"github.com/paulchambaz/flash/server"
)

type remoteStore struct {
	baseURL string
	deck    string
	token   string
	client  *http.Client
}

func newRemoteStore(host, deck, token string, port int) *remoteStore {
	host = strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://")
	if !strings.ContainsRune(host, ':') {
		host = fmt.Sprintf("%s:%d", host, port)
	}
	return &remoteStore{
		baseURL: "https://" + host,
		deck:    deck,
		token:   token,
		client:  &http.Client{Timeout: 15 * time.Second},
	}
}

func (r *remoteStore) Next(_ string) (flash.Next, error) {
	resp, err := r.do("GET", "/decks/"+r.deck+"/next", nil, "")
	if err != nil {
		return flash.Next{}, err
	}
	defer resp.Body.Close()
	var n flash.Next
	return n, json.NewDecoder(resp.Body).Decode(&n)
}

func (r *remoteStore) deckTotal(_ string) (int, error) {
	resp, err := r.do("GET", "/decks/"+r.deck+"/total", nil, "")
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	var res struct {
		Total int `json:"total"`
	}
	return res.Total, json.NewDecoder(resp.Body).Decode(&res)
}

func (r *remoteStore) SubmitReview(cardID int64, correct bool, accuracy, keywordsScore float64) (flash.Schedule, error) {
	body, err := json.Marshal(server.ReviewRequest{
		CardID:        cardID,
		Correct:       correct,
		Accuracy:      accuracy,
		KeywordsScore: keywordsScore,
	})
	if err != nil {
		return flash.Schedule{}, err
	}

	resp, err := r.do("POST", "/decks/"+r.deck+"/cards/review", bytes.NewReader(body), "application/json")
	if err != nil {
		return flash.Schedule{}, err
	}
	defer resp.Body.Close()

	var rr server.ReviewResponse
	if err := json.NewDecoder(resp.Body).Decode(&rr); err != nil {
		return flash.Schedule{}, err
	}
	return rr.Schedule(), nil
}

func (r *remoteStore) Close() error { return nil }

func (r *remoteStore) activity() ([]flash.DayActivity, error) {
	resp, err := r.do("GET", "/activity", nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out []flash.DayActivity
	return out, json.NewDecoder(resp.Body).Decode(&out)
}

func (r *remoteStore) deleteDeck() error {
	resp, err := r.do("DELETE", "/decks/"+r.deck, nil, "")
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func (r *remoteStore) showDeck() (flash.DeckInfo, error) {
	resp, err := r.do("GET", "/decks/"+r.deck, nil, "")
	if err != nil {
		return flash.DeckInfo{}, err
	}
	defer resp.Body.Close()
	var res flash.DeckInfo
	return res, json.NewDecoder(resp.Body).Decode(&res)
}

func (r *remoteStore) listDecks() ([]flash.DeckListItem, error) {
	resp, err := r.do("GET", "/decks", nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var items []flash.DeckListItem
	return items, json.NewDecoder(resp.Body).Decode(&items)
}

func (r *remoteStore) deckStats() (flash.DeckStats, error) {
	resp, err := r.do("GET", "/decks/"+r.deck+"/stats", nil, "")
	if err != nil {
		return flash.DeckStats{}, err
	}
	defer resp.Body.Close()
	var s flash.DeckStats
	return s, json.NewDecoder(resp.Body).Decode(&s)
}

func (r *remoteStore) pullDeck() ([]byte, error) {
	resp, err := r.do("GET", "/decks/"+r.deck+"/content", nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}

// pushDeck uploads local deck content to the server.
func (r *remoteStore) pushDeck(content []byte) error {
	resp, err := r.do("POST", "/decks/"+r.deck+"/push", bytes.NewReader(content), "text/plain")
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// resetDeck resets all card states on the server for this deck.
func (r *remoteStore) resetDeck() error {
	resp, err := r.do("POST", "/decks/"+r.deck+"/reset", nil, "")
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func (r *remoteStore) do(method, path string, body io.Reader, contentType string) (*http.Response, error) {
	req, err := http.NewRequest(method, r.baseURL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request %s %s: %w", method, path, err)
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		return nil, fmt.Errorf("server %d: %s", resp.StatusCode, e.Error)
	}
	return resp, nil
}
