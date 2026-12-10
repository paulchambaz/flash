package flash

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

var BoldRe = regexp.MustCompile(`\*\*(.+?)\*\*`)
var nonWordRe = regexp.MustCompile(`[^\w\s]`)

// EvalConfig points to the Ollama server judging the meaning of answers.
type EvalConfig struct {
	OllamaURL string
	Username  string
	Password  string
	Model     string
	Threshold float64
}

type EvalResult struct {
	KeywordsScore float64
	Accuracy      float64
	Correct       bool
	LatencyMs     int64
}

// Grader judges a typed answer against the reference of a card.
type Grader interface {
	Grade(ctx context.Context, concept, reference, answer string) (EvalResult, error)
}

// Evaluator is the Grader: fuzzy matching of the keywords, and Ollama for meaning.
type Evaluator struct {
	cfg    EvalConfig
	client *http.Client
}

// NewEvaluator returns an evaluator with its own HTTP client.
func NewEvaluator(cfg EvalConfig) *Evaluator {
	return &Evaluator{cfg: cfg, client: &http.Client{Timeout: 30 * time.Second}}
}

func (e *Evaluator) Grade(ctx context.Context, concept, referenceMD, userAnswer string) (EvalResult, error) {
	if sameLetters(stripBold(referenceMD), userAnswer) {
		return EvalResult{KeywordsScore: 1, Accuracy: 1, Correct: true}, nil
	}

	ks := keywordsScore(referenceMD, userAnswer)

	start := time.Now()
	acc, err := e.llmAccuracy(ctx, concept, stripBold(referenceMD), userAnswer)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return EvalResult{}, err
	}

	return EvalResult{
		KeywordsScore: ks,
		Accuracy:      acc,
		Correct:       ks >= e.cfg.Threshold && acc >= e.cfg.Threshold,
		LatencyMs:     latency,
	}, nil
}

// keywordsScore returns the minimum partial-ratio match across all **bold**
// keywords in the reference. Mirrors Python's fuzzy_keywords_score logic.
func keywordsScore(referenceMD, userAnswer string) float64 {
	matches := BoldRe.FindAllStringSubmatch(referenceMD, -1)
	if len(matches) == 0 {
		return 1.0
	}
	normAnswer := NormalizeText(userAnswer)
	min := 1.0
	for _, m := range matches {
		s := PartialRatio(NormalizeText(m[1]), normAnswer)
		if s < min {
			min = s
		}
	}
	return min
}

var lettersRe = regexp.MustCompile(`[^a-z ]+`)

// sameLetters reports whether both texts are identical once reduced to [a-z ].
func sameLetters(a, b string) bool {
	return reduceLetters(a) != "" && reduceLetters(a) == reduceLetters(b)
}

func reduceLetters(s string) string {
	s = strings.ToLower(s)
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)))
	s, _, _ = transform.String(t, s)
	return strings.Join(strings.Fields(lettersRe.ReplaceAllString(s, " ")), " ")
}

func stripBold(md string) string {
	return BoldRe.ReplaceAllString(md, "$1")
}

func NormalizeText(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)))
	result, _, _ := transform.String(t, s)
	return nonWordRe.ReplaceAllString(result, " ")
}

// PartialRatio returns the best similarity of `short` against any same-length
// window of `long`, matching Python rapidfuzz fuzz.partial_ratio.
func PartialRatio(short, long string) float64 {
	rs := []rune(short)
	rl := []rune(long)
	ls, ll := len(rs), len(rl)

	if ls == 0 {
		return 1.0
	}
	if ls >= ll {
		return levenshteinSim(rs, rl)
	}

	best := 0.0
	for i := range ll - ls + 1 {
		if s := levenshteinSim(rs, rl[i:i+ls]); s > best {
			best = s
		}
	}
	return best
}

// levenshteinSim returns 1 - normalised edit distance.
func levenshteinSim(a, b []rune) float64 {
	la, lb := len(a), len(b)
	if la == 0 && lb == 0 {
		return 1.0
	}

	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(curr[j-1]+1, min(prev[j]+1, prev[j-1]+cost))
		}
		prev, curr = curr, prev
	}

	maxLen := max(la, lb)
	return 1.0 - float64(prev[lb])/float64(maxLen)
}

// llmQuestion is asked of a decision model (d3): the probability of "true" is
// the accuracy of the answer.
var llmQuestion = map[string]any{
	"same": map[string]any{
		"type": "noul",
		"instructions": "The state holds a flashcard concept, its reference answer and a student's answer. " +
			"Does the student's answer mean the same as the reference answer? " +
			"Tolerate spelling mistakes, ignore style and length.",
		"criteria": map[string]string{
			"true":  "The student's answer means the same as the reference answer.",
			"false": "The student's answer is wrong, off-topic or says something different.",
		},
	},
}

// llmAccuracy asks the decision model at OllamaURL (POST /v1/systemone) how
// likely the answer is correct, as a probability between 0 and 1.
func (e *Evaluator) llmAccuracy(ctx context.Context, concept, referencePlain, userAnswer string) (float64, error) {
	payload := map[string]any{
		"model": e.cfg.Model,
		"state": fmt.Sprintf(
			"Concept: %s\nReference: %s\nStudent answer: %s",
			concept, referencePlain, userAnswer,
		),
		"questions": llmQuestion,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", e.cfg.OllamaURL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(e.cfg.Username, e.cfg.Password)

	resp, err := e.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("ollama: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("ollama status %d", resp.StatusCode)
	}

	raw, _ := io.ReadAll(resp.Body)
	var apiResp struct {
		Answers map[string]struct {
			Noul *float64 `json:"noul"`
		} `json:"answers"`
	}
	if err := json.Unmarshal(raw, &apiResp); err != nil {
		return 0, fmt.Errorf("decode response: %w", err)
	}
	same, ok := apiResp.Answers["same"]
	if !ok || same.Noul == nil {
		return 0, fmt.Errorf("decode accuracy: no answer for the question in %.200s", raw)
	}

	return max(0.0, min(1.0, *same.Noul)), nil
}

// Threshold is the score a keyword needs to count as found.
func (e *Evaluator) Threshold() float64 { return e.cfg.Threshold }
