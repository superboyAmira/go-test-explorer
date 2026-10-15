package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/runner"
	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

// seededModel returns a Model whose tree is already populated (as if discovery
// finished) with the cursor on the first package. No `go` process is spawned: a
// throwaway runner keeps the tests decoupled from the environment.
func seededModel(t *testing.T, pkgs []string, tests map[string][]string) *Model {
	t.Helper()
	m := New(runner.New(""))
	m.tree.SetPackages(pkgs, tests)
	if len(m.tree.Root.Children) > 0 {
		m.tree.Cursor = m.tree.Root.Children[0]
	}
	return m
}

func key(k tea.KeyType) tea.KeyMsg           { return tea.KeyMsg{Type: k} }
func runeKey(r rune) tea.KeyMsg              { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}} }

func TestDecodeKey(t *testing.T) {
	cases := []struct {
		name string
		msg  tea.KeyMsg
		want keyAction
	}{
		{"up", key(tea.KeyUp), keyUp},
		{"k", runeKey('k'), keyUp},
		{"down", key(tea.KeyDown), keyDown},
		{"j", runeKey('j'), keyDown},
		{"left", key(tea.KeyLeft), keyToggleExpand},
		{"right", key(tea.KeyRight), keyToggleExpand},
		{"space", key(tea.KeySpace), keyToggleExpand},
		{"enter", key(tea.KeyEnter), keyEnter},
		{"esc", key(tea.KeyEsc), keyEsc},
		{"ctrl+c", key(tea.KeyCtrlC), keyCtrlC},
		{"pgup", key(tea.KeyPgUp), keyPageUp},
		{"pgdown", key(tea.KeyPgDown), keyPageDown},
		{"tab", key(tea.KeyTab), keyTab},
		{"r", runeKey('r'), keyRunAll},
		{"unknown x", runeKey('x'), keyUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := decodeKey(tc.msg); got != tc.want {
				t.Fatalf("decodeKey = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestNavigationMovesCursor(t *testing.T) {
	m := seededModel(t, []string{"pkg1", "pkg2"}, map[string][]string{
		"pkg1": {"TestA", "TestB"},
		"pkg2": {"TestC"},
	})
	// Cursor starts on pkg1 (first package).
	if m.tree.Cursor == nil || m.tree.Cursor.Name != "pkg1" {
		t.Fatalf("initial cursor = %+v, want pkg1", m.tree.Cursor)
	}

	// Expand the package so its tests become visible, then move down.
	m.tree.ToggleExpand(m.tree.Cursor)
	// Move down to TestA, then TestB, using the 'j' key.
	m.Update(runeKey('j'))
	if m.tree.Cursor.Name != "TestA" {
		t.Fatalf("after j cursor = %q, want TestA", m.tree.Cursor.Name)
	}
	m.Update(runeKey('j'))
	if m.tree.Cursor.Name != "TestB" {
		t.Fatalf("after second j cursor = %q, want TestB", m.tree.Cursor.Name)
	}
	// 'k' moves back up.
	m.Update(runeKey('k'))
	if m.tree.Cursor.Name != "TestA" {
		t.Fatalf("after k cursor = %q, want TestA", m.tree.Cursor.Name)
	}
}

func TestToggleExpand(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	pkg := m.tree.Root.Children[0]
	if pkg.Expanded {
		t.Fatal("package should start collapsed")
	}
	m.Update(key(tea.KeyRight)) // expands the selected package
	if !pkg.Expanded {
		t.Fatal("space/right did not expand the package")
	}
	m.Update(key(tea.KeySpace)) // toggles back to collapsed
	if pkg.Expanded {
		t.Fatal("space did not collapse the package")
	}
}

func TestTargetsForRules(t *testing.T) {
	m := seededModel(t, []string{"pkg1", "pkg2"}, map[string][]string{
		"pkg1": {"TestWithSubtests", "TestB"},
		"pkg2": {"TestC"},
	})
	// Test node target.
	testNode := m.tree.Find("pkg1::TestWithSubtests")
	got := m.targetsFor(testNode)
	if len(got) != 1 || got[0].Pkg != "pkg1" || got[0].Run != "^(TestWithSubtests)$" {
		t.Fatalf("test target = %+v, want pkg1 ^(TestWithSubtests)$", got)
	}

	// Subtest node target: nested a/b chain under TestWithSubtests.
	m.tree.InsertSubtest("pkg1", "TestWithSubtests", "a/b")
	sub := m.tree.Find("pkg1::TestWithSubtests/a/b")
	if sub == nil {
		t.Fatal("could not find inserted subtest node")
	}
	got = m.targetsFor(sub)
	wantRun := "^(TestWithSubtests)$/^(a)$/^(b)$"
	if len(got) != 1 || got[0].Pkg != "pkg1" || got[0].Run != wantRun {
		t.Fatalf("subtest target = %+v, want pkg1 %s", got, wantRun)
	}

	// Package target: union of top-level tests.
	pkgNode := m.tree.Find("pkg1")
	got = m.targetsFor(pkgNode)
	if len(got) != 1 || got[0].Run != "^(TestWithSubtests|TestB)$" {
		t.Fatalf("package target = %+v, want ^(TestWithSubtests|TestB)$", got)
	}

	// Root/all target.
	got = m.targetsFor(m.tree.Root)
	if len(got) != 1 || got[0].Pkg != "./..." || got[0].Run != "" {
		t.Fatalf("all target = %+v, want ./... empty Run", got)
	}
}

func TestTargetsForQuoteMetaEscapes(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA/B"}})
	testNode := m.tree.Find("pkg1::TestA/B")
	got := m.targetsFor(testNode)
	// The slash in the test name is a literal in the regexp, not a subtest
	// separator; it must be escaped.
	if got[0].Run != `^(TestA/B)$` {
		t.Fatalf("escaped test target = %q, want ^(TestA/B)$", got[0].Run)
	}
}

func TestEnterRunsWhenIdleAndBlocksWhenRunning(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})

	// Idle: Enter returns a run command and flips the state to running.
	_, cmd := m.Update(key(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("Enter at idle must return a run command")
	}
	if m.state != stateRunning {
		t.Fatalf("state after Enter = %v, want running", m.state)
	}
	// The selected test was marked Running.
	testNode := m.tree.Find("pkg1::TestA")
	if testNode.Status != tree.StatusRunning {
		t.Fatalf("test status = %v, want Running", testNode.Status)
	}

	// Running: a second Enter is blocked (no new command, state unchanged).
	_, cmd = m.Update(key(tea.KeyEnter))
	if cmd != nil {
		t.Fatal("Enter while running must not start another run")
	}
}

func TestEnterDisabledOnOutputPane(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.focus = paneOutput
	m.Update(key(tea.KeyTab)) // tab toggles focus to tree
	if m.focus != paneTree {
		t.Fatalf("focus after tab = %v, want tree", m.focus)
	}
	m.focus = paneOutput
	_, cmd := m.Update(key(tea.KeyEnter))
	if cmd != nil {
		t.Fatal("Enter on the output pane must not trigger a run")
	}
}

func TestRunAllKey(t *testing.T) {
	m := seededModel(t, []string{"pkg1", "pkg2"}, map[string][]string{
		"pkg1": {"TestA"},
		"pkg2": {"TestB"},
	})
	_, cmd := m.Update(runeKey('r'))
	if cmd == nil {
		t.Fatal("r at idle must return a run-all command")
	}
	if m.state != stateRunning {
		t.Fatalf("state after r = %v, want running", m.state)
	}
	// Every top-level test across packages is marked Running.
	for _, pkg := range m.tree.Root.Children {
		for _, c := range pkg.Children {
			if c.Status != tree.StatusRunning {
				t.Fatalf("test %q status = %v, want Running", c.Name, c.Status)
			}
		}
	}
}

func TestEventProcessingUpdatesTreeAndBuffer(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestWithSubtests"}})

	// A subtest started -> inserted and Running.
	m.applyEvent(runner.Event{Kind: runner.EventTestStarted, Pkg: "pkg1", Test: "TestWithSubtests/a"})
	a := m.tree.Find("pkg1::TestWithSubtests/a")
	if a == nil {
		t.Fatal("subtest a was not inserted on TestStarted")
	}
	if a.Status != tree.StatusRunning {
		t.Fatalf("subtest a status = %v, want Running", a.Status)
	}

	// Passed -> terminal status, no cascade to siblings.
	m.applyEvent(runner.Event{Kind: runner.EventTestPassed, Pkg: "pkg1", Test: "TestWithSubtests/a"})
	if a.Status != tree.StatusPassed {
		t.Fatalf("subtest a status = %v, want Passed", a.Status)
	}
	parent := m.tree.Find("pkg1::TestWithSubtests")
	if parent.Status != tree.StatusNotRun {
		t.Fatalf("parent test status = %v, want NotRun (no propagation)", parent.Status)
	}

	// Output appends to the global buffer.
	m.applyEvent(runner.Event{Kind: runner.EventOutput, Pkg: "pkg1", Test: "TestWithSubtests/a", Line: "hello"})
	lines := m.out.Lines()
	if len(lines) != 1 || lines[0] != "hello" {
		t.Fatalf("buffer = %q, want [hello]", lines)
	}

	// Skipped -> Skipped status.
	m.applyEvent(runner.Event{Kind: runner.EventTestSkipped, Pkg: "pkg1", Test: "TestWithSubtests/a"})
	if a.Status != tree.StatusSkipped {
		t.Fatalf("subtest a status = %v, want Skipped", a.Status)
	}
}

func TestEventRunFinishedResetsRunningAndIdle(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	// Force a running node as if a run was in progress.
	m.tree.SetStatus("pkg1::TestA", tree.StatusRunning)
	m.state = stateRunning

	m.applyEvent(runner.Event{Kind: runner.EventTestPassed, Pkg: "pkg1", Test: "TestA"})
	m.applyEvent(runner.Event{Kind: runner.EventRunFinished})

	if m.state != stateIdle {
		t.Fatalf("state after RunFinished = %v, want idle", m.state)
	}
	// A node left Running (e.g. canceled run) reverts to NotRun; the passed one
	// stays Passed.
	m.tree.SetStatus("pkg1::TestA", tree.StatusRunning) // simulate still-running at finish
	m.applyEvent(runner.Event{Kind: runner.EventRunFinished})
	if got := m.tree.Find("pkg1::TestA").Status; got != tree.StatusNotRun {
		t.Fatalf("running test after finish = %v, want NotRun", got)
	}
}

func TestRunAllClearsOutputBuffer(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.out.Append("stale line")
	m.state = stateIdle

	_, cmd := m.Update(runeKey('r'))
	if cmd == nil {
		t.Fatal("r must start a run")
	}
	if len(m.out.Lines()) != 0 {
		t.Fatalf("output buffer not cleared on new run: %q", m.out.Lines())
	}
}

func TestEscCancelsWhenRunningNoopWhenIdle(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})

	// Idle: Esc is a no-op (never quits).
	_, cmd := m.Update(key(tea.KeyEsc))
	if cmd != nil {
		t.Fatal("Esc at idle must not return a command")
	}
	if m.state != stateIdle {
		t.Fatalf("state after idle Esc = %v, want idle", m.state)
	}

	// Running: Esc cancels the run (calls cancel).
	canceled := false
	m.state = stateRunning
	m.cancel = func() { canceled = true }
	_, _ = m.Update(key(tea.KeyEsc))
	if !canceled {
		t.Fatal("Esc while running must cancel the run")
	}
}

func TestCtrlCQuitsWhenIdleCancelsWhenRunning(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})

	// Idle: Ctrl+C quits.
	_, cmd := m.Update(key(tea.KeyCtrlC))
	if cmd == nil {
		t.Fatal("Ctrl+C at idle must return a quit command")
	}

	// Running: Ctrl+C cancels, does not quit.
	canceled := false
	m.state = stateRunning
	m.cancel = func() { canceled = true }
	_, cmd = m.Update(key(tea.KeyCtrlC))
	if !canceled {
		t.Fatal("Ctrl+C while running must cancel the run")
	}
	if cmd != nil {
		t.Fatal("Ctrl+C while running must not also quit")
	}
}

