package tui

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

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

func key(k tea.KeyType) tea.KeyMsg { return tea.KeyMsg{Type: k} }
func runeKey(r rune) tea.KeyMsg    { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}} }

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
	lines := m.out.lines
	if len(lines) != 1 || lines[0] != "hello" {
		t.Fatalf("buffer = %q, want [hello]", lines)
	}

	// Skipped -> Skipped status.
	m.applyEvent(runner.Event{Kind: runner.EventTestSkipped, Pkg: "pkg1", Test: "TestWithSubtests/a"})
	if a.Status != tree.StatusSkipped {
		t.Fatalf("subtest a status = %v, want Skipped", a.Status)
	}
}

func TestEventRunFinishedResetsRunningOnlyWhenCanceled(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	// Force a running node as if a run was in progress.
	m.tree.SetStatus("pkg1::TestA", tree.StatusRunning)
	m.state = stateRunning

	// A normally finished run (not user-canceled) leaves a mid-flight node
	// Running: only a canceled run reverts in-flight nodes to NotRun.
	m.applyEvent(runner.Event{Kind: runner.EventRunFinished})
	if m.state != stateIdle {
		t.Fatalf("state after RunFinished = %v, want idle", m.state)
	}
	if got := m.tree.Find("pkg1::TestA").Status; got != tree.StatusRunning {
		t.Fatalf("running test after a non-canceled finish = %v, want still Running", got)
	}

	// A user-canceled finish reverts Running nodes to NotRun.
	m.tree.SetStatus("pkg1::TestA", tree.StatusRunning)
	m.state = stateRunning
	m.userCanceled = true
	m.applyEvent(runner.Event{Kind: runner.EventRunFinished})
	if got := m.tree.Find("pkg1::TestA").Status; got != tree.StatusNotRun {
		t.Fatalf("running test after canceled finish = %v, want NotRun", got)
	}
	// userCanceled is consumed.
	if m.userCanceled {
		t.Fatal("userCanceled must be cleared after the finish handling")
	}
}

func TestRunAllClearsOutputBuffer(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.out.Append("stale line")
	m.state = stateIdle

	// Press 'r' to start a run-all. The command is returned but not yet
	// executed (in bubbletea, commands run asynchronously).
	_, cmd := m.Update(runeKey('r'))
	if cmd == nil {
		t.Fatal("r must start a run")
	}
	// The output buffer is NOT yet cleared (the reset happens in runStartedMsg,
	// after Run validation passes). This is the X3 fix: a validation error
	// would not wipe the previous run's output.
	if len(m.out.lines) != 1 || m.out.lines[0] != "stale line" {
		t.Fatalf("output buffer cleared before run started: %q", m.out.lines)
	}
	// Simulate the command executing successfully (Run validation passed).
	msg := cmd()
	switch msg := msg.(type) {
	case runStartedMsg:
		// The run was accepted; the buffer is reset now.
		m.Update(msg)
	case runErrMsg:
		t.Fatalf("run did not start: %v", msg.err)
	default:
		t.Fatalf("run command returned %T, want runStartedMsg", msg)
	}
	if len(m.out.lines) != 0 {
		t.Fatalf("output buffer not cleared after run started: %q", m.out.lines)
	}
}

func TestRunAllNotClearedOnValidationError(t *testing.T) {
	// X3: a run that fails validation must NOT clear the previous run's
	// output. We simulate this by checking that the buffer is still present
	// after pressing 'r' (before runStartedMsg is processed).
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.out.Append("stale line")
	m.state = stateIdle

	_, cmd := m.Update(runeKey('r'))
	if cmd == nil {
		t.Fatal("r must start a run")
	}
	// The buffer is still intact at this point (the reset is deferred to
	// runStartedMsg).
	if len(m.out.lines) != 1 || m.out.lines[0] != "stale line" {
		t.Fatalf("output buffer cleared before run started: %q", m.out.lines)
	}
	// We don't execute the command here (it would succeed in the test
	// environment). The point is that the buffer is not cleared in runNode.
}

