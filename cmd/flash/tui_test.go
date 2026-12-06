package main

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/paulchambaz/flash"
)

func TestFormatDateToday(t *testing.T) {
	now := time.Now()
	got := formatDate(now)
	if got != "today" {
		t.Errorf("formatDate(now) = %q, want %q", got, "today")
	}
}

func TestFormatDateTomorrow(t *testing.T) {
	tomorrow := time.Now().Add(24 * time.Hour)
	got := formatDate(tomorrow)
	if got != "tomorrow" {
		t.Errorf("formatDate(tomorrow) = %q, want %q", got, "tomorrow")
	}
}

func TestFormatDateThisYear(t *testing.T) {
	// Use a fixed date guaranteed to be this year and not today/tomorrow
	now := time.Now()
	target := time.Date(now.Year(), time.January, 15, 12, 0, 0, 0, time.Local)
	if target.YearDay() == now.YearDay() || target.YearDay() == now.YearDay()+1 {
		target = time.Date(now.Year(), time.December, 20, 12, 0, 0, 0, time.Local)
	}
	got := formatDate(target)
	if strings.Contains(got, string(rune('0'+target.Year()/1000))) {
		// should NOT contain year for same-year dates
		t.Errorf("same-year formatDate should not contain year: %q", got)
	}
	if !strings.Contains(got, enMonths[target.Month()]) {
		t.Errorf("formatDate = %q, expected month %q", got, enMonths[target.Month()])
	}
}

func TestFormatDateOtherYear(t *testing.T) {
	future := time.Date(2030, time.March, 5, 0, 0, 0, 0, time.Local)
	got := formatDate(future)
	if !strings.Contains(got, "2030") {
		t.Errorf("formatDate other year = %q, want year 2030", got)
	}
	if !strings.Contains(got, "March") {
		t.Errorf("formatDate = %q, want month 'March'", got)
	}
}

func TestRenderBoldMD(t *testing.T) {
	tests := []struct {
		in      string
		wantSub string // must be present in output
		noSub   string // must NOT be present in output
	}{
		{"**photosynthèse**", "photosynthèse", "**"},
		{"normal text", "normal text", ""},
		{"**a** and **b**", "and", "**"},
	}
	for _, tt := range tests {
		got := renderBoldMD(tt.in)
		if tt.wantSub != "" && !strings.Contains(got, tt.wantSub) {
			t.Errorf("renderBoldMD(%q) = %q, want substring %q", tt.in, got, tt.wantSub)
		}
		if tt.noSub != "" && strings.Contains(got, tt.noSub) {
			t.Errorf("renderBoldMD(%q) = %q, should not contain %q", tt.in, got, tt.noSub)
		}
	}
}

func TestRenderBoldMDEvalFound(t *testing.T) {
	ref := "La **photosynthèse** convertit la lumière."
	answer := "photosynthèse"
	got := renderBoldMDEval(ref, answer, 0.7)
	if strings.Contains(got, "**") {
		t.Errorf("renderBoldMDEval should remove ** markers, got %q", got)
	}
	if !strings.Contains(got, "photosynthèse") {
		t.Errorf("renderBoldMDEval should contain keyword text, got %q", got)
	}
}

func TestRenderBoldMDEvalMissing(t *testing.T) {
	ref := "La **photosynthèse** est importante."
	answer := "rien de pertinent"
	got := renderBoldMDEval(ref, answer, 0.7)
	if strings.Contains(got, "**") {
		t.Errorf("renderBoldMDEval should remove ** markers, got %q", got)
	}
}

func TestAnsiWordWrapNoop(t *testing.T) {
	s := "short"
	got := ansiWordWrap(s, 80)
	if got != s {
		t.Errorf("ansiWordWrap short string = %q, want %q", got, s)
	}
}

func TestAnsiWordWrapWraps(t *testing.T) {
	s := "word1 word2 word3 word4 word5"
	got := ansiWordWrap(s, 12)
	lines := strings.Split(got, "\n")
	if len(lines) < 2 {
		t.Errorf("ansiWordWrap did not wrap: %q", got)
	}
}

func TestAnsiWordWrapPreservesNewlines(t *testing.T) {
	s := "line one\nline two"
	got := ansiWordWrap(s, 80)
	if !strings.Contains(got, "\n") {
		t.Errorf("ansiWordWrap should preserve existing newlines: %q", got)
	}
}

func TestAnsiWordWrapZeroWidth(t *testing.T) {
	s := "some text"
	got := ansiWordWrap(s, 0)
	if got != s {
		t.Errorf("ansiWordWrap with width=0 should return unchanged: %q", got)
	}
}

func TestWrapLineEmpty(t *testing.T) {
	got := wrapLine("", 40)
	if got != "" {
		t.Errorf("wrapLine empty = %q, want %q", got, "")
	}
}

func renderModel(w, h int, state uiState) model {
	card := &flash.CardState{ID: 1, Concept: "Photosynthesis", Reference: "Plants turn **light** into **sugar** using chlorophyll, water and carbon dioxide, releasing oxygen as a by-product."}
	m := newModel("bio", flash.Next{Card: card, Counts: flash.Counts{New: 3, Learning: 4, Due: 12}}, &flash.Evaluator{}, nil)
	m.width, m.height = w, h
	m.textarea.SetWidth(m.column() - 4)
	m.textarea.SetHeight(m.wantInput())
	m.state = state
	if state == stateResult {
		m.result = &flash.EvalResult{Correct: true, Accuracy: 0.9}
		m.sched = &flash.Schedule{NextDue: time.Now().Add(48 * time.Hour)}
	}
	return m
}

