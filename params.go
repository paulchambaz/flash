package flash

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Params are the per-deck preferences. Defaults come from flash.cfg and can be
// overridden by the deck's front matter.
type Params struct {
	Retention       float64 // target probability of recall when a card comes back
	WorkingSet      int     // max new cards being learned at the same time
	Criterion       int     // spaced successes needed to validate a new card
	MaxIntervalDays float64 // longest review interval
	Difficulty      float64 // prior difficulty of the deck, D ∈ [1, 10]
}

func DefaultParams() Params {
	return Params{
		Retention:       0.90,
		WorkingSet:      4,
		Criterion:       3,
		MaxIntervalDays: 90,
		Difficulty:      5,
	}
}

// paramKeys lists the accepted keys, for error messages.
var paramKeys = []string{"retention", "working_set", "criterion", "max_interval", "difficulty"}

// withDefaults fills zero fields, so a zero-value params is usable.
func (p Params) withDefaults() Params {
	d := DefaultParams()
	if p.Retention == 0 {
		p.Retention = d.Retention
	}
	if p.WorkingSet == 0 {
		p.WorkingSet = d.WorkingSet
	}
	if p.Criterion == 0 {
		p.Criterion = d.Criterion
	}
	if p.MaxIntervalDays == 0 {
		p.MaxIntervalDays = d.MaxIntervalDays
	}
	if p.Difficulty == 0 {
		p.Difficulty = d.Difficulty
	}
	return p
}

// Set applies one key=value setting, validating its range.
func (p *Params) Set(key, value string) error {
	key = strings.ToLower(strings.TrimSpace(key))
	value = strings.TrimSpace(value)
	switch key {
	case "retention":
		f, err := strconv.ParseFloat(value, 64)
		if err != nil || f < 0.70 || f > 0.97 {
			return fmt.Errorf("retention: want a number in [0.70, 0.97], got %q", value)
		}
		p.Retention = f
	case "working_set":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 10 {
			return fmt.Errorf("working_set: want an integer in [1, 10], got %q", value)
		}
		p.WorkingSet = n
	case "criterion":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 4 {
			return fmt.Errorf("criterion: want an integer in [1, 4], got %q", value)
		}
		p.Criterion = n
	case "max_interval":
		d, err := ParseDuration(value)
		if err != nil || d < 24*time.Hour {
			return fmt.Errorf("max_interval: want a duration of at least 1d (e.g. 90d, 6mo), got %q", value)
		}
		p.MaxIntervalDays = d.Hours() / 24
	case "difficulty":
		switch strings.ToLower(value) {
		case "easy":
			p.Difficulty = 3
		case "medium":
			p.Difficulty = 5
		case "hard":
			p.Difficulty = 7
		default:
			f, err := strconv.ParseFloat(value, 64)
			if err != nil || f < 1 || f > 10 {
				return fmt.Errorf("difficulty: want easy, medium, hard or a number in [1, 10], got %q", value)
			}
			p.Difficulty = f
		}
	default:
		return fmt.Errorf("unknown setting %q (want one of %s)", key, strings.Join(paramKeys, ", "))
	}
	return nil
}

// Apply applies a set of settings in a stable order.
func (p Params) Apply(settings map[string]string) (Params, error) {
	keys := make([]string, 0, len(settings))
	for k := range settings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := p.Set(k, settings[k]); err != nil {
			return p, err
		}
	}
	return p, nil
}

// ParseDuration extends time.ParseDuration with 'd', 'w', 'mo', and 'y' units.
func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if strings.HasSuffix(s, "y") {
		n, err := strconv.ParseFloat(strings.TrimSuffix(s, "y"), 64)
		if err != nil {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		return time.Duration(n * float64(365*24*time.Hour)), nil
	}
	if strings.HasSuffix(s, "mo") {
		n, err := strconv.ParseFloat(strings.TrimSuffix(s, "mo"), 64)
		if err != nil {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		return time.Duration(n * float64(30*24*time.Hour)), nil
	}
	if strings.HasSuffix(s, "w") {
		n, err := strconv.ParseFloat(strings.TrimSuffix(s, "w"), 64)
		if err != nil {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		return time.Duration(n * float64(7*24*time.Hour)), nil
	}
	if strings.HasSuffix(s, "d") {
		n, err := strconv.ParseFloat(strings.TrimSuffix(s, "d"), 64)
		if err != nil {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		return time.Duration(n * float64(24*time.Hour)), nil
	}
	return time.ParseDuration(s)
}
