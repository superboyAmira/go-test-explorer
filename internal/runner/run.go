package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
)

// Target is one unit of a test run: a package to pass to `go test` as a
// positional argument and the -run regexp limiting which of its tests run.
// Run must already be `^...$`-wrapped by the caller (e.g. `^(TestName)$` for
// a single test, `^(TestX)$/^(a)$/^(b)$` for a subtest). An empty Run on ANY
// target means "run all tests", which applies to the whole invocation: the
// -run flag is omitted entirely and ALL tests run in EVERY target package,
// including packages whose other targets carry non-empty Run values. Callers
// must not mix empty and non-empty Run values; buildArgs rejects such a mix.
type Target struct {
	Pkg string // package path (positional arg to go test)
	Run string // -run regexp; empty = all tests
}

// eventBufferSize is the capacity of the events channel. It is large enough
// to absorb a typical run's events without the reader goroutine blocking
// while the TUI drains it.
const eventBufferSize = 256

// stderrCapBytes bounds how much of the child's stderr is kept for run-error
// messages (build failures and setup errors can be verbose). Anything beyond
// the cap is discarded from the front, so the tail survives.
const stderrCapBytes = 1 << 20

// test2jsonEvent is the shape of one test2json stream event (the fields this
// package consumes; unknown fields are ignored).
type test2jsonEvent struct {
	Action      string
	Package     string
	ImportPath  string // set by the compiler events ("build-output", "build-fail") instead of Package
	Test        string // full name with parents: TestParent/Sub
	Output      string
	FailedBuild string // set by the package-level "fail" action when the package did not build
}

// Run starts a test run for targets and returns immediately after validation.
// It builds ONE `go test -json` invocation for all targets: the positional
// arguments are the deduplicated, sorted package paths from the targets, and
// the single -run regexp is the union of all distinct non-empty Run values
// joined with `|` (omitted when every target has an empty Run). A reader
// goroutine decodes the test2json stream and translates it into Events on the
// channel returned by Events, ending with exactly one EventRunFinished.
//
// Validation errors (already running, no targets, empty package path,
// canceled context) are returned synchronously; everything after that happens
// asynchronously. A missing `go` binary is detected asynchronously and
// reported through a preceding EventRunError followed by EventRunFinished,
// not as a returned error.
//
// Canceling ctx kills the whole `go test` process group as soon as the
// context is done (the kill runs concurrently with the stream reader). As
// long as the consumer keeps draining Events (the TUI re-arms its drain on
// every eventMsg while running), the run then drains to a terminating
// EventRunFinished whose ExitErr is non-nil; without a draining consumer the
// terminator can be dropped on a full buffer, see Events.
func (r *Runner) Run(ctx context.Context, targets []Target) error {
	if r == nil {
		return fmt.Errorf("run: nil runner")
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("run: context already canceled: %w", err)
	}
	if len(targets) == 0 {
		return fmt.Errorf("run: no targets")
	}

	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return fmt.Errorf("run: a run is already in progress")
	}
	pkgs, runRe, err := buildArgs(targets)
	if err != nil {
		r.mu.Unlock()
		return err
	}
	r.running = true
	r.mu.Unlock()

	go r.run(ctx, pkgs, runRe)
	return nil
}

// buildArgs reduces targets to the positional package list and the single
// -run regexp for ONE `go test` invocation. Duplicated packages across
// targets collapse into one positional argument (dedup, sorted); the -run
// regexp is the union of all distinct non-empty Run values joined with `|`
// (each value is already `^...$`-wrapped). An empty Run on ANY target
// disables -run altogether: "all tests" is a property of the whole
// invocation, and extra names in the union for another package simply never
// match there. Mixing empty and non-empty Run values is therefore ambiguous
// (pkgB's "" silently disables the filter for pkgA), so such a mix is
// rejected with an error.
func buildArgs(targets []Target) (pkgs []string, runRe string, err error) {
	pkgSet := map[string]bool{}
	runSet := map[string]bool{}
	seenEmptyRun := false
	for _, t := range targets {
		if t.Pkg == "" {
			return nil, "", fmt.Errorf("run: target with empty package path")
		}
		pkgSet[t.Pkg] = true
		if t.Run != "" {
			runSet[t.Run] = true
		} else {
			seenEmptyRun = true
		}
	}

	for pkg := range pkgSet {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)

	if seenEmptyRun && len(runSet) > 0 {
		return nil, "", fmt.Errorf("run: cannot mix targets with empty Run (run all) and targets with non-empty Run: every package would run all its tests")
	}
	if len(runSet) == 0 {
		// Every target runs all tests: no -run flag.
		return pkgs, "", nil
	}
	runVals := make([]string, 0, len(runSet))
	for re := range runSet {
		runVals = append(runVals, re)
	}
	sort.Strings(runVals)
	return pkgs, strings.Join(runVals, "|"), nil
}

