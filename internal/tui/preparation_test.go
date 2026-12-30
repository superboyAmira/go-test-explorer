package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/runner"
)

func TestPreparationSpinner(t *testing.T) {
	enableColor(t)
	m := seededModel(t, []string{"pkg"}, map[string][]string{"pkg": {"TestJob"}})
	m.width, m.height = 100, 8
	m.Update(key(tea.KeyEnter))
	defer m.cancel()
	_, wait := m.Update(runStartedMsg{})
	first := m.spinnerChar()
	if view := ansi.Strip(m.View()); !strings.Contains(view, first+" Preparing test environment") ||
		!strings.Contains(view, "PREPARING") || len(m.out.lines) != 0 {
		t.Fatalf("missing setup indicator or polluted scrollback:\n%s", view)
	}

	// A silent TestMain must keep the animation alive without any log events.
	tick := wait()
	if _, ok := tick.(preparationTickMsg); !ok {
		t.Fatalf("unexpected message while waiting: %T", tick)
	}
	_, next := m.Update(tick)
	if next == nil || m.spinnerChar() == first {
		t.Fatal("expected another read and a new spinner frame")
	}
	m.preparingSince = time.Now().Add(-5 * time.Second)
	if !strings.Contains(ansi.Strip(m.View()), "PREPARING 5s") {
		t.Fatal("missing elapsed time")
	}
	for _, width := range []int{2, 4, 20, 40, 100} {
		m.width = width
		rows := strings.Split(m.View(), "\n")
		if len(rows) != m.height {
			t.Fatalf("width %d: unexpected height %d", width, len(rows))
		}
		for _, row := range rows {
			if ansi.StringWidth(row) != width {
				t.Fatalf("width %d: misaligned row %q", width, row)
			}
		}
	}
	m.Update(runner.Event{Kind: runner.EventOutput, Line: "setup diagnostic"})
	if view := ansi.Strip(m.View()); !strings.Contains(view, "setup diagnostic") || !strings.Contains(view, "PREPARING") {
		t.Fatalf("setup output was hidden or stopped the spinner:\n%s", view)
	}
	m.Update(eventBatch{
		{Kind: runner.EventTestStarted, Pkg: "pkg", Test: "TestJob"},
		{Kind: runner.EventOutput, Line: "=== RUN   TestJob"},
	})
	if view := ansi.Strip(m.View()); strings.Contains(view, "PREPARING") ||
		!strings.Contains(view, "RUNNING") || !strings.Contains(view, "=== RUN   TestJob") {
		t.Fatalf("expected normal test view:\n%s", view)
	}
}

func TestPreparationStopsBeforeFirstTest(t *testing.T) {
	for _, msg := range []tea.Msg{
		key(tea.KeyEsc),
		key(tea.KeyCtrlC),
		runner.Event{Kind: runner.EventRunError, Err: errors.New("setup failed")},
		runner.Event{Kind: runner.EventRunFinished},
	} {
		m := seededModel(t, []string{"pkg"}, map[string][]string{"pkg": {"TestJob"}})
		m.Update(runeKey('r'))
		t.Cleanup(m.cancel)
		m.Update(runStartedMsg{})
		if !m.preparing() {
			t.Fatal("run-all did not start the setup indicator")
		}
		m.Update(msg)
		if m.preparing() {
			t.Fatalf("still preparing after %+v", msg)
		}
	}
}
