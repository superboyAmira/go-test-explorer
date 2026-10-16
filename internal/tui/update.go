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

// Init kicks off the initial discovery command: `go test -list '.*' ./...`
// runs in a cmd (so the UI never blocks), and its result arrives as a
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

// spinInterval is the period between loading-spinner frames while discovery is
// in flight. ~100 ms gives a smooth animation without taxing the event loop.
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
		return m, waitForActivity(m.runner.Events())

	case runErrMsg:
		m.state = stateIdle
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
		// runner.Event is the message type of the drained run events (the
		// runner package is not coupled to bubbletea, but a channel of
		// runner.Event is a valid tea.Msg; the wrapper type would only
		// add a type-assertion hop per event).
		m.applyEvent(msg)
		// Re-arm the drain unconditionally on every event while a run is
		// in progress: each drained event must be followed by another
		// waitForActivity cmd, otherwise the run's terminating
		// EventRunFinished can be left unread in the runner's buffer and
		// the TUI wedged in stateRunning forever (the runner drops the
		// terminator on a full buffer rather than blocking, so a dropped
		// terminator would never surface). A non-terminating event keeps
		// the state running and re-arms; EventRunFinished flips the state
		// to idle first, so the run stops re-arming exactly when it ends.
		if m.state == stateRunning {
			return m, waitForActivity(m.runner.Events())
		}
		return m, nil
	default:
		return m, nil
	}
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
		if m.focus == paneTree && m.state == stateIdle {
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

// updateDiscovery installs discovery results into the tree, records the module
// path for label shortening, and stops the loading spinner. A discovery error
// is surfaced in the status bar; discovery is no longer in flight either way.
func (m *Model) updateDiscovery(msg discoveryMsg) (tea.Model, tea.Cmd) {
	m.discovering = false
	m.module = msg.module
	if msg.err != nil {
		m.err = msg.err
		return m, nil
	}
	m.tree.SetPackages(msg.pkgs, msg.tests)
	if len(msg.pkgs) > 0 {
		m.tree.Cursor = m.tree.Root.Children[0]
	}
	return m, nil
}

// waitForActivity returns a cmd that blocks on the events channel until the
// next Event arrives and delivers it as a runner.Event message. This is the
// non-blocking "there is activity" pattern: from the bubbletea perspective the
// cmd is just an async operation that never blocks the event loop.
func waitForActivity(ch <-chan runner.Event) tea.Cmd {
	return func() tea.Msg {
		return <-ch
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
//   - a package:   `^(T1|T2|...)$` (union of its top-level test names)
//   - the root/all: `./...` with an empty Run.
func (m *Model) targetsFor(n *tree.Node) []runner.Target {
	if n == nil || n == m.tree.Root {
		return []runner.Target{{Pkg: "./...", Run: ""}}
	}
	switch n.Kind {
	case tree.KindPackage:
		return []runner.Target{{Pkg: n.PkgPath, Run: unionRun(n)}}
	case tree.KindTest:
		return []runner.Target{{Pkg: n.PkgPath, Run: singleRun(n.Name)}}
	case tree.KindSubtest:
		return []runner.Target{{Pkg: n.PkgPath, Run: subtestRun(n.FullName)}}
	}
	// n.Kind has only the three values above (nil and root are handled
	// before the switch), so the switch is exhaustive.
	return nil
}

// markRunning flips the affected nodes to Running, mirroring the targets that
// runNode will start. Package status is derived (StatusOf), not stored, so only
// test/subtest nodes are set. For the root/all case every package's top-level
// tests are marked. A subtest inserted mid-run by InsertTest/InsertSubtest is
// also walked (not just the direct test children), so a node created while the
// run is in flight starts out Running instead of NotRun until its first event.
func (m *Model) markRunning(n *tree.Node) {
	if n == nil || n == m.tree.Root {
		if m.tree.Root == nil {
			return
		}
		tree.ForEachTest(m.tree.Root, m.walkRunning)
		return
	}
	switch n.Kind {
	case tree.KindPackage:
		tree.ForEachTest(n, m.walkRunning)
	case tree.KindTest, tree.KindSubtest:
		m.walkRunning(n)
	}
}

// walkRunning sets n and every test-like descendant (KindTest or KindSubtest)
// to Running. Walking KindTest too covers top-level test names that contain a
// "/" (a single test node, not a subtest chain): the -run regexp matches only
// the test name, so such a node is not actually re-run, but marking it is
// harmless and keeps the invariant "every node under a running target is
// Running or terminal".
func (m *Model) walkRunning(n *tree.Node) {
	n.Status = tree.StatusRunning
	tree.ForEachTest(n, m.walkRunning)
}

// applyEvent updates the tree and output buffer from one runner event. It is
// separated so tests can drive event handling directly without a real run.
func (m *Model) applyEvent(ev runner.Event) {
	status, isTest := eventStatus(ev.Kind)
	if isTest {
		m.ensureTestNode(ev.Pkg, ev.Test)
		m.tree.SetStatus(nodeID(ev.Pkg, ev.Test), status)
		return
	}
	switch ev.Kind {
	case runner.EventOutput:
		m.out.Append(ev.Line)
	case runner.EventRunError:
		// One surface: the status bar shows the error via m.err. Appending the
		// same text to the output buffer too would print it twice.
		if ev.Err != nil {
			m.err = ev.Err
		}
	case runner.EventRunFinished:
		// Only a user-canceled run reverts in-flight Running nodes to NotRun;
		// a finished (even failed) run leaves whatever statuses the events
		// delivered untouched.
		if m.userCanceled {
			m.tree.ResetToNotRun()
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

// ensureTestNode inserts the subtest chain for a test-name path so its node
// exists before a status is applied. Top-level tests (no '/') normally already
// exist from discovery; if discovery missed one (the node is absent) it is
// created via InsertTest so the event is not silently dropped. A missing
// parent for a subtest is a no-op (InsertSubtest returns nil).
func (m *Model) ensureTestNode(pkg, full string) {
	if pkg == "" || full == "" {
		return
	}
	if m.tree.Find(nodeID(pkg, full)) != nil {
		return
	}
	parent, seg := splitTestPath(full)
	if parent == "" {
		m.tree.InsertTest(pkg, seg)
		return
	}
	m.tree.InsertSubtest(pkg, parent, seg)
}

// splitTestPath splits a full test name into its parent path and last segment.
func splitTestPath(full string) (parent, seg string) {
	i := strings.LastIndexByte(full, '/')
	if i < 0 {
		return "", full
	}
	return full[:i], full[i+1:]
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