// run is the asynchronous body of Run, started as a goroutine after Run's
// validation succeeded. It executes the single `go test -json` invocation,
// streams its test2json output as Events and terminates the run with exactly
// one EventRunFinished through waitAndFinish.
func (r *Runner) run(ctx context.Context, pkgs []string, runRe string) {
	args := []string{"test", "-json"}
	if runRe != "" {
		args = append(args, "-run", runRe)
	}
	args = append(args, pkgs...)

	if err := goBinary(); err != nil {
		r.waitAndFinish(fmt.Errorf("run: go binary not found in PATH: %w", err))
		return
	}

	// Plain exec.Command (not CommandContext): cancellation is handled
	// explicitly below, which kills the whole process group (on unix; on
	// windows the go process itself is killed) so the go tool's
	// compile/test child processes die with it.
	cmd := exec.Command("go", args...)
	cmd.Dir = r.workDir
	// Setpgid puts the command in its own process group, the prerequisite for
	// killing the group on unix.
	setPgid(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		r.waitAndFinish(fmt.Errorf("run: stdout pipe: %w", err))
		return
	}
	stderr := &cappedWriter{buf: make([]byte, 0, 4096)}
	cmd.Stderr = stderr

	if err := cmd.Start(); err != nil {
		r.waitAndFinish(fmt.Errorf("run: start go test: %w", err))
		return
	}

	// Cancellation watcher: kills the process group and force-closes stdout
	// as soon as the context is done, without waiting for the stream reader.
	// Force-closing stdout unblocks a child that stopped producing output
	// (e.g. blocked on stdin) so the reader's Wait returns and the run cannot
	// hang with the UI stuck in "running".
	//
	// done is closed by run() right after stream() returns (i.e. after
	// cmd.Wait has reaped the process). The watcher selects on it so a cancel
	// pressed after a normal exit cannot SIGKILL a process group whose pid
	// may already have been reused: it only ever kills a live group.
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
		case <-done:
			return // the run already finished normally; nothing to cancel
		}
		killProcessGroup(r, cmd)
		_ = stdout.Close()
	}()

	waitErr := r.stream(cmd, stdout)
	close(done)

	// After stream() has returned (i.e. cmd.Wait has reaped the process),
	// ctx.Err() is a stable, race-free way to tell whether the user
	// canceled: stream() returning implies Wait has finished, so the
	// watcher's kill (if any) has already completed and ctx's state is
	// settled.
	if ctx.Err() != nil {
		r.send(Event{Kind: EventRunError, Err: fmt.Errorf("run: canceled: %w", ctx.Err())})
		waitErr = ctx.Err()
	} else if waitErr != nil {
		// A nonzero `go test` exit (failing tests) is a normal finished
		// run: the failures already arrived as test events. A package that
		// failed to build is already surfaced through the stdout JSON stream
		// by translateEvent (build-output -> package output + a run error)
		// and writes nothing to the process's real stderr, so any stderr
		// content here is a setup error (e.g. a missing/unknown target
		// package, where go exits before emitting any JSON).
		if stderrNote := strings.TrimSpace(stderr.String()); stderrNote != "" {
			r.send(Event{Kind: EventRunError, Err: fmt.Errorf("run: stderr: %s", stderrNote)})
		}
	}
	r.waitAndFinish(waitErr)
}

// killOnce applies the shared kill guard to the in-flight run: a nil
// Process (never started, or already reaped) and any second call are no-ops,
// so a stale or reused pgid is never signaled (after cmd.Wait reaps the
// process, cmd.Process is still non-nil and its pid may have been reused).
// The guard is the Runner's killKilled field (see runner.go) rather than a
// package-global map, so it is dropped with the Runner instead of
// accumulating forever; it is written by the cancellation watcher and read
// here on the same goroutine, so no synchronization is needed. Tolerated
// errors: ESRCH (the group is already gone) and EPERM (the process is no
// longer in the group); both mean the group is effectively dead.
func killOnce(r *Runner, cmd *exec.Cmd, kill func(*os.Process)) {
	if cmd.Process == nil {
		return
	}
	if r.killKilled.Load() != 0 {
		return
	}
	r.killKilled.Store(1)
	kill(cmd.Process)
}

// cappedWriter is a stderr sink bounded to stderrCapBytes: once the cap is
// reached it keeps dropping bytes from the front so the tail of the output
// (the most recent lines, closest to the actual failure) survives.
type cappedWriter struct {
	buf []byte
}

