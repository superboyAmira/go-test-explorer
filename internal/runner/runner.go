// Package runner discovers tests via go test -list or tagged source files
// and executes targeted runs via go test -json.
// It turns the raw command output into structured data (package/test lists,
// typed events) for the TUI layer.
package runner

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// Runner executes go test in workDir and streams typed Events. It is safe
// for concurrent use of Run/Events/Running from multiple goroutines.
type Runner struct {
	workDir string
	tags    string

	mu      sync.Mutex
	running bool

	// killKilled is the Runner's kill-once guard for the in-flight run's
	// process group (see kill_unix.go); it is dropped with the Runner.
	killKilled atomic.Int32

	events chan Event
	wg     sync.WaitGroup
}

// New returns a Runner that executes go test in workDir. workDir is the root
// of the module under test; a relative workDir is resolved to an absolute
// path here so discovery and runs always target the same directory even if
// the process cwd changes later. The events channel is created here; Discover
// and Run share it.
func New(workDir string) *Runner {
	return NewWithTags(workDir, "")
}

// NewWithTags uses the same comma-separated Go build tags for discovery
// and execution. Empty tags preserve the default go test -list behavior.
func NewWithTags(workDir, tags string) *Runner {
	if abs, err := filepath.Abs(workDir); err == nil {
		workDir = abs
	}
	return &Runner{
		workDir: workDir,
		tags:    tags,
		events:  make(chan Event, eventBufferSize),
	}
}

// Events returns the channel that receives Events from the latest run. It is
// buffered (256); a slow consumer may observe the reader goroutine blocking
// once the buffer fills, and status events (test started/passed/failed/skipped,
// output) are dropped rather than block when the buffer is full. The
// terminating EventRunFinished is always delivered: waitAndFinish uses a
// blocking send for it, so it waits for a reader rather than being dropped.
// The channel is shared between runs and never closed.
func (r *Runner) Events() <-chan Event {
	return r.events
}

// Running reports whether a run started by Run is currently in progress. It
// returns false again after the terminating EventRunFinished has been sent
// (and, for a full run, once the reader goroutine has finished), so a new Run
// becomes possible.
func (r *Runner) Running() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.running
}

// goBinary reports whether the `go` tool is available on PATH, wrapping the
// lookup error for callers that want to surface it. Discover and the run
// share the check and its wording.
func goBinary() error {
	_, err := exec.LookPath("go")
	if err != nil {
		return fmt.Errorf("go binary not found in PATH: %w", err)
	}
	return nil
}

// Discover scans ./... in dir and returns the sorted list
// of package import paths that have tests, plus a map from each package path
// to its top-level test names, sorted, and the module path (from `go list -m`).
// The module path is the prefix under which every package lives; the TUI
// strips it from package labels so the tree shows module-relative paths.
//
// Packages without test files are omitted from both the list and the map.
// A module with no tests at all is not an error: it yields empty results.
//
// By default Discover uses go test -list. With explicit tags it reads the
// test files selected by go list without running init or TestMain. In that
// mode compilation errors may surface only when a test is run.
func (r *Runner) Discover(ctx context.Context, dir string) (pkgs []string, tests map[string][]string, module string, err error) {
	if dir == "" {
		dir = r.workDir
	}
	return discover(ctx, dir, r.tags)
}

// waitAndFinish marks the run finished, waits for the reader goroutine and
// sends the terminating EventRunFinished. The send is blocking: the TUI
// always has a waitForActivity goroutine reading the channel while a run is
// in progress, so the send cannot deadlock. A non-blocking send here would
// drop the terminator on a full buffer, leaving the TUI stuck in
// stateRunning forever (C1/C3).
func (r *Runner) waitAndFinish(exitErr error) {
	r.wg.Wait()
	r.mu.Lock()
	r.running = false
	r.mu.Unlock()
	r.events <- Event{Kind: EventRunFinished, ExitErr: exitErr}
}
