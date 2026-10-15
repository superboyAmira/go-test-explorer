package tui

import (
	"strconv"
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
// status. Non-terminal and unimplemented statuses render as a blank slot so a
// row never looks dashed out.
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

// padLine pads s with spaces to width, or truncates it to width. Byte-based
// (fine for the ASCII output the TUI produces); width<=0 returns an empty
// string.
func padLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if len(s) < width {
		return s + strings.Repeat(" ", width-len(s))
	}
	return s[:width]
}

// itoa is a small int-to-decimal helper avoiding a fmt import in render paths.
func itoa(n int) string {
	return strconv.Itoa(n)
}

// joinHorizontal stitches two multi-line pane strings side by side, padding the
// shorter pane with blank rows so the combined result is rectangular. It is a
// deterministic stand-in for lipgloss.JoinHorizontal for the tree/output split.
func joinHorizontal(left, right string) string {
	ll := strings.Split(left, "\n")
	rl := strings.Split(right, "\n")
	rows := len(ll)
	if len(rl) > rows {
		rows = len(rl)
	}
	var sb strings.Builder
	for i := 0; i < rows; i++ {
		if i > 0 {
			sb.WriteByte('\n')
		}
		if i < len(ll) {
			sb.WriteString(ll[i])
		}
		if i < len(rl) {
			sb.WriteString(rl[i])
		}
	}
	return sb.String()
}