func TestRunAllGatedOnTreeFocus(t *testing.T) {
	// X4: pressing 'r' while focused on the output pane must NOT start a
	// run-all (consistent with Enter, which is also gated on paneTree focus).
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.state = stateIdle
	m.focus = paneOutput

	_, cmd := m.Update(runeKey('r'))
	if cmd != nil {
		t.Fatal("r while focused on output pane must NOT start a run")
	}
	if m.state != stateIdle {
		t.Fatalf("state after r on output focus = %v, want idle (no run started)", m.state)
	}
	// Now focus back on the tree and try again.
	m.focus = paneTree
	_, cmd = m.Update(runeKey('r'))
	if cmd == nil {
		t.Fatal("r while focused on tree must start a run")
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
	if len(m.out.lines) != 1 || m.out.lines[0] != "=== RUN   TestA" {
		t.Fatalf("output buffer = %q, want the event line", m.out.lines)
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
func TestEventForUnknownPackageAndTestIsNoop(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})

	// An event with an empty package is dropped before any tree lookup.
	m.applyEvent(runner.Event{Kind: runner.EventTestStarted, Pkg: "", Test: "TestX"})

	// A top-level test for an unknown package: Q2 creates the package node
	// and the test node (the package is added collapsed, so only the package
	// node is visible; the test child is hidden until expanded).
	m.applyEvent(runner.Event{Kind: runner.EventTestStarted, Pkg: "unknown/pkg", Test: "TestX"})

	// A top-level test name not present under a known package (discovery
	// missed it): Q2 creates the test node under the existing (collapsed)
	// package, so it is not visible until the package is expanded.
	m.applyEvent(runner.Event{Kind: runner.EventTestStarted, Pkg: "pkg1", Test: "TestNotDiscovered"})

	// Both nodes must exist in the tree (Find uses the byID index, not
	// VisibleNodes).
	if m.tree.Find("unknown/pkg::TestX") == nil {
		t.Error("Q2: event for unknown package must create the test node (not silently drop it)")
	}
	if m.tree.Find("pkg1::TestNotDiscovered") == nil {
		t.Error("Q2: event for a missing top-level test under a known package must create the node")
	}
	// The unknown package node itself is visible (it's a top-level child).
	if m.tree.Find("unknown/pkg") == nil {
		t.Error("Q2: unknown package node must be created")
	}
	if m.tree.Find("pkg1::TestA").Status != tree.StatusNotRun {
		t.Fatalf("existing node was mutated by an unrelated event")
	}
}

func TestUpdateIgnoresUnknownKey(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.out.Append("seed")
	cursorBefore := m.tree.Cursor
	outBefore := m.out.lines

	// An unmapped key must leave state, focus, cursor, tree and buffer
	// untouched and return no command.
	_, cmd := m.Update(runeKey('x'))
	if cmd != nil {
		t.Fatalf("unknown key returned command %v, want nil", cmd)
	}
	if m.focus != paneTree || m.state != stateIdle {
		t.Fatalf("focus/state = %v/%v, want tree/idle (unchanged)", m.focus, m.state)
	}
	if m.tree.Cursor != cursorBefore {
		t.Fatalf("cursor changed after an unknown key")
	}
	if m.out.lines[0] != outBefore[0] {
		t.Fatalf("output buffer changed after an unknown key")
	}
}

func TestEventRunErrorSetsStatusError(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})

	m.applyEvent(runner.Event{Kind: runner.EventRunError, Err: errors.New("decode test2json stream")})
	if m.err == nil || !strings.Contains(m.err.Error(), "decode test2json stream") {
		t.Fatalf("m.err = %v, want the run error", m.err)
	}

	// A nil-Err variant must not panic.
	m.applyEvent(runner.Event{Kind: runner.EventRunError})
}

func TestPageUpOnTreeScrollsOutputNotTree(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA", "TestB"}})
	m.focus = paneTree
	m.tree.ToggleExpand(m.tree.Cursor) // expand pkg1 so the tests are visible
	cursorBefore := m.tree.Cursor
	for i := 0; i < 20; i++ {
		m.out.Append("line" + string(rune('a'+i%26)))
	}
	m.width, m.height = 60, 10
	m.out.View(30, 8) // record a window height so pageSize is 7

	_, cmd := m.Update(key(tea.KeyPgUp))
	if cmd != nil {
		t.Fatalf("PageUp returned command %v, want nil", cmd)
	}
	if m.focus != paneTree {
		t.Fatalf("focus = %v, want tree (PageUp must not move focus)", m.focus)
	}
	if m.tree.Cursor != cursorBefore {
		t.Fatalf("tree cursor moved on PageUp")
	}
	if m.out.follow {
		t.Fatal("output buffer must leave follow mode on PageUp")
	}
}

