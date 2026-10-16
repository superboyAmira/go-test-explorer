package tui

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/runner"
	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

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
func fixtureModel(t *testing.T) *Model {
	t.Helper()
	m := New(runner.New(fixtureDir(t)))
	msg := m.Init()()
	dm, ok := msg.(discoveryMsg)
	if !ok {
		t.Fatalf("Init returned %T, want discoveryMsg", msg)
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
			m.Update(eventMsg{ev: ev})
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
		"example.com/fakemod/pkg1::TestPasses":               tree.StatusPassed,
		"example.com/fakemod/pkg1::TestSkipped":              tree.StatusSkipped,
		"example.com/fakemod/pkg1::TestWithSubtests":         tree.StatusPassed,
		"example.com/fakemod/pkg1::TestWithSubtests/first":   tree.StatusPassed,
		"example.com/fakemod/pkg1::TestWithSubtests/second":  tree.StatusPassed,
		"example.com/fakemod/pkg1::TestWithSubtests/second/a": tree.StatusPassed,
		"example.com/fakemod/pkg1::TestWithSubtests/second/a/b": tree.StatusPassed,
		"example.com/fakemod/pkg2::TestFails":                tree.StatusFailed,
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
	for _, line := range m.out.Lines() {
		if strings.Contains(line, "boom") {
			sawBoom = true
		}
	}
	if !sawBoom {
		t.Errorf("output buffer does not contain the failing test output: %q", m.out.Lines())
	}
}

func TestIntegrationAbortResetsRunningToNotRun(t *testing.T) {
	m := fixtureModel(t)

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

	// Abort exactly as the esc/ctrl+c handler does while a run is in progress:
	// call the model's cancel func (kills the go test process group).
	if m.cancel == nil {
		t.Fatal("cancel is nil while running; abort would be a no-op")
	}
	m.userCanceled = true
	m.cancel()

	// Drain until the terminating EventRunFinished flips the state to idle.
	for {
		ev, ok := <-m.runner.Events()
		if !ok {
			t.Fatal("events channel closed unexpectedly")
		}
		m.Update(eventMsg{ev: ev})
		if m.state == stateIdle {
			break
		}
	}

	// Running nodes were reverted to NotRun; no node may remain Running.
	if m.state != stateIdle {
		t.Fatalf("state after abort = %v, want idle", m.state)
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