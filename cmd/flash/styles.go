package main

import (
	"github.com/charmbracelet/lipgloss"
)

// One accent, one success, one error, and greys for everything else.
// Adaptive colors keep contrast on both light and dark terminal themes.
var (
	colorFg      = lipgloss.AdaptiveColor{Light: "#1c1c1c", Dark: "#ececec"}
	colorMuted   = lipgloss.AdaptiveColor{Light: "#6b6b6b", Dark: "#8a8a8a"}
	colorFaint   = lipgloss.AdaptiveColor{Light: "#9a9a9a", Dark: "#5c5c5c"}
	colorAccent  = lipgloss.AdaptiveColor{Light: "#5a4fcf", Dark: "#9d8cff"}
	colorSuccess = lipgloss.AdaptiveColor{Light: "#1a7f37", Dark: "#4ade80"}
	colorOnBadge = lipgloss.AdaptiveColor{Light: "#ffffff", Dark: "#0b0b0b"}
	colorError   = lipgloss.AdaptiveColor{Light: "#c62828", Dark: "#f87171"}

	styleMeta    = lipgloss.NewStyle().Foreground(colorMuted)
	styleHint    = lipgloss.NewStyle().Foreground(colorFaint)
	styleAccent  = lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	styleConcept = lipgloss.NewStyle().Foreground(colorFg).Bold(true)
	styleSuccess = lipgloss.NewStyle().Foreground(colorSuccess).Bold(true)
	styleError   = lipgloss.NewStyle().Foreground(colorError).Bold(true)

	styleKey      = lipgloss.NewStyle().Foreground(colorFg).Bold(true)
	styleBadgeOK  = lipgloss.NewStyle().Foreground(colorOnBadge).Background(colorSuccess).Bold(true).Padding(0, 1)
	styleBadgeBad = lipgloss.NewStyle().Foreground(colorOnBadge).Background(colorError).Bold(true).Padding(0, 1)

	styleInput = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorAccent).
			Padding(0, 1)
)
