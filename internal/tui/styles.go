package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

// Use the terminal palette for text so it follows the user's theme.
const (
	colPassed  = "2" // green
	colFailed  = "1" // red
	colRunning = "6" // cyan
	colSkipped = "3" // yellow
	colNotRun  = "8" // dim gray
	colDim     = "8" // dim gray, for arrows and mute text
)

// statusStyle returns the foreground style for a test/subtest status color.
// Package nodes have no stored status; callers use Tree.StatusOf and map the
// result through this same helper.
func statusStyle(status tree.Status) lipgloss.Style {
	switch status {
	case tree.StatusPassed:
		return lipgloss.NewStyle().Foreground(lipgloss.Color(colPassed))
	case tree.StatusFailed:
		return lipgloss.NewStyle().Foreground(lipgloss.Color(colFailed))
	case tree.StatusSkipped:
		return lipgloss.NewStyle().Foreground(lipgloss.Color(colSkipped))
	case tree.StatusRunning:
		return lipgloss.NewStyle().Foreground(lipgloss.Color(colRunning))
	default:
		return lipgloss.NewStyle().Foreground(lipgloss.Color(colNotRun))
	}
}

// statusIcon returns the single character icon used in the tree pane for a
// status. Every status but StatusNotRun renders a letter (P/F/R/S); only
// StatusNotRun renders a blank slot so an unrun row never looks dashed out.
func statusIcon(status tree.Status) string {
	switch status {
	case tree.StatusPassed:
		return "P"
	case tree.StatusFailed:
		return "F"
	case tree.StatusRunning:
		return "R"
	case tree.StatusSkipped:
		return "S"
	default:
		return " "
	}
}

// Explicit foreground/background pairs keep focus visible on both light
// and dark terminals. The marker also works when colors are disabled.
var (
	activeHeader = lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#006B68"))
	idleHeader = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#ECF1F8")).Background(lipgloss.Color("#39475C"))
	selectionStyle = lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#2359A5"))
)

func paneHeader(title, detail string, width int, active bool) string {
	style, marker := idleHeader, "   "
	if active {
		style, marker = activeHeader, " ▸ "
	}
	line := marker + title
	if gap := width - ansi.StringWidth(line) - ansi.StringWidth(detail) - 1; gap >= 2 {
		line += strings.Repeat(" ", gap) + detail + " "
	}
	return style.Render(fitLine(line, width))
}

// dim renders text in the muted gray used for hints and secondary labels.
func dim(s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(colDim)).Render(s)
}

// spinnerFrames is the animation cycle for discovery and test setup.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// spinnerStyle uses the same color as a running test.
func spinnerStyle(s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(colRunning)).Render(s)
}

// fitLine keeps both panes aligned in terminal cells, including styled
// labels, wide characters and combining marks.
func fitLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	cells := ansi.StringWidth(s)
	if cells > width {
		s = ansi.Truncate(s, width, "")
		cells = ansi.StringWidth(s)
	}
	return s + strings.Repeat(" ", width-cells)
}
