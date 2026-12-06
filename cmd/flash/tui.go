package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/paulchambaz/flash"
)

var ansiEscRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

var enMonths = [...]string{"", "January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December"}

type uiState int

const (
	stateQuestion uiState = iota
	stateEvaluating
	stateResult
	stateLoading // fetching the next card
)

type evalDoneMsg struct {
	result flash.EvalResult
	err    error
}

type nextMsg struct {
	next flash.Next
	err  error
}

type model struct {
	deckName string
	cur      flash.Next
	state    uiState
	textarea textarea.Model
	spinner  spinner.Model
	result   *flash.EvalResult
	sched    *flash.Schedule
	err      error
	width    int
	height   int
	ev       *flash.Evaluator
	st       store
}

func newModel(deckName string, first flash.Next, ev *flash.Evaluator, st store) model {
	ta := textarea.New()
	ta.Placeholder = "Your answer..."
	ta.Focus()
	ta.SetWidth(60)
	ta.SetHeight(4)
	ta.CharLimit = 0
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()
	ta.FocusedStyle.Placeholder = lipgloss.NewStyle().Foreground(colorFaint)

	sp := spinner.New()
	sp.Spinner = spinner.Line
	sp.Style = lipgloss.NewStyle().Foreground(colorAccent)

	return model{
		deckName: deckName,
		cur:      first,
		state:    stateQuestion,
		textarea: ta,
		spinner:  sp,
		ev:       ev,
		st:       st,
	}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, m.spinner.Tick)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.textarea.SetWidth(m.column() - 4) // border + padding
		m.textarea.SetHeight(m.wantInput())
		return m, nil

	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}
		switch m.state {
		case stateQuestion:
			return m.updateQuestion(msg)
		case stateResult:
			return m.updateResult(msg)
		}

	case evalDoneMsg:
		m.state = stateResult
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.result = &msg.result
		sr, err := m.st.SubmitReview(m.cur.Card.ID, msg.result.Correct, msg.result.Accuracy, msg.result.KeywordsScore)
		if err != nil {
			m.err = err
			return m, nil
		}
		m.sched = &sr
		return m, nil

	case nextMsg:
		if msg.err != nil || msg.next.Card == nil {
			m.err = msg.err
			if m.err == nil {
				m.err = fmt.Errorf("deck is empty")
			}
			m.state = stateResult
			return m, nil
		}
		m.cur = msg.next
		m.state = stateQuestion
		m.result = nil
		m.sched = nil
		m.err = nil
		m.textarea.Reset()
		m.textarea.Focus()
		return m, textarea.Blink

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	}

	if m.state == stateQuestion {
		var cmd tea.Cmd
		m.textarea, cmd = m.textarea.Update(msg)
		return m, cmd
	}

	return m, nil
}

func (m model) updateQuestion(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.Type == tea.KeyEnter {
		answer := strings.TrimSpace(m.textarea.Value())
		if answer == "" {
			return m, nil
		}
		card := m.cur.Card
		m.state = stateEvaluating
		return m, tea.Batch(m.spinner.Tick, m.doEvaluate(card.Concept, card.Reference, answer))
	}
	var cmd tea.Cmd
	m.textarea, cmd = m.textarea.Update(msg)
	m.textarea.SetHeight(m.wantInput())
	return m, cmd
}

func (m model) updateResult(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.String() == "q":
		return m, tea.Quit
	case msg.Type == tea.KeyEnter:
		m.state = stateLoading
		return m, m.fetchNext()
	}
	return m, nil
}

func (m model) doEvaluate(concept, reference, answer string) tea.Cmd {
	return func() tea.Msg {
		result, err := m.ev.Grade(context.Background(), concept, reference, answer)
		return evalDoneMsg{result: result, err: err}
	}
}

func (m model) fetchNext() tea.Cmd {
	return func() tea.Msg {
		n, err := m.st.Next(m.deckName)
		return nextMsg{next: n, err: err}
	}
}

const (
	minColumn = 40
	maxColumn = 72
)

// column is the width of the centered reading column.
func (m model) column() int {
	return min(m.width, max(minColumn, min(m.width-4, maxColumn)))
}

// maxInput is the tallest the answer box may grow, so a 24-row terminal fits.
func (m model) maxInput() int {
	return max(2, min(6, m.height/4))
}

