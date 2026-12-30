package tui

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/runner"
	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

// Init kicks off discovery in a cmd (so the UI never blocks). Its result arrives as a
// discoveryMsg, alongside the module path it discovered. A 30-second deadline
// bounds the call: a slow or stalled go toolchain surfaces a discovery error
// instead of leaving an empty tree forever. A loading spinner ticks while
// discovery is in flight (spinnerTickMsg re-arms itself until discoveryMsg
// arrives) so the empty startup is never silent.
//
// Note: the deadline is tied to the Init command's context, not to the
// bubbletea program lifecycle. If the user quits during discovery (esc when
// idle is a no-op, so the only quit path is ctrl+c when idle), the discovery
// child keeps running up to the 30 s tail before the process exits. This is
// acceptable for the MVP: discovery is a single one-shot call on startup and
// the process exits immediately after the program closes.
const discoveryTimeout = 30 * time.Second

// spinInterval is the period between loading-spinner frames.
const spinInterval = 100 * time.Millisecond

func (m *Model) Init() tea.Cmd {
	r := m.runner
	discover := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), discoveryTimeout)
		defer cancel()
		pkgs, tests, module, err := r.Discover(ctx, "")
		if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return discoveryMsg{err: fmt.Errorf("tui: discovery timed out after %s: %w", discoveryTimeout, err)}
		}
		return discoveryMsg{pkgs: pkgs, tests: tests, module: module, err: err}
	}
	// Kick off discovery and the loading spinner together: discovery runs in a
	// cmd so the UI never blocks, and the spinner re-arms itself until
	// discoveryMsg flips m.discovering.
	return tea.Batch(discover, spinnerTick())
}

// spinnerTickMsg is fired by the idle scheduler each spinInterval while
// discovery is in flight; it advances the loading-spinner frame.
type spinnerTickMsg struct{}

// A setup tick comes from the run's event reader, independently of discovery.
type preparationTickMsg struct{}

// spinnerTick returns the cmd that schedules the next spinnerTickMsg. It is
// re-armed from the handler only while m.discovering, so it stops firing once
// discovery completes.
func spinnerTick() tea.Cmd {
	return tea.Tick(spinInterval, func(time.Time) tea.Msg { return spinnerTickMsg{} })
}

// Update drives the model in response to a bubbletea message. All state
// mutation happens here on the update goroutine.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case spinnerTickMsg:
		m.spinnerFrame++
		if m.discovering {
			return m, spinnerTick()
		}
		return m, nil

	case tea.KeyMsg:
		return m.updateKey(msg)

	case tea.MouseMsg:
		// The mouse wheel scrolls the focused pane: the tree when the tree pane
		// is focused, its scrollback when the output pane is focused. One line
		// per notch. Mouse motion and click events are ignored (the MVP has no
		// click targets or drag selection).
		switch msg.Type {
		case tea.MouseWheelUp:
			if m.focus == paneTree {
				m.scrollTree(-1)
			} else {
				m.out.ScrollUp(1)
			}
		case tea.MouseWheelDown:
			if m.focus == paneTree {
				m.scrollTree(1)
			} else {
				m.out.ScrollDown(1)
			}
		}
		return m, nil

	case discoveryMsg:
		return m.updateDiscovery(msg)

	case runStartedMsg:
		// Run was accepted: begin draining the events channel.
		m.runAccepted = true
		// Reset the output buffer only now that the run has been accepted
		// (validation passed). If we reset in runNode before the command runs,
		// a validation error would wipe the previous run's output for a run
		// that never started.
		m.out.Reset()
		m.packageFailures = nil
		m.preparingSince = time.Now()

	case preparationTickMsg:
		m.spinnerFrame++

	case runErrMsg:
		m.state = stateIdle
		m.preparingSince = time.Time{}
		m.cancel = nil
		// Clear userCanceled too: a validation error means the run never
		// started; leaving the flag set would apply the canceled-finish
		// revert (ResetToNotRun) to the NEXT run's normal finish.
		m.userCanceled = false
		// Reset only the nodes this cycle marked Running: when the run was
		// accepted (runAccepted) its terminating EventRunFinished already
		// handled the revert, so a too-late runErrMsg must not wipe the
		// statuses delivered by an already-finished (canceled or normally
		// ended) run. Capture runAccepted before clearing it so the gate
		// sees the pre-reset value.
		accepted := m.runAccepted
		m.runAccepted = false
		if !accepted {
			m.tree.ResetToNotRun()
		}
		m.err = msg.err
		return m, nil

	case runner.Event:
		m.applyEvent(msg)
	case eventBatch:
		for _, ev := range msg {
			m.applyEvent(ev)
		}
	default:
		return m, nil
	}
	if m.state == stateRunning {
		return m, waitForActivity(m.runner.Events(), m.preparing())
	}
	return m, nil
}

