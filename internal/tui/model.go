package tui

import (
	"context"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/runner"
	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

// runState is the top-level TUI state: idle, or a run in progress.
type runState int

const (
	stateIdle runState = iota
	stateRunning
)

// pane identifies the focused pane in the split view.
type pane int

const (
	paneTree pane = iota
	paneOutput
)

// Model is the bubbletea model for the test explorer. It owns the tree, the
// runner, the global output buffer and the top-level run state. All mutation
// happens on the update goroutine, so it is not safe for concurrent access.
type Model struct {
	tree   *tree.Tree
	runner *runner.Runner
	out    *outputBuffer
	state  runState
	focus  pane

	width  int
	height int

	// cancel is non-nil while a run is in progress; calling it kills the
	// current `go test` process group.
	cancel context.CancelFunc

	// userCanceled is set when the user cancels the run (esc/ctrl+c); it
	// gates the Running->NotRun reset on the terminating EventRunFinished so
	// a normally (non-canceled) finished run leaves statuses untouched.
	userCanceled bool

	// err is the last update-level error (discovery failure, run validation
	// error), shown in the status bar.
	err error
}

// New returns a TUI model backed by the given runner.
func New(r *runner.Runner) *Model {
	if r == nil {
		panic("tui.New: nil runner")
	}
	return &Model{
		tree:   tree.New(),
		runner: r,
		out:    newOutputBuffer(),
		state:  stateIdle,
		focus:  paneTree,
	}
}

// TUI messages (bubbletea Msg types produced by the model's commands and
// fed back through Update).

// discoveryMsg carries the result of the Init discovery command.
type discoveryMsg struct {
	pkgs  []string
	tests map[string][]string
	err   error
}

// runStartedMsg is sent once a Run has been accepted (the async event stream
// is now flowing); it is the signal to begin draining the events channel.
type runStartedMsg struct{}

// runErrMsg carries a synchronous Run validation error (already running, no
// targets, canceled context).
type runErrMsg struct{ err error }

// eventMsg wraps a single runner.Event drained from the events channel.
type eventMsg struct{ ev runner.Event }

// finishedMsg marks the end of a run that the user canceled (esc/ctrl+c); the
// EventRunFinished event itself carries no canceled flag, so the TUI records
// it here to revert in-flight nodes to NotRun (a normally finished run resets
// nothing).
type finishedMsg struct{ canceled bool }