// wantInput is the box height the current answer needs: it grows with the text.
func (m model) wantInput() int {
	w := max(1, m.textarea.Width())
	rows := 0
	for _, line := range strings.Split(m.textarea.Value(), "\n") {
		rows += max(1, (len([]rune(line))+w-1)/w)
	}
	return max(2, min(rows+1, m.maxInput()))
}

// center renders s centered in the reading column.
func (m model) center(s string) string {
	return lipgloss.NewStyle().Width(m.column()).Align(lipgloss.Center).Render(s)
}

// frame stacks blocks in the reading column and places the result slightly
// above the optical center. When the content is taller than the terminal it
// is anchored at the top instead, so nothing is cut off.
func (m model) frame(blocks ...string) string {
	body := lipgloss.JoinVertical(lipgloss.Center, blocks...)
	if lipgloss.Height(body) >= m.height {
		return lipgloss.PlaceHorizontal(m.width, lipgloss.Center, body)
	}
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Position(0.4), body)
}

func (m model) View() string {
	if m.width == 0 {
		return "Loading..."
	}
	if m.cur.Card == nil {
		return m.frame(m.center(styleMeta.Render("Deck is empty.")))
	}
	switch m.state {
	case stateQuestion:
		return m.viewQuestion()
	case stateEvaluating:
		return m.viewEvaluating()
	default:
		return m.viewResult()
	}
}

// header: working set and deck progress, and a notice once everything due is done.
func (m model) header() string {
	c := m.cur.Counts
	line := fmt.Sprintf("%d new - %d learning - %d due", c.New, c.Learning, c.Due)
	if c.WorkingMax > 0 {
		line = fmt.Sprintf("working %d/%d - ", c.Working, c.WorkingMax) + line
	}
	h := m.center(styleMeta.Render(line))
	if m.cur.Source == flash.SourceEarly {
		h += "\n" + m.center(styleHint.Render("all caught up - early review"))
	}
	return h
}

// stage describes where the card is in its life, in ASCII.
func stage(c flash.CardState, criterion int) string {
	switch c.Phase {
	case flash.PhaseLearning, flash.PhaseRelearning:
		if criterion <= 0 {
			return c.Phase.String()
		}
		step := max(0, min(c.Step, criterion))
		return fmt.Sprintf("%s [%s%s]", c.Phase, strings.Repeat("#", step), strings.Repeat("-", criterion-step))
	case flash.PhaseReview:
		return "review"
	default:
		return "new"
	}
}

func (m model) concept() string {
	return m.center(styleConcept.Render(m.cur.Card.Concept)) + "\n" +
		m.center(styleHint.Render(stage(*m.cur.Card, m.cur.Criterion)))
}

// keyHint renders "key label" pairs: keys stand out, labels recede.
func (m model) keyHint(pairs ...string) string {
	parts := make([]string, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, styleKey.Render(pairs[i])+" "+styleHint.Render(pairs[i+1]))
	}
	return m.center(strings.Join(parts, "   "))
}

// inputBox draws the answer box around content.
func (m model) inputBox(content string, border lipgloss.TerminalColor, height int) string {
	return styleInput.BorderForeground(border).Width(m.column() - 2).Height(height).Render(content)
}

func (m model) viewQuestion() string {
	return m.frame(
		m.header(), "",
		m.concept(), "",
		m.inputBox(m.textarea.View(), colorAccent, m.textarea.Height()), "",
		m.keyHint("enter", "submit", "ctrl+c", "quit"),
	)
}

func (m model) viewEvaluating() string {
	h := m.textarea.Height()
	wait := m.spinner.View() + styleAccent.Render(" Evaluating...")
	return m.frame(
		m.header(), "",
		m.concept(), "",
		m.inputBox(lipgloss.Place(m.column()-4, h, lipgloss.Center, lipgloss.Center, wait), colorFaint, h), "",
		m.keyHint("ctrl+c", "quit"),
	)
}

// formatInterval renders a review interval in days as a short relative time.
func formatInterval(days float64) string {
	switch {
	case days < 1.0/24:
		return fmt.Sprintf("%d min", max(1, int(days*24*60+0.5)))
	case days < 1:
		return fmt.Sprintf("%d h", max(1, int(days*24+0.5)))
	case days < 1.5:
		return "1 day"
	case days < 60:
		return fmt.Sprintf("%d days", int(days+0.5))
	default:
		return fmt.Sprintf("%d months", int(days/30+0.5))
	}
}

