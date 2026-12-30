package tui

import (
	"testing"

	"github.com/charmbracelet/lipgloss"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

// TestStatusStyleClasses asserts the MVP color palette: green pass, red fail,
// yellow running, dim gray not run (and skipped, which renders gray as it has
// no dedicated class). Each status must map to its own foreground color, so a
// future palette change is caught here rather than only visually.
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
		{"skipped", tree.StatusSkipped, lipgloss.Color(colNotRun)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := statusStyle(tc.status).GetForeground()
			if got != tc.want {
				t.Fatalf("statusStyle(%v) foreground = %v, want %v", tc.status, got, tc.want)
			}
		})
	}

	// The palette must be distinct per class (no two statuses share a color
	// unless intentionally, e.g. skipped sharing the not-run gray).
	if colPassed == colFailed || colPassed == colRunning || colPassed == colNotRun ||
		colFailed == colRunning || colFailed == colNotRun || colRunning == colNotRun {
		t.Fatal("status color classes collide: pass/fail/running/notrun must be distinct")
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