func TestUpdateHandlesRunErr(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.state = stateRunning
	m.tree.SetStatus("pkg1::TestA", tree.StatusRunning)

	_, cmd := m.Update(runErrMsg{err: errors.New("boom")})
	if cmd != nil {
		t.Fatal("runErrMsg must not return a command")
	}
	if m.state != stateIdle {
		t.Fatalf("state after run error = %v, want idle", m.state)
	}
	if m.err == nil || m.err.Error() != "boom" {
		t.Fatalf("err = %v, want boom", m.err)
	}
	// The running node reverted to NotRun.
	if got := m.tree.Find("pkg1::TestA").Status; got != tree.StatusNotRun {
		t.Fatalf("status after run error = %v, want NotRun", got)
	}
}

func TestViewRendersTreeAndStatusBar(t *testing.T) {
	m := seededModel(t, []string{"pkg1", "pkg2"}, map[string][]string{
		"pkg1": {"TestA"},
		"pkg2": {"TestB"},
	})
	m.width = 60
	m.height = 8

	rendered := m.View()
	// Both package rows are present, the status bar shows IDLE, and the cursor
	// highlights the first package.
	if !strings.Contains(rendered, "pkg1") || !strings.Contains(rendered, "pkg2") {
		t.Fatalf("view does not show both packages:\n%s", rendered)
	}
	if !strings.Contains(rendered, "IDLE") {
		t.Fatalf("view status bar does not show IDLE:\n%s", rendered)
	}
	rows := strings.Split(rendered, "\n")
	if len(rows) != m.height {
		t.Fatalf("view has %d rows, want %d", len(rows), m.height)
	}
	// The first visible row (left pane, cursor on pkg1) shows pkg1.
	if !strings.Contains(rows[0], "pkg1") {
		t.Fatalf("first row = %q, want to contain pkg1", rows[0])
	}
}