// Write appends p, keeping at most the last stderrCapBytes bytes.
func (w *cappedWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	if len(w.buf) > stderrCapBytes {
		w.buf = w.buf[len(w.buf)-stderrCapBytes:]
	}
	return len(p), nil
}

// String returns the buffered content.
func (w *cappedWriter) String() string { return string(w.buf) }

// stream decodes the test2json stream from stdout, translating each decoded
// event into Events on the channel, then waits for the command and returns
// the wait error. The stream is line-oriented JSON: json.Decoder over the
// pipe handles it. A JSON line that does not match the event shape decodes
// into the zero event and is skipped by translateEvent without crashing; a
// decoder failure mid-stream (output that stopped being an event stream)
// surfaces as EventRunError (with the error's context, which includes the
// offending input where the decoder provides it) and the run still waits for
// the process.
func (r *Runner) stream(cmd *exec.Cmd, stdout io.Reader) error {
	r.wg.Add(1)
	defer r.wg.Done()

	st := &streamState{}
	dec := json.NewDecoder(stdout)
	var lastLine string
	for {
		var t2j test2jsonEvent
		if err := dec.Decode(&t2j); err != nil {
			if err == io.EOF {
				break
			}
			// Include the last successfully decoded event (a synthetic
			// Test/Action composite, not a raw output line) so a stream
			// cut short is debuggable.
			r.send(Event{Kind: EventRunError, Err: fmt.Errorf("run: decode test2json stream: %w (last event: %q)", err, lastLine)})
			break
		}
		lastLine = t2j.Test + "/" + t2j.Action
		for _, ev := range st.translateEvent(&t2j) {
			r.send(ev)
		}
	}
	return cmd.Wait()
}

// send delivers ev to the events channel, never blocking: if the buffer is
// full (a slow or stopped consumer) the event is dropped. Losing a status
// event is preferable to a goroutine that is wedged forever.
func (r *Runner) send(ev Event) {
	select {
	case r.events <- ev:
	default:
	}
}

// buildDiagCapLines bounds how many compiler diagnostic lines are held for a
// package that fails to build: everything before the cap is dropped, so the
// last lines (closest to the actual error) survive.
const buildDiagCapLines = 50

// streamState is the per-stream state of the test2json reader goroutine.
// translateEvent is stateless over most of the stream; the one exception is a
// package that fails to build, whose compiler diagnostics arrive BEFORE the
// package's own events start (as "build-output" events carrying only the
// ImportPath), so they are buffered here until the package-level fail with
// FailedBuild flushes them. stream() runs on a single goroutine, so no
// synchronization is needed.
type streamState struct {
	// buildDiag holds the diagnostic lines of the package currently building
	// (import path + its buffered "build-output" lines). It is reset by the
	// first non-build-output event, which is the event that follows the build
	// phase: a package-level output/fail for the package that failed, or the
	// first event of a healthy package.
	buildDiag map[string][]string

	// pkgFailedBuild is set when a package's build fails (FailedBuild seen)
	// and cleared by the next package-level "start" event (the next package's
	// build phase has begun; any buffered diagnostics were already flushed by
	// the failing package's own package-level output/fail events). It is the
	// flag that lets a package-level "output" event distinguish compiler
	// diagnostics (forwarded) from normal bookkeeping like `ok pkg 0.1s`
	// (dropped).
	pkgFailedBuild bool
}

// recordBuildOutput appends a compiler diagnostic line for the package
// building, keeping at most the last buildDiagCapLines.
func (s *streamState) recordBuildOutput(importPath, line string) {
	if s.buildDiag == nil {
		s.buildDiag = map[string][]string{}
	}
	lines := append(s.buildDiag[importPath], line)
	if len(lines) > buildDiagCapLines {
		lines = lines[len(lines)-buildDiagCapLines:]
	}
	s.buildDiag[importPath] = lines
}

// flushBuildDiag returns the buffered diagnostic lines for importPath (empty
// when none were buffered) and resets the buffer for the next build phase.
// The buffer is keyed by one import path per build phase, so a flush drops
// everything buffered.
func (s *streamState) flushBuildDiag(importPath string) []string {
	lines := s.buildDiag[importPath]
	s.buildDiag = nil
	return lines
}