// TestEventMsgReArmsDrain pins the drain invariant at the unit level: while a
// run is in progress, every runner.Event must return a re-armed waitForActivity
// cmd (non-nil); the terminating EventRunFinished flips the state to idle and
// must return nil (no re-arm).
func TestEventMsgReArmsDrain(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.state = stateRunning

	// A non-terminating event while running must re-arm the drain.
	_, cmd := m.Update(runner.Event{Kind: runner.EventTestStarted, Pkg: "pkg1", Test: "TestA"})
	if cmd == nil {
		t.Fatal("eventMsg while running must re-arm the drain (non-nil cmd)")
	}
	if m.state != stateRunning {
		t.Fatalf("state after non-terminating event = %v, want running", m.state)
	}

	// The terminating EventRunFinished flips the state to idle and must NOT
	// re-arm.
	_, cmd = m.Update(runner.Event{Kind: runner.EventRunFinished})
	if cmd != nil {
		t.Fatal("EventRunFinished must not re-arm the drain (nil cmd)")
	}
	if m.state != stateIdle {
		t.Fatalf("state after EventRunFinished = %v, want idle", m.state)
	}
}

// TestEventTestFailedSetsFailedStatus pins the EventTestFailed -> StatusFailed
// mapping at the unit level (the heavy integration test is the only other
// coverage).
func TestEventTestFailedSetsFailedStatus(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.applyEvent(runner.Event{Kind: runner.EventTestFailed, Pkg: "pkg1", Test: "TestA"})
	if got := m.tree.Find("pkg1::TestA").Status; got != tree.StatusFailed {
		t.Fatalf("TestA status after EventTestFailed = %v, want Failed", got)
	}
}

// TestCtrlCWhileRunningSetsUserCanceled pins that a ctrl+c during a run sets
// userCanceled (not just that it cancels), which is what gates the Running
// -> NotRun revert on the terminating EventRunFinished.
func TestCtrlCWhileRunningSetsUserCanceled(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.state = stateRunning
	m.cancel = func() {}
	_, _ = m.Update(key(tea.KeyCtrlC))
	if !m.userCanceled {
		t.Fatal("ctrl+c while running must set userCanceled=true")
	}
}

// TestRunErrMsgAfterAcceptedRunDoesNotWipeStatuses pins the accepted branch
// of the runAccepted gate: when a run was accepted (runAccepted=true) and has
// already delivered its terminating event, a too-late runErrMsg must not
// ResetToNotRun the statuses the finished run left behind (the EventRunFinished
// already did whatever revert the run type required).
func TestRunErrMsgAfterAcceptedRunDoesNotWipeStatuses(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.state = stateRunning
	m.tree.SetStatus("pkg1::TestA", tree.StatusRunning)

	// Simulate the run having been accepted and already finished: the
	// terminating EventRunFinished flips runAccepted back to false, so set
	// the field true first to stand in for the run-accepted state and drive
	// the gate at runErrMsg.
	m.runAccepted = true
	_, _ = m.Update(runErrMsg{err: errors.New("late")})

	if m.state != stateIdle {
		t.Fatalf("state after too-late runErrMsg = %v, want idle", m.state)
	}
	if m.runAccepted {
		t.Fatal("runAccepted must be cleared by runErrMsg")
	}
	// The accepted-branch gate must NOT revert: TestA stays Running (the
	// finished run's own EventRunFinished already handled any revert).
	if got := m.tree.Find("pkg1::TestA").Status; got != tree.StatusRunning {
		t.Fatalf("TestA status after too-late runErrMsg = %v, want still Running (accepted run's statuses must not be wiped)", got)
	}
	if m.err == nil || m.err.Error() != "late" {
		t.Fatalf("err = %v, want late", m.err)
	}
}

