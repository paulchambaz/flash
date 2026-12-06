package flash

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

type Card struct {
	Concept   string
	Reference string
}

// ParseDeck returns the cards of a deck, ignoring its front matter.
func ParseDeck(path string) ([]Card, error) {
	cards, _, err := ParseDeckFile(path)
	return cards, err
}

// ParseDeckFile parses a deck: an optional front matter with per-deck settings,
// then cards separated by blank lines (first line = concept, rest = reference).
//
//	---
//	retention: 0.9
//	working_set: 4
//	---
func ParseDeckFile(path string) ([]Card, map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	var cards []Card
	var block []string
	settings := map[string]string{}

	flush := func() {
		if len(block) >= 2 {
			concept := strings.TrimSpace(block[0])
			ref := strings.TrimSpace(strings.Join(block[1:], "\n"))
			if concept != "" && ref != "" {
				cards = append(cards, Card{Concept: concept, Reference: ref})
			}
		}
		block = nil
	}

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1<<20)
	lineNo := 0
	inFront, seenContent := false, false
	for scanner.Scan() {
		line := scanner.Text()
		lineNo++
		trimmed := strings.TrimSpace(line)

		if !seenContent && !inFront && trimmed == "---" {
			inFront = true
			seenContent = true
			continue
		}
		if inFront {
			if trimmed == "---" {
				inFront = false
				continue
			}
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			key, value, ok := strings.Cut(trimmed, ":")
			if !ok {
				return nil, nil, fmt.Errorf("%s:%d: front matter: want \"key: value\", got %q", path, lineNo, trimmed)
			}
			settings[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(value)
			continue
		}

		if trimmed == "" {
			flush()
		} else {
			seenContent = true
			block = append(block, line)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, nil, err
	}
	if inFront {
		return nil, nil, fmt.Errorf("%s: front matter not closed by ---", path)
	}
	flush()

	if _, err := DefaultParams().Apply(settings); err != nil {
		return nil, nil, fmt.Errorf("%s: front matter: %w", path, err)
	}
	return cards, settings, nil
}
