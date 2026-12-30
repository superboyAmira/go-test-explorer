package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/runner"
)

func TestWheelAfterRun(t *testing.T) {
	var pkgs []string
	tests := make(map[string][]string)
	for i := 0; i < 25; i++ {
		pkg := fmt.Sprintf("integration/%02d", i)
		pkgs = append(pkgs, pkg)
		tests[pkg] = []string{"TestJob"}
	}
	m := seededModel(t, pkgs, tests)
	m.state = stateRunning
	for i := 0; i < 15; i++ {
		log := fmt.Sprintf("14:50:10.84%02d\tINFO\tjobs.go:26\tjob stage\t%q", i, strings.Repeat("very_long_job_", 10))
		m.applyEvent(runner.Event{Kind: runner.EventOutput, Line: log})
	}
	m.applyEvent(runner.Event{Kind: runner.EventRunFinished})
	m.height = 8
	check := func(top int) {
		t.Helper()
		rows := strings.Split(m.View(), "\n")
		if len(rows) != m.height {
			t.Fatalf("got %d rows, want %d", len(rows), m.height)
		}
		for i, row := range rows {
			if w := lipgloss.Width(row); w != m.width || strings.ContainsRune(row, '\t') {
				t.Fatalf("row %d spans %d cells, want %d: %q", i, w, m.width, row)
			}
			if i > 0 && i < m.height-1 && !strings.Contains(ansi.Strip(row), pkgs[top+i-1]) {
				t.Fatalf("row %d missing %s: %q", i, pkgs[top+i-1], row)
			}
		}
	}
	for _, width := range []int{216, 121, 80} {
		m.width = width
		check(0)
		m.Update(tea.MouseMsg{Type: tea.MouseWheelDown})
		check(1)
		m.Update(key(tea.KeyTab))
		m.Update(tea.MouseMsg{Type: tea.MouseWheelUp})
		check(1)
		m.Update(tea.MouseMsg{Type: tea.MouseWheelDown})
		check(1)
		m.Update(key(tea.KeyTab))
		m.Update(tea.MouseMsg{Type: tea.MouseWheelUp})
		check(0)
	}
}

func TestOutputCells(t *testing.T) {
	b := newOutputBuffer()
	b.Append("a\tb")
	b.Append("\x1b[31m界界界\x1b[0m\r\x1b[2K")
	assertStrings(t, strings.Split(b.View(5, 4), "\n"), []string{"a    ", "b    ", "界界 ", "界   "})
	b.Reset()
	b.Append("first")
	b.Append("next")
	assertStrings(t, trimRows(b.View(5, 2)), []string{"first", "next"})
}

func enableColor(t *testing.T) {
	t.Helper()
	old := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	lipgloss.SetColorProfile(termenv.TrueColor)
}

func TestPaneFocus(t *testing.T) {
	enableColor(t)
	m := seededModel(t, []string{"pkg"}, map[string][]string{"pkg": {"TestJob"}})
	m.width, m.height = 100, 6
	m.out.Append("--- FAIL: TestJob (0.01s)")
	check := func(title string, selected bool) {
		t.Helper()
		rows := strings.Split(m.View(), "\n")
		if !strings.Contains(ansi.Strip(rows[0]), "▸ "+title) {
			t.Fatalf("missing focus marker: %q", rows[0])
		}
		for i, row := range rows[:m.height-1] {
			left, _, found := strings.Cut(ansi.Strip(row), "│")
			if !found || ansi.StringWidth(left) != 49 || ansi.StringWidth(row) != m.width {
				t.Fatalf("misaligned row %d: %q", i, row)
			}
		}
		if got := strings.Contains(rows[1], selectionStyle.Render(fitLine("› >   pkg", 49))); got != selected {
			t.Fatalf("full-row selection = %t, want %t: %q", got, selected, rows[1])
		}
		if !strings.Contains(rows[1], "\x1b[31m--- FAIL: TestJob") {
			t.Fatalf("log lost its failure color: %q", rows[1])
		}
	}
	check("TESTS", true)
	m.Update(key(tea.KeyTab))
	check("LOGS", false)
	m.Update(key(tea.KeyTab))
	check("TESTS", true)
}

func TestLogColors(t *testing.T) {
	enableColor(t)
	for _, tc := range []struct {
		line  string
		color string
	}{
		{"    --- PASS: TestSuite/one", "32"},
		{"--- FAIL: TestTwo", "31"},
		{"--- SKIP: TestOptional", "33"},
		{"=== RUN   TestJob", "36"},
		{"2026-12-30 15:01:09.2033    INFO    job stage", "34"},
		{"job.go:12: [WARN] slow", "33"},
		{"time=now level=error msg=broken", "31"},
		{`{"level":"debug","msg":"ok"}`, "90"},
		{"panic: bad state", "31"},
	} {
		for _, width := range []int{7, 100} {
			rows := logRows(tc.line, width)
			output := strings.Join(rows, "")
			if ansi.Strip(output) != tc.line || !strings.Contains(output, tc.color+"m") {
				t.Errorf("width %d: want color %s for %q, got %q", width, tc.color, tc.line, output)
			}
			for _, row := range rows {
				if ansi.StringWidth(row) > width {
					t.Errorf("wide row: %q", row)
				}
				if tc.color == "31" && (!strings.Contains(row, "\x1b[31m") || !strings.HasSuffix(row, "\x1b[0m")) {
					t.Errorf("failure color must be self-contained: %q", row)
				}
			}
		}
	}
}

func TestCompactView(t *testing.T) {
	enableColor(t)
	m := seededModel(t, []string{"job"}, map[string][]string{"job": {"TestJob"}})
	m.out.Append("INFO test 👋")
	for _, w := range []int{1, 2, 3, 4, 19, 20, 21, 41, 80, 121} {
		for _, h := range []int{1, 2, 3, 8} {
			m.width, m.height = w, h
			rows := strings.Split(m.View(), "\n")
			if len(rows) != h {
				t.Fatalf("%dx%d: got %d rows", w, h, len(rows))
			}
			for _, row := range rows {
				if ansi.StringWidth(row) != w {
					t.Fatalf("%dx%d: width %d: %q", w, h, ansi.StringWidth(row), row)
				}
			}
		}
	}
}