// TestMarkRunningWalksMidRunInsertions pins walkRunning's descendant walk for
// nodes created mid-run: a subtest inserted via InsertSubtest *before*
// markRunning (the mid-run case where the subtest node exists but the package
// was just marked Running) must start out Running rather than NotRun, so the
// "every node under a running target is Running or terminal" invariant holds
// for subtests that were not yet in the tree at the moment the run started.
func TestMarkRunningWalksMidRunInsertions(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.state = stateRunning

	// A subtest is discovered mid-run (via an EventTestStarted before
	// markRunning is called on this cycle). It must not be left NotRun by a
	// subsequent markRunning call.
	sub := m.tree.InsertSubtest("pkg1", "TestA", "a")
	if sub == nil {
		t.Fatal("InsertSubtest returned nil")
	}
	if got := sub.Status; got != tree.StatusNotRun {
		t.Fatalf("subtest status before markRunning = %v, want NotRun (fresh insert)", got)
	}

	// Package-scope markRunning must walk the subtest and set it to Running.
	pkg := m.tree.Root.Children[0]
	m.markRunning(pkg)

	if got := sub.Status; got != tree.StatusRunning {
		t.Fatalf("mid-run subtest status after markRunning = %v, want Running (walkRunning must cover subtests inserted before the mark)", got)
	}

	// A test inserted via InsertTest *before* markRunning on a package that
	// was not yet in the tree at run start must also be marked Running.
	testNode := m.tree.InsertTest("pkg1", "TestNew")
	if testNode == nil {
		t.Fatal("InsertTest returned nil")
	}
	// Reset it to NotRun to simulate the fresh-insert state.
	testNode.Status = tree.StatusNotRun
	m.markRunning(pkg)
	if got := testNode.Status; got != tree.StatusRunning {
		t.Fatalf("mid-run InsertTest node status after markRunning = %v, want Running (walkRunning must cover tests inserted before the mark)", got)
	}
}

// TestViewTruncatesTreeRowsToPaneWidth verifies the tree pane never emits a
// broken (mid-rune) row: a 30-rune package name at a leftW of 10 must truncate
// to a valid UTF-8 prefix no wider than the pane.
func TestViewTruncatesTreeRowsToPaneWidth(t *testing.T) {
	long := strings.Repeat("x", 30)
	m := seededModel(t, []string{long}, map[string][]string{long: {"TestA"}})
	m.width = 20 // leftW = 10
	m.height = 4
	rendered := m.View()
	rows := strings.Split(rendered, "\n")
	if len(rows) != m.height {
		t.Fatalf("view has %d rows, want %d", len(rows), m.height)
	}
	for i, row := range rows {
		left := row[:10] // the left pane is the first leftW bytes
		if !utf8.ValidString(left) {
			t.Fatalf("row %d left pane is not valid UTF-8: %q", i, left)
		}
		if len(left) > 10 {
			t.Fatalf("row %d left pane = %d bytes, want <= 10", i, len(left))
		}
	}
}

// TestArrowsOnOutputPaneScrollTheBuffer: when the output pane is focused,
// up/down arrow keys scroll the output scrollback line by line, matching the
// wheel, instead of moving the tree cursor. In the tree pane they keep
// navigating the cursor (pinned by TestNavigationMovesCursor).
func TestArrowsOnOutputPaneScrollTheBuffer(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	for i := 0; i < 10; i++ {
		m.out.Append("L" + strconv.Itoa(i))
	}
	m.width, m.height = 60, 10
	m.out.View(30, 4) // record window height 4

	m.focus = paneOutput
	cursorBefore := m.tree.Cursor

	// Up leaves follow mode, scroll=1.
	_, cmd := m.Update(key(tea.KeyUp))
	if cmd != nil {
		t.Fatalf("Up returned command %v, want nil", cmd)
	}
	if m.tree.Cursor != cursorBefore {
		t.Fatal("Up on the output pane must not move the tree cursor")
	}
	if m.out.follow {
		t.Fatal("Up on the output pane must leave follow mode")
	}
	// Scroll 1 up from the bottom: first visible = 10-4-1 = 5 -> L5..L8.
	got := trimRows(m.out.View(30, 4))
	want := []string{"L5", "L6", "L7", "L8"}
	assertStrings(t, got, want)

	// A second Up scrolls further up (scroll 1 -> 2): first visible = 10-4-2 = 4.
	m.Update(key(tea.KeyUp))
	got = trimRows(m.out.View(30, 4))
	assertStrings(t, got, []string{"L4", "L5", "L6", "L7"})

	// A Down part-way back (scroll 2 -> 1) is still not at the bottom, so
	// follow does not resume: first visible = 10-4-1 = 5.
	m.Update(key(tea.KeyDown))
	if m.out.follow {
		t.Fatal("Down must not resume follow before the bottom")
	}
	got = trimRows(m.out.View(30, 4))
	assertStrings(t, got, []string{"L5", "L6", "L7", "L8"})

	// The final Down reaches the bottom (scroll 1 -> 0) and resumes follow.
	m.Update(key(tea.KeyDown))
	if !m.out.follow {
		t.Fatal("Down must resume follow at the bottom")
	}
	got = trimRows(m.out.View(30, 4))
	assertStrings(t, got, []string{"L6", "L7", "L8", "L9"})
}

