package tui

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Recognize plain and timestamped levels, testing.T log prefixes, logfmt
// and JSON. Don't classify arbitrary words inside a message as its level.
var logLevel = regexp.MustCompile(
	`(?i)(?:^\s*(?:\S+\.go:\d+:\s+)?` +
		`(?:\d{4}-\d\d-\d\d[T ])?(?:\d\d:\d\d:\d\d\S*\s+)?\[?` +
		`|\blevel=|"level"\s*:\s*")` +
		`\b(info|debug|trace|warn(?:ing)?|error|fatal|panic)\b`)

// Classify the full line before wrapping, then style each row separately.
// Every row resets its own color, even when scrolled into view mid-message.
func logRows(line string, width int) []string {
	rows := strings.Split(ansi.Hardwrap(line, width, true), "\n")
	text := strings.TrimSpace(line)
	var color lipgloss.Color
	switch {
	case strings.HasPrefix(text, "--- PASS:"), text == "PASS":
		color = colPassed
	case strings.HasPrefix(text, "--- FAIL:"), text == "FAIL", strings.HasPrefix(text, "FAIL "),
		strings.HasPrefix(text, "fatal error:"), strings.HasPrefix(text, "panic:"):
		color = colFailed
	case strings.HasPrefix(text, "--- SKIP:"):
		color = colSkipped
	case strings.HasPrefix(text, "=== RUN"), strings.HasPrefix(text, "=== PAUSE"), strings.HasPrefix(text, "=== CONT"):
		color = colRunning
	default:
		match := logLevel.FindStringSubmatchIndex(line)
		if match == nil {
			return rows
		}
		start, end := match[2], match[3]
		switch strings.ToUpper(line[start:end]) {
		case "ERROR", "FATAL", "PANIC":
			color = colFailed
		case "WARN", "WARNING":
			color = colSkipped
		case "INFO":
			return highlightInfo(rows, start, end)
		default:
			color = colDim
		}
	}
	style := lipgloss.NewStyle().Foreground(color)
	for i, row := range rows {
		rows[i] = style.Render(row)
	}
	return rows
}

// The regexp offsets refer to the unwrapped text. Highlight just the INFO
// label, even when it crosses a row boundary, and mute the timestamp.
func highlightInfo(rows []string, start, end int) []string {
	info := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("4"))
	for i, row := range rows {
		if end <= 0 {
			break
		}
		from, to := min(len(row), max(0, start)), min(len(row), end)
		rows[i] = dim(row[:from]) + info.Render(row[from:to]) + row[to:]
		start -= len(row)
		end -= len(row)
	}
	return rows
}