// updateKey routes a decoded key action to the right model operation.
func (m *Model) updateKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch decodeKey(msg) {
	case keyUp:
		if m.focus == paneTree {
			m.tree.MoveCursor(-1)
			m.ensureCursorVisible()
		} else {
			m.out.ScrollUp(1)
		}
	case keyDown:
		if m.focus == paneTree {
			m.tree.MoveCursor(1)
			m.ensureCursorVisible()
		} else {
			m.out.ScrollDown(1)
		}
	case keyToggleExpand:
		if m.focus == paneTree {
			m.tree.ToggleExpand(m.tree.Cursor)
		}
	case keyEnter:
		if m.focus == paneTree && m.state == stateIdle && m.tree.Cursor != nil {
			return m, m.runNode(m.tree.Cursor)
		}
		// Running, or focused on output: Enter does not re-trigger a run.
	case keyEsc:
		if m.state == stateRunning && m.cancel != nil {
			m.cancel()
			m.userCanceled = true
		}
		// Esc when idle is a no-op: never quit the app accidentally.
	case keyCtrlC:
		if m.state == stateRunning && m.cancel != nil {
			m.cancel()
			m.userCanceled = true
		} else {
			return m, tea.Quit
		}
	case keyPageUp:
		m.out.PageUp()
	case keyPageDown:
		m.out.PageDown()
	case keyTab:
		if m.focus == paneTree {
			m.focus = paneOutput
		} else {
			m.focus = paneTree
		}
	case keyRunAll:
		if m.state == stateIdle && m.focus == paneTree {
			return m, m.runAll()
		}
	}
	return m, nil
}

// updateDiscovery builds the module-relative tree and stops the spinner. Keep successful
// packages selectable even when another package failed to build.
func (m *Model) updateDiscovery(msg discoveryMsg) (tea.Model, tea.Cmd) {
	m.discovering = false
	if msg.err != nil {
		m.err = errors.New("discovery failed - see output")
		if len(msg.pkgs) > 0 {
			m.err = errors.New("partial discovery - see output")
		}
		for _, line := range strings.Split(msg.err.Error(), "\n") {
			m.out.Append(strings.ReplaceAll(line, "\t", "    "))
		}
	}
	m.tree.SetModulePackages(msg.module, msg.pkgs, msg.tests)
	if len(msg.pkgs) > 0 {
		m.tree.Cursor = m.tree.Root.Children[0]
	}
	return m, nil
}

type eventBatch []runner.Event

// Block for the first event only. Drain a bounded batch of already queued
// events per render so verbose tests leave room for keyboard and mouse input.
func waitForActivity(ch <-chan runner.Event, preparing bool) tea.Cmd {
	return func() tea.Msg {
		// Race the next frame against the next event in a single reader.
		// Once tests start the nil timer disables ticks for the rest of the run.
		var tick <-chan time.Time
		if preparing {
			tick = time.After(spinInterval)
		}
		var first runner.Event
		select {
		case <-tick:
			return preparationTickMsg{}
		case first = <-ch:
		}
		if first.Kind == runner.EventRunFinished || len(ch) == 0 {
			return first
		}
		const limit = 128
		batch := make(eventBatch, 1, limit)
		batch[0] = first
		for len(batch) < limit {
			select {
			case ev := <-ch:
				batch = append(batch, ev)
				if ev.Kind == runner.EventRunFinished {
					return batch
				}
			default:
				return batch
			}
		}
		return batch
	}
}

// runNode starts a run for the target(s) derived from n. It marks the
// affected nodes Running, clears the error, and returns the command that
// starts the run. The output buffer is reset in the runStartedMsg handler
// (after Run validation has passed), not here, so a validation error does
// not wipe the previous run's output. Repeated runs are blocked by the
// caller (Enter and r are ignored unless the state is idle). The returned
// command captures only immutable inputs (the runner, the targets, the
// cancel pair) rather than the Model: bubbletea runs commands on separate
// goroutines, where reading Model fields would race Update.
func (m *Model) runNode(n *tree.Node) tea.Cmd {
	targets := m.targetsFor(n)
	m.markRunning(n)
	m.err = nil
	m.state = stateRunning
	m.userCanceled = false
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	r := m.runner
	return func() tea.Msg {
		if err := r.Run(ctx, targets); err != nil {
			cancel()
			return runErrMsg{err: err}
		}
		return runStartedMsg{}
	}
}

// runAll starts a run of every package in the repo (./... with no -run).
func (m *Model) runAll() tea.Cmd {
	return m.runNode(m.tree.Root)
}

// targetsFor builds the runner.Target list for a tree node following the
// "targeted run" rules:
//   - a test:      `^(Test)$`
//   - a subtest:   `^(Test)$/^(sub)$/^(a)$` (each segment QuoteMeta'd)
//   - a folder: all its discovered packages, without a test filter
//   - a package:   `^(T1|T2|...)$` (union of its top-level test names)
//   - the root/all: `./...` with an empty Run.
func (m *Model) targetsFor(n *tree.Node) []runner.Target {
	if n == nil || n == m.tree.Root {
		return []runner.Target{{Pkg: "./...", Run: ""}}
	}
	switch n.Kind {
	case tree.KindFolder:
		var targets []runner.Target
		n.ForEachPackage(func(pkg *tree.Node) {
			targets = append(targets, runner.Target{Pkg: pkg.PkgPath})
		})
		return targets
	case tree.KindPackage:
		return []runner.Target{{Pkg: n.PkgPath, Run: unionRun(n)}}
	case tree.KindTest:
		return []runner.Target{{Pkg: n.PkgPath, Run: singleRun(n.Name)}}
	case tree.KindSubtest:
		return []runner.Target{{Pkg: n.PkgPath, Run: subtestRun(n.FullName)}}
	}
	return nil
}

