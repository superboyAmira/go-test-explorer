package tui

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/runner"
	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

// teaKeyEsc returns a tea.KeyMsg for the Esc key, for driving Update directly.
func teaKeyEsc() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyEsc} }

// fixtureDir resolves the fakemod fixture module relative to this test file,
// following the project convention that fixtures resolve from the test file's
// directory, never from the cwd.
func fixtureDir(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	return filepath.Join(filepath.Dir(thisFile), "..", "runner", "testdata", "fakemod")
}

// fixtureModel builds a Model backed by a real runner on the fixture module and
// runs Init's discovery command, feeding the result through Update so the tree
// is populated exactly as it is on a real launch. No terminal is required.
// Init now returns a batch (discovery + loading spinner); the discovery cmd is
// extracted from it and executed, while the inert spinner cmd is skipped.
func fixtureModel(t *testing.T) *Model {
	t.Helper()
	m := New(runner.New(fixtureDir(t)))
	msg := m.Init()()

	var dm discoveryMsg
	switch v := msg.(type) {
	case discoveryMsg:
		dm = v
	case tea.BatchMsg:
		var found bool
		for _, c := range v {
			res := c()
			if cand, ok := res.(discoveryMsg); ok {
				dm = cand
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("Init batch contained no discoveryMsg")
		}
	default:
		t.Fatalf("Init returned %T, want discoveryMsg or batch", msg)
	}
	m.Update(dm)
	return m
}

// runToCompletion starts a run-all on m through the model's run path and then
// applies every event from the runner's channel through Update until the run
// finishes (state back to idle), mimicking the bubbletea loop with no rendering.
func runToCompletion(t *testing.T, m *Model) {
	t.Helper()
	runCmd := m.runAll()
	if runCmd == nil {
		t.Fatal("runAll returned a nil command")
	}
	switch msg := runCmd().(type) {
	case runStartedMsg:
		m.Update(msg)
	case runErrMsg:
		t.Fatalf("run did not start: %v", msg.err)
	default:
		t.Fatalf("run command returned %T, want runStartedMsg", msg)
	}
	for {
		select {
		case ev, ok := <-m.runner.Events():
			if !ok {
				t.Fatal("events channel closed unexpectedly")
			}
			_, cmd := m.Update(ev)
			// The re-arm contract (pinned at integration level; the unit pin
			// is TestEventMsgReArmsDrain): a non-terminating event while a run
			// is in progress must return a re-armed drain cmd. nil is allowed
			// only once the terminating EventRunFinished has flipped the state
			// to idle.
			if cmd == nil && m.state == stateRunning {
				t.Fatal("eventMsg did not re-arm the drain: nil cmd while state is still running")
			}
			if m.state == stateIdle {
				return
			}
		case <-time.After(120 * time.Second):
			t.Fatal("runToCompletion: no terminating EventRunFinished within 120s; run events were dropped")
		}
	}
}

func TestIntegrationFullCycle(t *testing.T) {
	m := fixtureModel(t)

	// Discovery populated the tree with the fixture's two packages.
	if len(m.tree.Root.Children) != 2 {
		t.Fatalf("discovered %d packages, want 2: %#v", len(m.tree.Root.Children), m.tree.Root.Children)
	}
	if m.tree.Root.Children[0].PkgPath != "example.com/fakemod/pkg1" ||
		m.tree.Root.Children[1].PkgPath != "example.com/fakemod/pkg2" {
		t.Fatalf("unexpected package order: %q, %q", m.tree.Root.Children[0].PkgPath, m.tree.Root.Children[1].PkgPath)
	}

	runToCompletion(t, m)

	if m.state != stateIdle {
		t.Fatalf("state after run = %v, want idle", m.state)
	}

	// Each test/subtest in the fixture reaches its known terminal status.
	want := map[string]tree.Status{
		"example.com/fakemod/pkg1::TestPasses":                  tree.StatusPassed,
		"example.com/fakemod/pkg1::TestSkipped":                 tree.StatusSkipped,
		"example.com/fakemod/pkg1::TestWithSubtests":            tree.StatusPassed,
		"example.com/fakemod/pkg1::TestWithSubtests/first":      tree.StatusPassed,
		"example.com/fakemod/pkg1::TestWithSubtests/second":     tree.StatusPassed,
		"example.com/fakemod/pkg1::TestWithSubtests/second/a":   tree.StatusPassed,
		"example.com/fakemod/pkg1::TestWithSubtests/second/a/b": tree.StatusPassed,
		"example.com/fakemod/pkg2::TestFails":                   tree.StatusFailed,
	}
	for id, wantStatus := range want {
		node := m.tree.Find(id)
		if node == nil {
			t.Errorf("node %q not in the tree after the run", id)
			continue
		}
		if node.Status != wantStatus {
			t.Errorf("node %q status = %v, want %v", id, node.Status, wantStatus)
		}
	}
	// No node may be left Running after a cleanly finished run.
	for _, pkg := range m.tree.Root.Children {
		for _, c := range pkg.Children {
			if c.Status == tree.StatusRunning {
				t.Errorf("test %q still Running after a finished run", c.Name)
			}
		}
	}

	// Package statuses are derived: pkg1 all-terminal -> Passed, pkg2 with a
	// failing test -> Failed.
	if got := m.tree.StatusOf(m.tree.Find("example.com/fakemod/pkg1")); got != tree.StatusPassed {
		t.Errorf("pkg1 status = %v, want Passed", got)
	}
	if got := m.tree.StatusOf(m.tree.Find("example.com/fakemod/pkg2")); got != tree.StatusFailed {
		t.Errorf("pkg2 status = %v, want Failed", got)
	}
	// The output buffer captured at least the failing test's output line.
	sawBoom := false
	for _, line := range m.out.lines {
		if strings.Contains(line, "boom") {
			sawBoom = true
		}
	}
	if !sawBoom {
		t.Errorf("output buffer does not contain the failing test output: %q", m.out.lines)
	}
}

func TestIntegrationAbortResetsRunningToNotRun(t *testing.T) {
	m := fixtureModel(t)

	// Drive the run on pkg2 only (TestSleeps + TestFails): TestSleeps sleeps
	// ~2s, so it is guaranteed to still be in StatusRunning when the esc key
	// arrives, regardless of fixture timing. This makes the revert assertion
	// deterministic rather than a fallback t.Log.
	testNode := m.tree.Find("example.com/fakemod/pkg2::TestSleeps")
	if testNode == nil {
		t.Fatal("TestSleeps not in the tree after discovery")
	}
	runCmd := m.runNode(testNode)
	if runCmd == nil {
		t.Fatal("runNode returned a nil command")
	}
	switch msg := runCmd().(type) {
	case runStartedMsg:
		m.Update(msg)
	case runErrMsg:
		t.Fatalf("run did not start: %v", msg.err)
	default:
		t.Fatalf("run command returned %T, want runStartedMsg", msg)
	}

	// Abort via the esc key path (exactly as a user would press esc while a
	// run is in progress): this sets userCanceled=true and calls m.cancel().
	m.Update(teaKeyEsc())
	if !m.userCanceled {
		t.Fatal("esc key while running must set userCanceled=true")
	}
	// TestSleeps was marked Running by markRunning at run start and, being a
	// ~2s test, must still be Running at this point (esc arrives well before
	// it finishes).
	if got := testNode.Status; got != tree.StatusRunning {
		t.Fatalf("TestSleeps status at abort time = %v, want Running (the run must still be in flight)", got)
	}

	// Drain until the terminating EventRunFinished flips the state to idle.
	// Track whether we saw a cancel marker: an EventRunError with "canceled"
	// in the message, or a RunFinished with non-nil ExitErr.
	sawCancelMarker := false
	aborted := false
	var sawRunningNode *tree.Node
	for !aborted {
		select {
		case ev, ok := <-m.runner.Events():
			if !ok {
				t.Fatal("events channel closed unexpectedly")
			}
			if ev.Kind == runner.EventRunError && ev.Err != nil &&
				strings.Contains(ev.Err.Error(), "canceled") {
				sawCancelMarker = true
			}
			if ev.Kind == runner.EventRunFinished && ev.ExitErr != nil {
				sawCancelMarker = true
			}
			m.Update(ev)
			// Record a node observed in StatusRunning before the run ends,
			// so we can assert the cancel reverted it to NotRun.
			if sawRunningNode == nil {
				for _, pkg := range m.tree.Root.Children {
					for _, c := range pkg.Children {
						if c.Kind == tree.KindTest && c.Status == tree.StatusRunning {
							sawRunningNode = c
							break
						}
					}
					if sawRunningNode != nil {
						break
					}
				}
			}
			if m.state == stateIdle {
				aborted = true
			}
		case <-time.After(30 * time.Second):
			t.Fatal("no terminating EventRunFinished within 30s")
		}
	}

	// The cancel marker must have appeared: either an EventRunError with
	// "canceled" or a non-nil ExitErr on the RunFinished event.
	if !sawCancelMarker {
		t.Error("abort must produce a cancel marker (EventRunError 'canceled' or non-nil ExitErr)")
	}
	// TestSleeps was guaranteed to be Running at abort time (asserted above);
	// the canceled finish must have reverted it to NotRun via ResetToNotRun.
	if got := testNode.Status; got != tree.StatusNotRun {
		t.Errorf("TestSleeps status after abort = %v, want NotRun (reverted by the canceled finish)", got)
	}
	if sawRunningNode != nil {
		if got := sawRunningNode.Status; got != tree.StatusNotRun {
			t.Errorf("node %q status after abort = %v, want NotRun (reverted by the canceled finish)", sawRunningNode.FullName, got)
		}
	}
	for _, pkg := range m.tree.Root.Children {
		for _, c := range pkg.Children {
			if c.Status == tree.StatusRunning {
				t.Errorf("test %q still Running after abort", c.Name)
			}
		}
		if got := m.tree.StatusOf(pkg); got == tree.StatusRunning {
			t.Errorf("package %q status Running after abort", pkg.Name)
		}
	}
}

func TestSlashInName(t *testing.T) {
	m := seededModel(t, []string{"pkg"}, map[string][]string{"pkg": {"TestCases"}})
	for _, name := range []string{"TestCases", "TestCases/43/44", "TestCases/43/44/child"} {
		m.applyEvent(runner.Event{Kind: runner.EventTestStarted, Pkg: "pkg", Test: name})
	}
	for _, name := range []string{"TestCases/43/44/child", "TestCases/43/44", "TestCases"} {
		m.applyEvent(runner.Event{Kind: runner.EventTestPassed, Pkg: "pkg", Test: name})
	}
	node := m.tree.Find(nodeID("pkg", "TestCases/43/44"))
	if node == nil || node.Name != "43/44" || len(node.Children) != 1 {
		t.Fatalf("unexpected subtest: %+v", node)
	}
	if m.tree.CountByStatus()[tree.StatusPassed] != 3 || m.tree.StatusOf(m.tree.Find("pkg")) != tree.StatusPassed {
		t.Fatal("slash in subtest name changed package result")
	}
}

func TestFinishCleanup(t *testing.T) {
	m := seededModel(t, []string{"pkg"}, map[string][]string{"pkg": {"TestA", "TestB", "TestC"}})
	m.state = stateRunning
	m.markRunning(m.tree.Root)
	ch := make(chan runner.Event, 6)
	ch <- runner.Event{Kind: runner.EventTestPassed, Pkg: "pkg", Test: "TestA"}
	ch <- runner.Event{Kind: runner.EventTestFailed, Pkg: "pkg", Test: "TestB"}
	ch <- runner.Event{Kind: runner.EventRunError, Err: errors.New("test timed out after 1s")}
	ch <- runner.Event{Kind: runner.EventRunFinished, ExitErr: errors.New("exit status 1")}
	ch <- runner.Event{Kind: runner.EventTestStarted, Pkg: "pkg", Test: "TestC"}

	_, next := m.Update(waitForActivity(ch, true)())
	if next != nil || m.state != stateIdle || len(ch) != 1 {
		t.Fatal("the batch should stop exactly at the end of the current run")
	}
	if m.err == nil || !strings.Contains(m.statusBar(100), "timed out after 1s") {
		t.Fatalf("lost specific timeout diagnostic: %v", m.err)
	}
	for name, want := range map[string]tree.Status{"TestA": tree.StatusPassed, "TestB": tree.StatusFailed, "TestC": tree.StatusNotRun} {
		if got := m.tree.Find(nodeID("pkg", name)).Status; got != want {
			t.Errorf("%s status = %v, want %v", name, got, want)
		}
	}
}

// TestIntegrationRunStartedMsgClearsUserCanceled verifies that a real runNode
// call clears userCanceled, so a stale flag from a previous canceled run
// cannot affect the next run.
func TestIntegrationRunStartedMsgClearsUserCanceled(t *testing.T) {
	m := fixtureModel(t)
	// Simulate a stale flag left over from a previous canceled run.
	m.userCanceled = true

	// A real run: runNode clears userCanceled when it starts the run.
	runCmd := m.runAll()
	if runCmd == nil {
		t.Fatal("runAll returned a nil command")
	}
	switch msg := runCmd().(type) {
	case runStartedMsg:
		m.Update(msg)
	case runErrMsg:
		t.Fatalf("run did not start: %v", msg.err)
	default:
		t.Fatalf("run command returned %T, want runStartedMsg", msg)
	}
	if m.userCanceled {
		t.Error("userCanceled must be false after a real run starts (runNode clears it)")
	}
	if m.state != stateRunning {
		t.Fatalf("state after run start = %v, want running", m.state)
	}
	// Drain to completion so the run does not leak into other tests.
	for {
		select {
		case ev, ok := <-m.runner.Events():
			if !ok {
				return
			}
			m.Update(ev)
			if m.state == stateIdle {
				return
			}
		case <-time.After(30 * time.Second):
			return
		}
	}
}

// Drive the same commands and batches as Bubble Tea, including the final
// transition to idle. A run must not need another read after its terminator.
func TestEventDrain(t *testing.T) {
	m := fixtureModel(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for cmd := m.runAll(); cmd != nil; {
			_, cmd = m.Update(cmd())
		}
	}()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("timed out draining the event stream")
	}
	if m.state != stateIdle || m.runner.Running() {
		t.Fatal("run did not finish")
	}
	counts := m.tree.CountByStatus()
	if counts[tree.StatusPassed] != 7 || counts[tree.StatusSkipped] != 1 || counts[tree.StatusFailed] != 1 {
		t.Fatalf("unexpected test counts: %v", counts)
	}
}