func TestColumnBounds(t *testing.T) {
	for _, c := range []struct{ w, want int }{{200, maxColumn}, {80, 72}, {60, 56}, {44, 40}, {30, 30}} {
		if got := renderModel(c.w, 24, stateQuestion).column(); got != c.want {
			t.Errorf("column(width=%d) = %d, want %d", c.w, got, c.want)
		}
	}
}

func TestViewFitsTerminal(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {120, 40}, {50, 20}} {
		for _, st := range []uiState{stateQuestion, stateEvaluating, stateResult} {
			m := renderModel(size[0], size[1], st)
			out := m.View()
			if w := lipgloss.Width(out); w > size[0] {
				t.Errorf("%dx%d state %d: width %d overflows", size[0], size[1], st, w)
			}
			if h := lipgloss.Height(out); h > size[1] {
				t.Errorf("%dx%d state %d: height %d overflows", size[0], size[1], st, h)
			}
			if !strings.Contains(out, "Photosynthesis") {
				t.Errorf("%dx%d state %d: concept missing", size[0], size[1], st)
			}
		}
	}
}

func TestResultShowsVerdictBeforeReference(t *testing.T) {
	out := renderModel(100, 40, stateResult).View()
	v, r := strings.Index(out, "CORRECT"), strings.Index(out, "chlorophyll")
	if v < 0 || r < 0 || v > r {
		t.Errorf("verdict at %d should come before reference at %d", v, r)
	}
	if !strings.Contains(out, "next review in") {
		t.Error("next review date missing")
	}
}

func TestEarlyReviewNotice(t *testing.T) {
	m := renderModel(100, 40, stateQuestion)
	m.cur.Source = flash.SourceEarly
	if !strings.Contains(m.View(), "early review") {
		t.Error("early review notice missing")
	}
}

func TestInputGrowsWithText(t *testing.T) {
	m := renderModel(80, 40, stateQuestion)
	empty := m.wantInput()
	m.textarea.SetValue(strings.Repeat("word ", 80))
	if grown := m.wantInput(); grown <= empty || grown > m.maxInput() {
		t.Errorf("height %d -> %d, want growth within [%d, %d]", empty, grown, empty, m.maxInput())
	}
	m.textarea.SetValue(strings.Repeat("line\n", 30))
	if m.wantInput() != m.maxInput() {
		t.Errorf("long answer should cap at %d, got %d", m.maxInput(), m.wantInput())
	}
}

func TestResultShowsYourAnswerBeforeReference(t *testing.T) {
	m := renderModel(100, 40, stateResult)
	m.textarea.SetValue("light makes sugar")
	out := m.View()
	y, r := strings.Index(out, "You"), strings.Index(out, "Reference")
	if y < 0 || r < 0 || y > r || !strings.Contains(out, "light makes sugar") {
		t.Errorf("want You (%d) before Reference (%d) with the answer shown", y, r)
	}
}

func TestMissedBadge(t *testing.T) {
	m := renderModel(100, 40, stateResult)
	m.result.Correct = false
	m.sched = &flash.Schedule{InSession: true}
	out := m.View()
	if !strings.Contains(out, "MISSED") || !strings.Contains(out, "again in ~2 cards") {
		t.Errorf("missing badge or retry note:\n%s", out)
	}
}

func TestStage(t *testing.T) {
	cases := []struct {
		c    flash.CardState
		want string
	}{
		{flash.CardState{Phase: flash.PhaseNew}, "new"},
		{flash.CardState{Phase: flash.PhaseLearning, Step: 1}, "learning [#--]"},
		{flash.CardState{Phase: flash.PhaseLearning, Step: 2}, "learning [##-]"},
		{flash.CardState{Phase: flash.PhaseRelearning, Step: 1}, "relearning [#--]"},
		{flash.CardState{Phase: flash.PhaseReview}, "review"},
	}
	for _, c := range cases {
		if got := stage(c.c, 3); got != c.want {
			t.Errorf("stage(%+v) = %q, want %q", c.c, got, c.want)
		}
	}
}

func TestHeaderShowsWorkingSet(t *testing.T) {
	m := renderModel(100, 40, stateQuestion)
	m.cur.Counts.Working, m.cur.Counts.WorkingMax = 3, 4
	if !strings.Contains(m.View(), "working 3/4") {
		t.Error("working set missing from header")
	}
}

func TestFormatInterval(t *testing.T) {
	cases := map[float64]string{0.0007: "1 min", 0.007: "10 min", 0.25: "6 h", 1: "1 day", 3: "3 days", 90: "3 months"}
	for d, want := range cases {
		if got := formatInterval(d); got != want {
			t.Errorf("formatInterval(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestViewIsASCIIOutsideBorder(t *testing.T) {
	for _, st := range []uiState{stateQuestion, stateEvaluating, stateResult} {
		out := ansiEscRe.ReplaceAllString(renderModel(80, 24, st).View(), "")
		for _, r := range out {
			if r > 127 && !(r >= 0x2500 && r <= 0x257F) {
				t.Errorf("state %d: non-ASCII %q in view", st, r)
			}
		}
	}
}
