package tui

import (
	"errors"
	"strings"
	"testing"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/runner"
	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

func TestPackageFailureBeforeFirstTest(t *testing.T) {
	m := New(runner.New(""))
	const bad, good = "mod/suite/bad", "mod/suite/good"
	m.Update(discoveryMsg{
		module: "mod", pkgs: []string{bad, good},
		tests: map[string][]string{bad: {"TestJob"}, good: {"TestJob"}},
	})
	folder := m.tree.Cursor
	m.runNode(folder)
	defer m.cancel()
	m.Update(runStartedMsg{})
	m.Update(runner.Event{Kind: runner.EventRunError, Pkg: bad, Err: errors.New("setup failed: No such container")})
	m.Update(runner.Event{Kind: runner.EventPackageStarted, Pkg: good})
	if !m.preparing() {
		t.Fatal("the next package should start its own setup phase")
	}
	m.Update(eventBatch{
		{Kind: runner.EventTestStarted, Pkg: good, Test: "TestJob"},
		{Kind: runner.EventOutput, Pkg: good, Test: "TestJob", Line: "last test passed"},
		{Kind: runner.EventTestPassed, Pkg: good, Test: "TestJob"},
		{Kind: runner.EventRunFinished, ExitErr: errors.New("exit status 1")},
	})
	if m.tree.StatusOf(folder) != tree.StatusFailed || m.tree.StatusOf(m.tree.Find(bad)) != tree.StatusFailed ||
		m.tree.StatusOf(m.tree.Find(good)) != tree.StatusPassed {
		t.Fatal("package failure must be visible on the failed branch and its ancestors")
	}
	counts := m.tree.CountByStatus()
	if counts[tree.StatusFailed] != 0 || counts[tree.StatusNotRun] != 1 || counts[tree.StatusPassed] != 1 {
		t.Fatalf("a setup error must not count as a test failure: %v", counts)
	}
	if !strings.Contains(m.statusBar(120), "1 package error") ||
		!strings.Contains(m.out.View(100, 1), "FAIL "+bad+": setup failed: No such container") {
		t.Fatalf("missing summary: %s %v", m.statusBar(120), m.out.lines)
	}
	m.runNode(m.tree.Find(good))
	defer m.cancel()
	m.Update(runStartedMsg{})
	m.Update(runner.Event{Kind: runner.EventRunFinished})
	if m.tree.StatusOf(folder) != tree.StatusFailed || m.err != nil {
		t.Fatal("an unrelated rerun should preserve the tree error but reset the run summary")
	}
	m.runNode(m.tree.Find(nodeID(bad, "TestJob")))
	defer m.cancel()
	if m.tree.StatusOf(m.tree.Find(bad)) != tree.StatusRunning {
		t.Fatal("retry did not clear the prior setup error")
	}
}