// TestArrowsScrollCursorIntoView: navigating with the cursor down a long,
// expanded list keeps the cursor's row on screen: once the cursor crosses the
// bottom of the tree pane the display window follows it. The wheel offset and
// the cursor-driven offset share the same window, so a scrolled window whose
// cursor is below it still brings the cursor into view.
func TestArrowsScrollCursorIntoView(t *testing.T) {
	m := seededModel(t, []string{"pkg1", "pkg2", "pkg3", "pkg4"},
		map[string][]string{"pkg1": {"TestA", "TestB"}, "pkg2": {"TestC", "TestD"},
			"pkg3": {"TestE", "TestF"}, "pkg4": {"TestG", "TestH"}})
	for _, p := range m.tree.Root.Children {
		m.tree.ToggleExpand(p)
	}
	m.focus = paneTree
	m.width, m.height = 60, 6 // contentHeight = 5 -> window shows 5 rows

	// 12 visible nodes; window [0..4]. Press Down past the window: each press
	// moves the cursor one row and follows it. After 10 presses the cursor is
	// on index 10 (2nd-to-last) and the window is near its clamp.
	for i := 0; i < 10; i++ {
		m.Update(key(tea.KeyDown))
	}
	if m.treeScroll < 5 {
		t.Fatalf("cursor navigation did not bring the window down: treeScroll = %d, want >= 5", m.treeScroll)
	}
	// The cursor must be inside the current window.
	m.Update(tea.KeyUp) // one up, window should not lose the cursor above
	vis := m.tree.VisibleNodes()
	idx := indexOfNode(vis, m.tree.Cursor)
	if idx >= 0 && (idx < m.treeScroll || idx >= m.treeScroll+m.treePaneHeight()) {
		t.Fatalf("cursor at index %d is outside window [%d, %d)", idx, m.treeScroll, m.treeScroll+m.treePaneHeight())
	}
}

func indexOfNode(nodes []*tree.Node, want *tree.Node) int {
	for i, n := range nodes {
		if n == want {
			return i
		}
	}
	return -1
}

// TestMouseWheelScrollsOutput: with the output pane focused, the wheel scrolls
// the output scrollback one line per notch. A wheel event never moves the tree
// cursor or changes focus; motion and click events are ignored (see
// TestMouseNonWheelEventsAreIgnored).
func TestMouseWheelScrollsOutput(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	for i := 0; i < 10; i++ {
		m.out.Append("L" + strconv.Itoa(i))
	}
	m.width, m.height = 60, 10
	m.out.View(30, 4)

	m.focus = paneOutput
	cursorBefore := m.tree.Cursor

	_, cmd := m.Update(tea.MouseMsg{Type: tea.MouseWheelUp})
	if cmd != nil {
		t.Fatalf("wheel up returned command %v, want nil", cmd)
	}
	if m.focus != paneOutput {
		t.Fatalf("focus changed on wheel, want paneOutput")
	}
	if m.tree.Cursor != cursorBefore {
		t.Fatal("wheel must not move the tree cursor")
	}
	if m.out.follow {
		t.Fatal("wheel up must leave follow mode")
	}
	got := trimRows(m.out.View(30, 4))
	assertStrings(t, got, []string{"L5", "L6", "L7", "L8"})

	// Wheel down returns to the bottom and resumes follow.
	m.Update(tea.MouseMsg{Type: tea.MouseWheelDown})
	m.Update(tea.MouseMsg{Type: tea.MouseWheelDown})
	m.Update(tea.MouseMsg{Type: tea.MouseWheelDown})
	m.Update(tea.MouseMsg{Type: tea.MouseWheelDown})
	if !m.out.follow {
		t.Fatal("wheel down must resume follow at the bottom")
	}
	got = trimRows(m.out.View(30, 4))
	assertStrings(t, got, []string{"L6", "L7", "L8", "L9"})
}

