package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

// Color constants following the MVP palette: green pass, red fail, yellow
// running, dim gray not run. Status classes are exposed through the helpers
// below; the tree pane and status bar both use them.
const (
	colPassed  = "2" // green
	colFailed  = "1" // red
	colRunning = "3" // yellow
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

// selectedStyle is applied to the tree row under the cursor.
func selectedStyle(s lipgloss.Style) lipgloss.Style {
	return s.Bold(true).Reverse(true)
}

// arrowStyle renders expand/collapse arrows dimly so they do not compete with
// status colors.
func arrowStyle(s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(colDim)).Render(s)
}

// dim renders text in the muted gray used for hints and secondary labels.
func dim(s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(colDim)).Render(s)
}

// spinnerFrames is the animation cycle for the "discovering tests" indicator.
// A single braille spinner is drawn dimly next to the label.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// spinnerStyle renders a spinner frame in the muted gray used for hints.
func spinnerStyle(s string) string {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(colRunning)).Render(s)
}

// padLine pads s with spaces to width. It pads only; callers truncate first
// (truncateRune in view.go), so a longer input is returned unchanged.
// width<=0 returns an empty string.
func padLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if len(s) < width {
		return s + strings.Repeat(" ", width-len(s))
	}
	return s
}

// joinHorizontal stitches two multi-line pane strings side by side, top-
// aligned. Shorter panes are padded with blank rows and short rows are
// right-padded with spaces to the widest row of the other pane (ANSI-aware),
// so the combined result is rectangular. It is lipgloss.JoinHorizontal(Top,
// left, right) — the dependency already in use — kept as a named wrapper for
// the tree/output split.
func joinHorizontal(left, right string) string {
	// Rows are padded to the widest row of the OTHER pane only, so the
	// combined row can be at most len(left)+len(right) cells wide (and in
	// practice is always leftW+rightW when every row of both panes is
	// pre-truncated to its pane width); no caller has to compensate.
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right)
}