func (m model) viewResult() string {
	card := m.cur.Card
	hint := m.keyHint("enter", "continue", "q", "quit")
	rule := m.center(styleHint.Render(strings.Repeat("-", min(m.column(), 24))))

	if m.err != nil {
		return m.frame(m.header(), "", m.concept(), "",
			m.center(styleError.Render("Error: "+m.err.Error())), "", hint)
	}

	blocks := []string{m.header(), "", m.concept(), ""}
	if m.result != nil {
		if m.result.Correct {
			blocks = append(blocks, m.center(styleBadgeOK.Render("CORRECT")))
		} else {
			blocks = append(blocks, m.center(styleBadgeBad.Render("MISSED")))
		}
		if m.sched != nil {
			note := "next review in " + formatInterval(m.sched.IntervalDays)
			if m.sched.InSession {
				note = fmt.Sprintf("again in ~%d cards", flash.MinLag)
			}
			blocks = append(blocks, m.center(styleMeta.Render(note)))
		}
		blocks = append(blocks, "")
		if answer := strings.TrimSpace(m.textarea.Value()); answer != "" {
			blocks = append(blocks, m.section("You", styleMeta.Render(ansiWordWrap(answer, m.column()))), rule, "")
		}
	}

	var ref string
	if m.result != nil {
		ref = renderBoldMDEval(card.Reference, m.textarea.Value(), m.ev.Threshold())
	} else {
		ref = renderBoldMD(card.Reference)
	}
	blocks = append(blocks, m.section("Reference", ansiWordWrap(ref, m.column())), "", hint)
	return m.frame(blocks...)
}

// section is a small label over left-aligned text, in the reading column.
func (m model) section(label, body string) string {
	return lipgloss.NewStyle().Width(m.column()).Render(styleHint.Render(label) + "\n" + body)
}

// renderBoldMD replaces **text** with terminal bold.
func renderBoldMD(md string) string {
	return flash.BoldRe.ReplaceAllStringFunc(md, func(match string) string {
		return lipgloss.NewStyle().Bold(true).Inline(true).Render(match[2 : len(match)-2])
	})
}

// renderBoldMDEval replaces **text** with colored keywords:
// present in answer → gray, absent → bold red.
func renderBoldMDEval(md, userAnswer string, threshold float64) string {
	normAnswer := flash.NormalizeText(userAnswer)
	return flash.BoldRe.ReplaceAllStringFunc(md, func(match string) string {
		kw := match[2 : len(match)-2]
		if flash.PartialRatio(flash.NormalizeText(kw), normAnswer) >= threshold {
			return lipgloss.NewStyle().Foreground(colorMuted).Bold(true).Inline(true).Render(kw)
		}
		return lipgloss.NewStyle().Foreground(colorError).Bold(true).Inline(true).Render(kw)
	})
}

// ansiWordWrap wraps s at width, preserving existing newlines.
func ansiWordWrap(s string, width int) string {
	if width <= 0 {
		return s
	}
	paragraphs := strings.Split(s, "\n")
	wrapped := make([]string, len(paragraphs))
	for i, p := range paragraphs {
		wrapped[i] = wrapLine(p, width)
	}
	return strings.Join(wrapped, "\n")
}

func wrapLine(s string, width int) string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return s
	}
	visLen := func(w string) int {
		return len([]rune(ansiEscRe.ReplaceAllString(w, "")))
	}
	var lines []string
	current := words[0]
	currentLen := visLen(words[0])
	for _, w := range words[1:] {
		wl := visLen(w)
		if currentLen+1+wl > width {
			lines = append(lines, current)
			current = w
			currentLen = wl
		} else {
			current += " " + w
			currentLen += 1 + wl
		}
	}
	return strings.Join(append(lines, current), "\n")
}

func formatDate(t time.Time) string {
	now := time.Now()
	t = t.Local()
	switch {
	case t.Year() == now.Year() && t.YearDay() == now.YearDay():
		return "today"
	case t.Year() == now.Year() && t.YearDay() == now.YearDay()+1:
		return "tomorrow"
	case t.Year() == now.Year():
		return fmt.Sprintf("%s %d", enMonths[t.Month()], t.Day())
	default:
		return fmt.Sprintf("%s %d, %d", enMonths[t.Month()], t.Day(), t.Year())
	}
}