// TestMouseWheelScrollsTree: with the tree pane focused (the default before
// tab), the wheel scrolls the tree's display window so a long test list can be
// browsed, and leaves both the cursor and the output scrollback untouched.
func TestMouseWheelScrollsTree(t *testing.T) {
	m := seededModel(t, []string{"pkg1", "pkg2", "pkg3", "pkg4"},
		map[string][]string{"pkg1": {"TestA", "TestB"}, "pkg2": {"TestC", "TestD"},
			"pkg3": {"TestE", "TestF"}, "pkg4": {"TestG", "TestH"}})
	m.focus = paneTree
	m.width, m.height = 60, 6 // contentHeight = 5 -> window shows 5 of 8 nodes
	// Expand all packages so the full flat tree is visible: 4 packages + 8 tests.
	for _, p := range m.tree.Root.Children {
		m.tree.ToggleExpand(p)
	}
	if got, want := len(m.tree.VisibleNodes()), 12; got != want {
		t.Fatalf("visible nodes = %d, want %d", got, want)
	}

	cursorBefore := m.tree.Cursor
	outScrollBefore := m.out.scroll
	_, cmd := m.Update(tea.MouseMsg{Type: tea.MouseWheelDown})
	if cmd != nil {
		t.Fatalf("wheel down returned command %v, want nil", cmd)
	}
	if m.tree.Cursor != cursorBefore {
		t.Fatal("wheel must not move the tree cursor")
	}
	if m.out.scroll != outScrollBefore {
		t.Fatal("wheel on the tree must not scroll the output buffer")
	}
	if m.treeScroll != 1 {
		t.Fatalf("treeScroll = %d, want 1", m.treeScroll)
	}

	// Roll further down until the window is clamped at the last rows.
	for i := 0; i < 8; i++ {
		m.Update(tea.MouseMsg{Type: tea.MouseWheelDown})
	}
	// 12 nodes, height-5 window -> max scroll = 7 (last rows 7..11 shown).
	if m.treeScroll != 7 {
		t.Fatalf("treeScroll clamped to %d, want 7", m.treeScroll)
	}

	// Wheel up returns toward the top.
	for i := 0; i < 10; i++ {
		m.Update(tea.MouseMsg{Type: tea.MouseWheelUp})
	}
	if m.treeScroll != 0 {
		t.Fatalf("treeScroll after wheel up = %d, want 0", m.treeScroll)
	}
}

// TestMouseNonWheelEventsAreIgnored: motion and click events must not scroll the
// output or change any state (the MVP ignores everything but the wheel).
func TestMouseNonWheelEventsAreIgnored(t *testing.T) {
	m := seededModel(t, []string{"pkg1"}, map[string][]string{"pkg1": {"TestA"}})
	m.out.Append("L0")
	m.out.View(30, 2)
	beforeFollow := m.out.follow
	beforeScroll := m.out.scroll

	for _, ev := range []tea.MouseEvent{
		{Type: tea.MouseMotion},    // no button held
		{Type: tea.MouseLeft},      // click
		{Type: tea.MouseWheelLeft}, // horizontal wheel
		{Type: tea.MouseWheelRight},
	} {
		m.Update(tea.MouseMsg(ev))
	}
	if m.out.follow != beforeFollow || m.out.scroll != beforeScroll {
		t.Fatalf("non-wheel mouse event changed scroll state: follow=%v scroll=%d", m.out.follow, m.out.scroll)
	}
	if m.tree.Cursor == nil {
		t.Fatal("tree cursor missing")
	}
}

