package server

import (
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"
)

// shape lists the key paths of a JSON value.
func shape(prefix string, v any, out *[]string) {
	switch v := v.(type) {
	case map[string]any:
		for k, child := range v {
			shape(prefix+"."+k, child, out)
		}
	case []any:
		if len(v) > 0 {
			shape(prefix+"[]", v[0], out)
		}
	default:
		*out = append(*out, prefix)
	}
}

// The Android app and older CLIs depend on these exact field names.
func TestAPIShape(t *testing.T) {
	srv, _ := newTestFlashServer(t)
	check := func(method, path, body, want string) {
		t.Helper()
		resp := do(t, authRequest(t, method, srv.URL+path, []byte(body), "application/json"))
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatalf("%s %s: %v: %s", method, path, err, raw)
		}
		var got []string
		shape("", v, &got)
		slices.Sort(got)
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%s %s:\n got %s\nwant %s", method, path, s, want)
		}
	}
	check("POST", "/decks/d/push", "Q\nA\n", ".synced")
	check("GET", "/decks", "", "[].due [].name [].total")
	check("GET", "/decks/d", "", ".due .last_review .total")
	check("GET", "/decks/d/next", "", ".card.Concept .card.Deck .card.Difficulty .card.DueDate .card.Fails .card.ID .card.Lapses .card.LastReview .card.LastTurn .card.Phase .card.Reference .card.Reps .card.Stability .card.Step .counts.due .counts.learning .counts.new .counts.working .counts.working_max .criterion .source")
	check("GET", "/decks/d/total", "", ".total")
	check("POST", "/decks/d/cards/review", `{"card_id":1,"correct":true,"accuracy":1,"keywords_score":1}`, ".difficulty .interval_days .next_due .phase .reshow_in_session .stability")
	check("GET", "/decks/d", "", ".due .last_review .total")
	check("GET", "/decks/d/stats", "", ".AvgStability .Due .LastReview .Learning .New .ReviewCount .SuccessRate .Total")
	check("GET", "/activity", "", "[].date [].done [].due")
	check("POST", "/decks/d/reset", "", ".reset")
	check("DELETE", "/decks/d", "", ".deleted")
}
