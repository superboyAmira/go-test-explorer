package tui

import (
	"testing"

	"github.com/charmbracelet/lipgloss"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

// Each status has a separate color, including skipped and not run.
func TestStatusStyleClasses(t *testing.T) {
	cases := []struct {
		name   string
		status tree.Status
		want   lipgloss.Color
	}{
		{"passed", tree.StatusPassed, lipgloss.Color(colPassed)},
		{"failed", tree.StatusFailed, lipgloss.Color(colFailed)},
		{"running", tree.StatusRunning, lipgloss.Color(colRunning)},
		{"not run", tree.StatusNotRun, lipgloss.Color(colNotRun)},
		{"skipped", tree.StatusSkipped, lipgloss.Color(colSkipped)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := statusStyle(tc.status).GetForeground()
			if got != tc.want {
				t.Fatalf("statusStyle(%v) foreground = %v, want %v", tc.status, got, tc.want)
			}
		})
	}

	seen := make(map[lipgloss.Color]bool)
	for _, tc := range cases {
		if seen[tc.want] {
			t.Errorf("duplicate color for %s", tc.name)
		}
		seen[tc.want] = true
	}
}

// TestStatusIconClasses asserts the icon per terminal status class used by the
// tree pane; the checks catch an accidental collapse of icon classes.
func TestStatusIconClasses(t *testing.T) {
	cases := []struct {
		name   string
		status tree.Status
		want   string
	}{
		{"passed", tree.StatusPassed, "P"},
		{"failed", tree.StatusFailed, "F"},
		{"running", tree.StatusRunning, "R"},
		{"skipped", tree.StatusSkipped, "S"},
		{"not run", tree.StatusNotRun, " "},
	}
	for _, tc := range cases {
		if got := statusIcon(tc.status); got != tc.want {
			t.Errorf("statusIcon(%v) = %q, want %q", tc.status, got, tc.want)
		}
	}
}