// Only the selected test and its descendants, or the tests under a selected
// folder or package, take part in the run. Container nodes derive their status.
func (m *Model) markRunning(n *tree.Node) {
	if n == nil {
		n = m.tree.Root
	}
	if n.Kind == tree.KindTest || n.Kind == tree.KindSubtest {
		n.Status = tree.StatusRunning
		if pkg := m.tree.Find(n.PkgPath); pkg != nil {
			pkg.PackageError = nil
		}
	} else {
		n.ForEachPackage(func(pkg *tree.Node) { pkg.PackageError = nil })
	}
	tree.ForEachTest(n, func(test *tree.Node) { test.Status = tree.StatusRunning })
}

// applyEvent updates the tree and output buffer from one runner event. It is
// separated so tests can drive event handling directly without a real run.
func (m *Model) applyEvent(ev runner.Event) {
	status, isTest := eventStatus(ev.Kind)
	if isTest {
		m.preparingSince = time.Time{}
		m.tree.InsertTest(ev.Pkg, ev.Test)
		m.tree.SetStatus(nodeID(ev.Pkg, ev.Test), status)
		return
	}
	switch ev.Kind {
	case runner.EventPackageStarted:
		m.preparingSince = time.Now()
	case runner.EventOutput:
		m.out.Append(ev.Line)
	case runner.EventRunError:
		if ev.Err != nil && ev.Pkg != "" {
			m.preparingSince = time.Time{}
			pkg := m.tree.FailPackage(ev.Pkg, ev.Err)
			m.packageFailures = append(m.packageFailures, pkg)
		} else if ev.Err != nil {
			m.err = ev.Err
		}
	case runner.EventRunFinished:
		m.preparingSince = time.Time{}
		// Keep setup failures visible even if later packages produced many logs.
		for _, pkg := range m.packageFailures {
			m.out.Append(fmt.Sprintf("FAIL %s: %s", pkg.PkgPath, pkg.PackageError))
		}
		// A package can exit before every selected test starts. Keep
		// terminal results, but never show running nodes in an idle tree.
		m.tree.ResetToNotRun()
		if ev.ExitErr != nil && m.err == nil && len(m.packageFailures) == 0 && !m.userCanceled {
			m.err = fmt.Errorf("go test: %w", ev.ExitErr)
		}
		m.state = stateIdle
		m.cancel = nil
		m.userCanceled = false
		m.runAccepted = false
	}
}

// eventStatus maps a test-event kind to the tree status it sets, reporting
// whether the kind carries one. The false return for non-test kinds (output,
// run error/finished) keeps the mapping total, so a future test-event kind
// that forgets a case here is a compile-visible hole in isTest rather than a
// silent fall-through to the non-test arm of applyEvent.
func eventStatus(kind runner.EventKind) (tree.Status, bool) {
	switch kind {
	case runner.EventTestStarted:
		return tree.StatusRunning, true
	case runner.EventTestPassed:
		return tree.StatusPassed, true
	case runner.EventTestFailed:
		return tree.StatusFailed, true
	case runner.EventTestSkipped:
		return tree.StatusSkipped, true
	default:
		return tree.StatusNotRun, false
	}
}

// nodeID builds the tree node ID for a test/subtest: pkg + "::" + fullName,
// matching the separator used by the tree package.
func nodeID(pkg, full string) string {
	return pkg + "::" + full
}

// singleRun returns `^(Test)$` for a top-level test.
func singleRun(name string) string {
	return "^(" + regexp.QuoteMeta(name) + ")$"
}

// subtestRun returns `^(Test)$/^(sub)$/^(a)$` for a subtest path, each segment
// wrapped by singleRun.
func subtestRun(full string) string {
	segs := strings.Split(full, "/")
	for i, s := range segs {
		segs[i] = singleRun(s)
	}
	return strings.Join(segs, "/")
}

// unionRun returns `^(T1|T2|...)$` for a package node, the union of its
// top-level test names, each QuoteMeta'd. A package with no tests yields an
// empty Run; this only happens for undiscovered packages (discovery omits
// packages without tests), and means "no -run flag" for the runner.
func unionRun(n *tree.Node) string {
	var names []string
	for _, c := range n.Children {
		if c.Kind == tree.KindTest {
			names = append(names, regexp.QuoteMeta(c.Name))
		}
	}
	if len(names) == 0 {
		return ""
	}
	return "^(" + strings.Join(names, "|") + ")$"
}
