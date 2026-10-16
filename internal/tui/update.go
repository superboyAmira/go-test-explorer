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
// discoveryMsg. A 30-second deadline bounds the call: a slow or stalled go
// toolchain surfaces a discovery error instead of leaving an empty tree
// forever.
const discoveryTimeout = 30 * time.Second

func (m *Model) Init() tea.Cmd {
	r := m.runner
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), discoveryTimeout)
		defer cancel()
		pkgs, tests, err := r.Discover(ctx, "")
		if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return discoveryMsg{err: fmt.Errorf("tui: discovery timed out after %s: %w", discoveryTimeout, err)}
		}
		return discoveryMsg{pkgs: pkgs, tests: tests, err: err}
	}
}

// Update drives the model in response to a bubbletea message. All state
// mutation happens here on the update goroutine.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tea.KeyMsg:
		return m.updateKey(msg)

	case discoveryMsg:
		return m.updateDiscovery(msg)

	case runStartedMsg:
		// Run was accepted: begin draining the events channel.
		return m, waitForActivity(m.runner.Events())

	case runErrMsg:
		m.state = stateIdle
		m.cancel = nil
		m.tree.ResetToNotRun()
		m.err = msg.err
		return m, nil

	case eventMsg:
		m.applyEvent(msg.ev)
		// Keep draining until the run terminates; EventRunFinished flips the
		// state back to idle, at which point we stop re-arming.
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
		}
	case keyDown:
		if m.focus == paneTree {
			m.tree.MoveCursor(1)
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
		if m.state == stateIdle {
			return m, m.runAll()
		}
	}
	return m, nil
}

// updateDiscovery installs discovery results into the tree and selects the
// first package (if any). A discovery error is surfaced in the status bar.
func (m *Model) updateDiscovery(msg discoveryMsg) (tea.Model, tea.Cmd) {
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
// next Event arrives and delivers it as an eventMsg. This is the non-blocking
// "there is activity" pattern: from the bubbletea perspective the cmd is just
// an async operation that never blocks the event loop.
func waitForActivity(ch <-chan runner.Event) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			// The runner never closes its channel; a closed channel is an
			// unexpected failure of the run plumbing.
			return runErrMsg{err: errors.New("tui: events channel closed")}
		}
		return eventMsg{ev: ev}
	}
}

// runNode starts a run for the target(s) derived from n. It marks the affected
// nodes Running, clears the output buffer for the new run, and returns the
// command that starts the run. Repeated runs are blocked by the caller (Enter
// and r are ignored unless the state is idle). The returned command captures
// only immutable inputs (the runner, the targets, the cancel pair) rather
// than the Model: bubbletea runs commands on separate goroutines, where
// reading Model fields would race Update.
func (m *Model) runNode(n *tree.Node) tea.Cmd {
	targets := m.targetsFor(n)
	m.markRunning(n)
	m.out.Reset()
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
	// n.Kind has only the three values above; the root and nil cases are
	// handled before the switch, so this is defensive and unreachable.
	return []runner.Target{{Pkg: "./...", Run: ""}}
}

// markRunning flips the affected nodes to Running, mirroring the targets that
// runNode will start. Package status is derived (StatusOf), not stored, so only
// test/subtest nodes are set. For the root/all case every package's top-level
// tests are marked.
func (m *Model) markRunning(n *tree.Node) {
	if n == nil || n == m.tree.Root {
		if m.tree.Root == nil {
			return
		}
		for _, pkg := range m.tree.Root.Children {
			for _, c := range pkg.Children {
				if c.Kind == tree.KindTest {
					c.Status = tree.StatusRunning
				}
			}
		}
		return
	}
	switch n.Kind {
	case tree.KindPackage:
		for _, c := range n.Children {
			if c.Kind == tree.KindTest {
				c.Status = tree.StatusRunning
			}
		}
	case tree.KindTest, tree.KindSubtest:
		n.Status = tree.StatusRunning
	}
}

// applyEvent updates the tree and output buffer from one runner event. It is
// separated so tests can drive event handling directly without a real run.
func (m *Model) applyEvent(ev runner.Event) {
	switch ev.Kind {
	case runner.EventTestStarted:
		m.ensureTestNode(ev.Pkg, ev.Test)
		m.tree.SetStatus(nodeID(ev.Pkg, ev.Test), tree.StatusRunning)
	case runner.EventTestPassed:
		m.ensureTestNode(ev.Pkg, ev.Test)
		m.tree.SetStatus(nodeID(ev.Pkg, ev.Test), tree.StatusPassed)
	case runner.EventTestFailed:
		m.ensureTestNode(ev.Pkg, ev.Test)
		m.tree.SetStatus(nodeID(ev.Pkg, ev.Test), tree.StatusFailed)
	case runner.EventTestSkipped:
		m.ensureTestNode(ev.Pkg, ev.Test)
		m.tree.SetStatus(nodeID(ev.Pkg, ev.Test), tree.StatusSkipped)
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
	}
}

// ensureTestNode inserts the subtest chain for a test-name path so its node
// exists before a status is applied. Top-level tests (no '/') already exist
// from discovery and are left alone.
func (m *Model) ensureTestNode(pkg, full string) {
	if pkg == "" || full == "" {
		return
	}
	parent, seg := splitTestPath(full)
	if seg == "" || parent == "" {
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
// individually QuoteMeta'd and wrapped.
func subtestRun(full string) string {
	segs := strings.Split(full, "/")
	for i, s := range segs {
		segs[i] = "^(" + regexp.QuoteMeta(s) + ")$"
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