// translateEvent maps one decoded test2json event to zero or more runner
// Events:
//
//   - run of a test -> EventTestStarted
//   - pass/fail/skip of a test -> EventTestPassed/EventTestFailed/EventTestSkipped
//   - pass/skip of the package itself (empty Test) -> nothing (dropped)
//   - fail of the package itself (empty Test) -> the buffered compiler
//     diagnostics (EventOutput, Test empty) followed by EventRunError when the
//     package failed to BUILD (FailedBuild set), so a broken package is not
//     silent in the TUI; a package that merely failed its tests is dropped
//     (the individual test failures already arrived)
//   - output with a Test field -> EventOutput
//   - output of the package itself (empty Test) -> forwarded as EventOutput
//     while a build failure is in flight (compiler diagnostics that arrive
//     through the package's own event stream), dropped otherwise
//   - build-output -> buffered (s.recordBuildOutput) until the package-level
//     fail with FailedBuild flushes it
//
// The test2json Test field already carries the full subtest path
// (TestParent/Sub) and is passed through as-is. Package-level output (empty
// Test) and package-level pass/skip are DROPPED by default: the TUI's output
// buffer shows test output only, and the package-level bookkeeping (`=== RUN`
// lines and the `ok pkg 0.1s` summary) would duplicate the statuses the test
// events already deliver. The one exception is a package that fails to build:
// under `go test -json` the compiler diagnostics travel on stdout (nothing is
// written to the process's real stderr), so without special handling a broken
// package would be completely silent; its diagnostics are surfaced as
// package-level output plus a run error. The Pkg field on a forwarded
// package-level output event carries the failing package's import path.
func (s *streamState) translateEvent(t2j *test2jsonEvent) []Event {
	switch t2j.Action {
	case "run":
		return []Event{{Kind: EventTestStarted, Pkg: t2j.Package, Test: t2j.Test}}
	case "pass", "fail", "skip":
		if t2j.Test == "" {
			if t2j.FailedBuild != "" {
				// The failing package's build failed. Its compiler
				// diagnostics were either already forwarded (as the
				// package's own package-level output) or are still buffered
				// (as build-output lines); flush any remaining buffered
				// lines, then emit the run error so the TUI's status bar
				// shows the failure even if the output buffer is not
				// scrolled to the top.
				diag := s.flushBuildDiag(t2j.Package)
				evs := make([]Event, 0, len(diag)+1)
				for _, line := range diag {
					evs = append(evs, Event{Kind: EventOutput, Pkg: t2j.Package, Line: line})
				}
				evs = append(evs, Event{Kind: EventRunError, Err: fmt.Errorf("run: build failed: %s", t2j.Package)})
				return evs
			}
			return nil
		}
		var kind EventKind
		switch t2j.Action {
		case "pass":
			kind = EventTestPassed
		case "fail":
			kind = EventTestFailed
		case "skip":
			kind = EventTestSkipped
		}
		return []Event{{Kind: kind, Pkg: t2j.Package, Test: t2j.Test}}
	case "output":
		// TrimRight strips the trailing newline plus any carriage return
		// (Windows line endings), so lines arrive clean on every OS.
		line := strings.TrimRight(t2j.Output, "\r\n")
		if t2j.Test != "" {
			return []Event{{Kind: EventOutput, Pkg: t2j.Package, Test: t2j.Test, Line: line}}
		}
		// Package-level output. When a build failure is in flight, this is
		// the failing package's own stream (compiler diagnostics, including
		// the "FAIL pkg [build failed]" summary line): forward it, and flush
		// the buffered build-output diagnostics so the TUI sees the full
		// compiler output. Otherwise (a healthy package's `ok pkg 0.1s` or
		// similar bookkeeping) drop it.
		if s.pkgFailedBuild {
			diag := s.flushBuildDiag(t2j.Package)
			evs := make([]Event, 0, len(diag)+1)
			for _, d := range diag {
				evs = append(evs, Event{Kind: EventOutput, Pkg: t2j.Package, Line: d})
			}
			evs = append(evs, Event{Kind: EventOutput, Pkg: t2j.Package, Line: line})
			return evs
		}
		return nil
	case "build-output":
		// Compiler diagnostics arrive as "build-output" events BEFORE the
		// failing package's own event stream starts (no Package field, only
		// ImportPath). Set the flag so the following package-level output /
		// fail events know to forward their content, and buffer the line so
		// the flush can replay the full compiler output in order.
		s.pkgFailedBuild = true
		s.recordBuildOutput(t2j.ImportPath, strings.TrimRight(t2j.Output, "\r\n"))
		return nil
	case "start":
		// A package-level "start" marks the beginning of a new package's own
		// event stream. It is the boundary between one package's build phase
		// and the next, so any buffered diagnostics (from a package that
		// failed to build but whose fail event was not yet seen) are dropped
		// and the build-failure flag is cleared. The start itself is
		// bookkeeping and maps to nothing.
		s.flushBuildDiag("")
		s.pkgFailedBuild = false
		return nil
	default:
		// pause/cont/build-fail bookkeeping and unrecognized actions:
		// not consumed.
		return nil
	}
}