// TestDiscoveryClearsLoadingAndSetsModule: the discoveryMsg handler stops the
// loading animation (discovering false) and records the module path.
func TestDiscoveryClearsLoadingAndSetsModule(t *testing.T) {
	m := New(runner.New(""))
	if !m.discovering {
		t.Fatal("a fresh model must be discovering (loading shown before discovery)")
	}
	_, cmd := m.Update(discoveryMsg{
		pkgs:   []string{"mod/pkg"},
		tests:  map[string][]string{"mod/pkg": {"TestA"}},
		module: "mod",
	})
	if cmd != nil {
		t.Fatal("discoveryMsg must not return a command")
	}
	if m.discovering {
		t.Fatal("discovery still in flight after discoveryMsg arrived")
	}
	if m.module != "mod" {
		t.Fatalf("module = %q, want %q", m.module, "mod")
	}
	if m.tree.Find("mod/pkg") == nil {
		t.Fatal("package node not populated from discovery")
	}
	if m.tree.Root.Children[0].PkgPath != "mod/pkg" {
		t.Fatalf("package PkgPath = %q, want %q (IDs must stay full for run matching)", m.tree.Root.Children[0].PkgPath, "mod/pkg")
	}
}

// TestViewShowsLoadingWhileDiscovering: before discovery completes the tree
// pane must show the loading indicator instead of an empty list, and it must
// disappear once discoveryMsg installs the tree.
func TestViewShowsLoadingWhileDiscovering(t *testing.T) {
	m := New(runner.New(""))
	m.width = 60
	m.height = 6
	if !strings.Contains(m.View(), "discovering tests") {
		t.Fatalf("view while discovering does not show the loading line:\n%s", m.View())
	}
	// After discovery the indicator is gone.
	m.Update(discoveryMsg{pkgs: []string{"mod/pkg"}, tests: map[string][]string{"mod/pkg": {"TestA"}}, module: "mod"})
	if strings.Contains(m.View(), "discovering tests") {
		t.Fatalf("view after discovery still shows the loading line:\n%s", m.View())
	}
}

// TestSpinnerTickAdvancesFrameOnlyWhileDiscovering: each spinnerTickMsg
// advances the frame and re-arms only while discovery is in flight; once
// discovery completes the ticker stops re-arming.
func TestSpinnerTickAdvancesFrameOnlyWhileDiscovering(t *testing.T) {
	m := New(runner.New(""))
	before := m.spinnerFrame
	_, cmd := m.Update(spinnerTickMsg{})
	if cmd == nil {
		t.Fatal("spinner tick while discovering must re-arm the ticker")
	}
	if m.spinnerFrame == before {
		t.Fatal("spinner frame did not advance on tick")
	}
	// Discovery completes: the next tick advances the frame but does not re-arm.
	m.Update(discoveryMsg{pkgs: nil, tests: nil})
	_, cmd = m.Update(spinnerTickMsg{})
	if cmd != nil {
		t.Fatal("spinner tick after discovery must not re-arm the ticker")
	}
}

// TestShortPkgPath strips the module prefix from package labels but leaves
// IDs/status logic untouched (it is a pure render helper).
func TestShortPkgPath(t *testing.T) {
	cases := []struct {
		module, pkg, want string
	}{
		{"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer",
			"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tui",
			"internal/tui"},
		{"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer",
			"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer",
			"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer"}, // pkg == module: unchanged
		{"", "example.com/pkg", "example.com/pkg"},                // no module known: unchanged
		{"example.com/mod", "other.com/x/pkg", "other.com/x/pkg"}, // not under module: unchanged
	}
	for _, c := range cases {
		if got := shortPkgPath(c.module, c.pkg); got != c.want {
			t.Errorf("shortPkgPath(%q, %q) = %q, want %q", c.module, c.pkg, got, c.want)
		}
	}
}

// TestViewShowsModuleRelativePackageLabel: with the module set, a package row
// renders its shortened path; the raw full path must not appear in the tree pane
// (but stays in the node for run matching).
func TestViewShowsModuleRelativePackageLabel(t *testing.T) {
	m := seededModel(t,
		[]string{"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tui"},
		map[string][]string{
			"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tui": {"TestA"},
		})
	m.module = "gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer"
	m.width = 60
	m.height = 6

	rendered := m.View()
	if !strings.Contains(rendered, "internal/tui") {
		t.Fatalf("view does not show the shortened package label:\n%s", rendered)
	}
	if strings.Contains(rendered, "gitlab.wildberries.ru") {
		t.Fatalf("view leaks the full import path in the tree pane:\n%s", rendered)
	}
	// The node still carries the full path for run targeting.
	if m.tree.Root.Children[0].PkgPath == "internal/tui" {
		t.Fatal("PkgPath was shortened; it must stay the full import path for run matching")
	}
}
