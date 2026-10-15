package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strings"
)

// Target is one unit of a test run: a package to pass to `go test` as a
// positional argument and the -run regexp limiting which of its tests run.
// Run must already be `^...$`-wrapped by the caller (e.g. `^(TestName)$` for
// a single test, `^(TestX)$/^(a)$/^(b)$` for a subtest). An empty Run on any
// target means "run all tests", which applies to the whole invocation: the
// -run flag is omitted entirely.
type Target struct {
	Pkg string // package path (positional arg to go test)
	Run string // -run regexp; empty = all tests
}

// eventBufferSize is the capacity of the events channel. It is large enough
// to absorb a typical run's events without the reader goroutine blocking
// while the TUI drains it.
const eventBufferSize = 256

// test2jsonEvent is the shape of one test2json stream event (the fields this
// package consumes; unknown fields are ignored).
type test2jsonEvent struct {
	Action  string
	Package string
	Test    string // full name with parents: TestParent/Sub
	Output  string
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
// asynchronously.
//
// Canceling ctx kills the whole `go test` process group; the run then drains
// to a terminating EventRunFinished whose ExitErr is non-nil.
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
// (each value is already `^...$`-wrapped). Any empty Run disables -run
// altogether: "all tests" is a property of the whole invocation, and extra
// names in the union for another package simply never match there.
func buildArgs(targets []Target) (pkgs []string, runRe string, err error) {
	pkgSet := map[string]bool{}
	runSet := map[string]bool{}
	for _, t := range targets {
		if t.Pkg == "" {
			return nil, "", fmt.Errorf("run: target with empty package path")
		}
		pkgSet[t.Pkg] = true
		if t.Run != "" {
			runSet[t.Run] = true
		}
	}

	for pkg := range pkgSet {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)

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

	if _, err := exec.LookPath("go"); err != nil {
		r.waitAndFinish(fmt.Errorf("run: go binary not found in PATH: %w", err))
		return
	}

	// Plain exec.Command (not CommandContext): cancellation is handled
	// explicitly by waitAndKill, which kills the whole process group so the
	// go tool's compile/test child processes die with it.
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
	var stderr strings.Builder
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		r.waitAndFinish(fmt.Errorf("run: start go test: %w", err))
		return
	}

	waitErr := r.stream(cmd, stdout)
	waitErr = waitAndKill(ctx, cmd, waitErr)

	if ctx.Err() != nil {
		// Cancellation: say why the run ended early.
		r.send(Event{Kind: EventRunError, Err: fmt.Errorf("run: canceled: %w", ctx.Err())})
	} else if waitErr != nil {
		// A nonzero `go test` exit (failing tests) is a normal finished run:
		// the failures already arrived as test events. Any stderr content
		// (setup problems, build errors) is surfaced as a run error.
		if stderrNote := strings.TrimSpace(stderr.String()); stderrNote != "" {
			r.send(Event{Kind: EventRunError, Err: fmt.Errorf("run: stderr: %s", stderrNote)})
		}
	}
	r.waitAndFinish(waitErr)
}

// stream decodes the test2json stream from stdout, translating each decoded
// event into Events on the channel, then waits for the command and returns
// the wait error. The stream is line-oriented JSON: json.Decoder over the
// pipe handles it. A JSON line that does not match the event shape decodes
// into the zero event and is skipped by translateEvent without crashing; a
// decoder failure mid-stream (output that stopped being an event stream)
// surfaces as EventRunError, and the caller still drains and waits for the
// process.
func (r *Runner) stream(cmd *exec.Cmd, stdout io.Reader) error {
	r.wg.Add(1)
	defer r.wg.Done()

	dec := json.NewDecoder(stdout)
	for {
		var t2j test2jsonEvent
		if err := dec.Decode(&t2j); err != nil {
			if err == io.EOF {
				break
			}
			r.send(Event{Kind: EventRunError, Err: fmt.Errorf("run: decode test2json stream: %w", err)})
			break
		}
		for _, ev := range translateEvent(&t2j) {
			r.send(ev)
		}
	}
	return cmd.Wait()
}

// send delivers ev to the events channel. It blocks while the buffer is full;
// the consumer keeps draining the channel even after a cancellation, so the
// reader goroutine does not deadlock.
func (r *Runner) send(ev Event) {
	r.events <- ev
}

// translateEvent maps one decoded test2json event to zero or more runner
// Events:
//
//   - run of a test -> EventTestStarted
//   - pass/fail/skip of a test -> EventTestPassed/EventTestFailed/EventTestSkipped
//   - pass/fail/skip of the package itself (empty Test) -> EventPackageDone
//   - output with a Test field -> EventOutput
//
// The test2json Test field already carries the full subtest path
// (TestParent/Sub) and is passed through as-is. Package-level output (empty
// Test) is DROPPED: the TUI's output buffer shows test output only, and the
// package-level bookkeeping (`=== RUN` lines and the `ok pkg 0.1s` summary)
// would duplicate the statuses the test events already deliver.
func translateEvent(t2j *test2jsonEvent) []Event {
	switch t2j.Action {
	case "run":
		return []Event{{Kind: EventTestStarted, Pkg: t2j.Package, Test: t2j.Test}}
	case "pass", "fail", "skip":
		if t2j.Test == "" {
			return []Event{{Kind: EventPackageDone, Pkg: t2j.Package}}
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
		if t2j.Test != "" {
			return []Event{{Kind: EventOutput, Pkg: t2j.Package, Test: t2j.Test, Line: strings.TrimSuffix(t2j.Output, "\n")}}
		}
		// Package-level output: dropped per translateEvent's doc.
		return nil
	default:
		// start/pause/cont bookkeeping and unrecognized actions: not consumed.
		return nil
	}
}

// waitAndKill kills the process group when ctx has been canceled. On unix
// this SIGKILLs the group so the go tool and its compile/test children die
// with it; on windows it kills the process. The stream reader calls cmd.Wait
// once the pipe drains, so this function never calls Wait itself: it only
// performs the kill and returns the original waitErr (the caller turns
// cancellation into EventRunError and the terminating EventRunFinished).
func waitAndKill(ctx context.Context, cmd *exec.Cmd, waitErr error) error {
	if ctx.Err() != nil {
		killProcessGroup(cmd)
	}
	return waitErr
}
