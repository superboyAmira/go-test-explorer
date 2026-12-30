package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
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
// Integration packages run in separate processes, sequentially. For all
// runs the positional arguments are deduplicated and sorted, and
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
// context is done (the kill runs concurrently with the stream reader). The
// run then terminates with an EventRunFinished whose ExitErr is non-nil; the
// terminator is always delivered (waitAndFinish blocks until it is received),
// so the TUI's drain is guaranteed to see it.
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
// -run regexp for the run. Duplicated packages across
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

// Testcontainers groups resources by the parent go process. Even with -p=1
// a previous package's cleanup can remove the next package's containers
// during TestMain. Keep cleanup enabled and give each suite a new parent.
func (r *Runner) run(ctx context.Context, pkgs []string, runRe string) {
	err := r.runPackages(ctx, pkgs, runRe)
	if ctx.Err() != nil {
		err = ctx.Err()
		r.send(Event{Kind: EventRunError, Err: fmt.Errorf("run: canceled: %w", err)})
	} else if _, exit := err.(*exec.ExitError); err != nil && !exit {
		r.send(Event{Kind: EventRunError, Err: err})
	}
	r.waitAndFinish(err)
}

func (r *Runner) runPackages(ctx context.Context, pkgs []string, runRe string) error {
	tags := strings.Fields(strings.ReplaceAll(r.tags, ",", " "))
	if !slices.Contains(tags, "integration") {
		return r.runCommand(ctx, pkgs, runRe)
	}
	// The tree supplies exact paths for folders. Expand the module pattern
	// at run time so new packages and build failures remain visible.
	if len(pkgs) == 1 && pkgs[0] == "./..." {
		cmd := exec.CommandContext(ctx, "go", "list", "-e", "-tags="+r.tags, "./...")
		cmd.Dir = r.workDir
		list, err := cmd.Output()
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				return fmt.Errorf("go list: %w: %s", err, strings.TrimSpace(string(exit.Stderr)))
			}
			return fmt.Errorf("go list: %w", err)
		}
		pkgs = strings.Fields(string(list))
		if len(pkgs) == 0 {
			return errors.New("go list: no packages matched ./...")
		}
	}
	var firstErr error
	for _, pkg := range pkgs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.send(Event{Kind: EventPackageStarted, Pkg: pkg})
		err := r.runCommand(ctx, []string{pkg}, runRe)
		if err != nil {
			if _, ok := err.(*exec.ExitError); !ok {
				return err
			}
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (r *Runner) runCommand(ctx context.Context, pkgs []string, runRe string) error {
	// An explicit run must execute the tests, even when the previous
	// successful result (including its old log timestamps) is cached.
	args := []string{"test", "-json", "-count=1"}
	// Each package has its own TestMain and may start a Docker stack.
	// Serialize folder and module runs, preserving build speed for one package.
	if len(pkgs) > 1 || strings.HasSuffix(pkgs[0], "/...") {
		args = append(args, "-p=1")
	}
	if r.tags != "" {
		args = append(args, "-tags="+r.tags)
	}
	if runRe != "" {
		args = append(args, "-run", runRe)
	}
	args = append(args, pkgs...)

	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = r.workDir
	setPgid(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("run: stdout pipe: %w", err)
	}
	stderr := &cappedWriter{buf: make([]byte, 0, 4096)}
	cmd.Stderr = stderr
	// Wait joins the context watcher before the next package can start.
	r.killKilled.Store(0)
	cmd.Cancel = func() error {
		killProcessGroup(r, cmd)
		_ = stdout.Close()
		return nil
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("run: start go test: %w", err)
	}
	waitErr := r.stream(cmd, stdout)
	if waitErr != nil && ctx.Err() == nil {
		if note := strings.TrimSpace(stderr.String()); note != "" {
			r.send(Event{Kind: EventRunError, Err: fmt.Errorf("run: stderr: %s", note)})
		}
	}
	return waitErr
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

// Preserve event order and apply backpressure when the UI falls behind.
// The UI drains through EventRunFinished, including after cancellation.
func (r *Runner) send(ev Event) {
	r.events <- ev
}

// Keep a bounded tail of compiler and package output for failure reports.
const diagnosticCapLines = 50

// streamState belongs to a single go test invocation. Outputs from
// different packages can interleave.
type streamState struct {
	// TestMain writes to package output. Keep a bounded tail per package
	// until we know whether it failed without an individual test failure.
	packageLogs map[string][]string
	failedTests map[string]bool

	// Go may emit a timeout panic and fail only the package. Keep the
	// diagnostic until the package fails, so passing tests that happen to
	// print similar text are not incorrectly marked as failures.
	timeouts map[string]Event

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
// building, keeping at most the last diagnosticCapLines.
func (s *streamState) recordBuildOutput(importPath, line string) {
	if s.buildDiag == nil {
		s.buildDiag = map[string][]string{}
	}
	lines := append(s.buildDiag[importPath], line)
	if len(lines) > diagnosticCapLines {
		lines = lines[len(lines)-diagnosticCapLines:]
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

// A package can exit before m.Run or fail in teardown after all tests passed.
func (s *streamState) packageFailure(pkg string) []Event {
	lines := s.packageLogs[pkg]
	events := make([]Event, 0, len(lines)+1)
	reason := "package exited without a failing test"
	for _, line := range lines {
		events = append(events, Event{Kind: EventOutput, Pkg: pkg, Line: line})
		text := strings.TrimSpace(line)
		if text != "" && text != "PASS" && text != "FAIL" && !strings.HasPrefix(text, "FAIL\t") &&
			!strings.HasPrefix(text, "exit status ") {
			reason = text
		}
	}
	return append(events, Event{Kind: EventRunError, Pkg: pkg, Err: errors.New(reason)})
}

func (s *streamState) translateEvent(t2j *test2jsonEvent) []Event {
	switch t2j.Action {
	case "run":
		return []Event{{Kind: EventTestStarted, Pkg: t2j.Package, Test: t2j.Test}}
	case "pass", "fail", "skip":
		if t2j.Test == "" {
			defer delete(s.packageLogs, t2j.Package)
			defer delete(s.failedTests, t2j.Package)
			defer delete(s.timeouts, t2j.Package)
			if timeout, ok := s.timeouts[t2j.Package]; ok && t2j.Action == "fail" {
				var evs []Event
				where := t2j.Package
				if timeout.Test != "" {
					where = timeout.Test
					evs = append(evs, Event{Kind: EventTestFailed, Pkg: t2j.Package, Test: timeout.Test})
				}
				reason := strings.TrimPrefix(timeout.Line, "panic: ")
				ev := Event{Kind: EventRunError, Err: fmt.Errorf("%s (%s)", reason, where)}
				if timeout.Test == "" {
					ev.Pkg = t2j.Package
				}
				return append(evs, ev)
			}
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
				evs = append(evs, Event{Kind: EventRunError, Pkg: t2j.Package, Err: fmt.Errorf("build failed: %s", t2j.FailedBuild)})
				return evs
			}
			if t2j.Action == "fail" && !s.failedTests[t2j.Package] {
				return s.packageFailure(t2j.Package)
			}
			return nil
		}
		var kind EventKind
		switch t2j.Action {
		case "pass":
			kind = EventTestPassed
		case "fail":
			kind = EventTestFailed
			if s.failedTests == nil {
				s.failedTests = make(map[string]bool)
			}
			s.failedTests[t2j.Package] = true
		case "skip":
			kind = EventTestSkipped
		}
		return []Event{{Kind: kind, Pkg: t2j.Package, Test: t2j.Test}}
	case "output":
		// TrimRight strips the trailing newline plus any carriage return
		// (Windows line endings), so lines arrive clean on every OS.
		line := strings.TrimRight(t2j.Output, "\r\n")
		out := Event{Kind: EventOutput, Pkg: t2j.Package, Test: t2j.Test, Line: line}
		if strings.HasPrefix(line, "panic: test timed out after ") ||
			(strings.HasPrefix(line, "*** Test killed") && strings.Contains(line, "ran too long")) {
			if s.timeouts == nil {
				s.timeouts = make(map[string]Event)
			}
			s.timeouts[t2j.Package] = out
		}
		if _, timedOut := s.timeouts[t2j.Package]; t2j.Test != "" || timedOut {
			return []Event{out}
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
		if s.packageLogs == nil {
			s.packageLogs = make(map[string][]string)
		}
		lines := append(s.packageLogs[t2j.Package], line)
		s.packageLogs[t2j.Package] = lines[max(0, len(lines)-diagnosticCapLines):]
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