func TestViewShowsStatusIconForFailed(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.width = 40
	m.height = 6
	m.tree.SetStatus("pkg1::TestA", tree.StatusFailed)
	rendered := m.View()
	if !strings.Contains(rendered, "F") {
		t.Fatalf("view does not show failed icon 'F':\n%s", rendered)
	}
}

func TestRunAllAppendsEventsToBuffer(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.state = stateRunning
	m.applyEvent(runner.Event{Kind: runner.EventOutput, Pkg: "pkg1", Line: "=== RUN   TestA"})
	m.applyEvent(runner.Event{Kind: runner.EventTestStarted, Pkg: "pkg1", Test: "TestA"})
	m.applyEvent(runner.Event{Kind: runner.EventTestPassed, Pkg: "pkg1", Test: "TestA"})

	if m.tree.Find("pkg1::TestA").Status != tree.StatusPassed {
		t.Fatalf("TestA status = %v, want Passed", m.tree.Find("pkg1::TestA").Status)
	}
	if len(m.out.Lines()) != 1 || m.out.Lines()[0] != "=== RUN   TestA" {
		t.Fatalf("output buffer = %q, want the event line", m.out.Lines())
	}
}

func TestUpdateDiscoveryPopulatesTree(t *testing.T) {
	m := New(runner.New(""))
	pkgs := []string{"pkg1"}
	tests := map[string][]string{"pkg1": {"TestA"}}
	_, cmd := m.Update(discoveryMsg{pkgs: pkgs, tests: tests})
	if cmd != nil {
		t.Fatal("discoveryMsg must not return a command")
	}
	if m.tree.Cursor == nil || m.tree.Cursor.Name != "pkg1" {
		t.Fatalf("cursor = %+v, want pkg1", m.tree.Cursor)
	}
}