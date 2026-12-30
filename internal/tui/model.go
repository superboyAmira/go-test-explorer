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

	// treeScroll is the number of visible tree rows hidden above the pane top
	// by the display window. It lets the mouse wheel (or a long test list under
	// a short pane) scroll the tree independently of the cursor. 0 shows the
	// first rows of VisibleNodes. It is clamped to the pane height in treePane
	// and kept so the cursor stays visible by ensureCursorVisible.
	treeScroll int

	// module is the module path returned by discovery (`go list -m`). The tree
	// pane strips it from package labels so the sidebar shows module-relative
	// paths (e.g. "internal/tui") instead of full import paths. Empty until
	// discovery completes.
	module string

	// discovering is true from startup until discoveryMsg arrives. While true
	// the tree pane shows an animated "discovering tests" indicator instead of
	// an empty list.
	discovering bool

	// spinnerFrame advances each tick (spinInterval) and picks the current
	// frame of the loading spinner rendered while discovering.
	spinnerFrame int

	// cancel is non-nil while a run is in progress; calling it kills the
	// current `go test` process group.
	cancel context.CancelFunc

	// userCanceled is set when the user cancels the run (esc/ctrl+c); it
	// gates the Running->NotRun reset on the terminating EventRunFinished so
	// a normally (non-canceled) finished run leaves statuses untouched.
	userCanceled bool

	// runAccepted is true from runStartedMsg until the run ends (the
	// terminating EventRunFinished or a too-late runErrMsg clears it); it
	// gates the runErrMsg revert so a late validation error cannot wipe the
	// statuses delivered by an accepted run.
	runAccepted bool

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
		tree:        tree.New(),
		runner:      r,
		out:         newOutputBuffer(),
		state:       stateIdle,
		focus:       paneTree,
		discovering: true,
	}
}

// TUI messages (bubbletea Msg types produced by the model's commands and
// fed back through Update).

// discoveryMsg carries the result of the Init discovery command.
type discoveryMsg struct {
	pkgs   []string
	tests  map[string][]string
	module string
	err    error
}

// runStartedMsg is sent once a Run has been accepted (the async event stream
// is now flowing); it is the signal to begin draining the events channel.
type runStartedMsg struct{}

// runErrMsg carries a synchronous Run validation error (already running, no
// targets, canceled context).
type runErrMsg struct{ err error }
