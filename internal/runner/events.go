package runner

import "fmt"

// EventKind identifies the type of a runner Event streamed on the events
// channel during a test run.
type EventKind int

// The event kinds, in the order they typically occur during a run. The exact
// set and mapping from test2json actions is documented on translateEvent.
const (
	// EventTestStarted maps to the test2json "run" action: the named test
	// started executing.
	EventTestStarted EventKind = iota
	// EventTestPassed maps to the test2json "pass" action.
	EventTestPassed
	// EventTestFailed maps to the test2json "fail" action.
	EventTestFailed
	// EventTestSkipped maps to the test2json "skip" action.
	EventTestSkipped
	// EventOutput maps to a test2json "output" action that belongs to a test
	// (its Test field is set); see translateEvent for package-level output.
	EventOutput
	// EventPackageDone maps to the test2json "pass"/"fail" action of the
	// package itself (its Test field is empty but the action is pass/fail and
	// the earlier package-level test events have finished); the package
	// finished running.
	EventPackageDone
	// EventRunFinished is sent exactly once at the end of a run, whether the
	// `go test` process succeeded, failed or was canceled; ExitErr carries
	// the process wait error (nil on success).
	EventRunFinished
	// EventRunError is sent on a stream-level failure (the test2json stream
	// could not be read or decoded); Err carries the cause. It is followed by
	// EventRunFinished with the underlying process error.
	EventRunError
)

// String returns a readable name for the event kind, used in error messages
// and test failures.
func (k EventKind) String() string {
	switch k {
	case EventTestStarted:
		return "TestStarted"
	case EventTestPassed:
		return "TestPassed"
	case EventTestFailed:
		return "TestFailed"
	case EventTestSkipped:
		return "TestSkipped"
	case EventOutput:
		return "Output"
	case EventPackageDone:
		return "PackageDone"
	case EventRunFinished:
		return "RunFinished"
	case EventRunError:
		return "RunError"
	default:
		return fmt.Sprintf("EventKind(%d)", int(k))
	}
}

// Event is a single typed event from a test run, delivered on the channel
// returned by Events. Fields not documented on a kind above stay zero.
type Event struct {
	// Kind is the event type.
	Kind EventKind
	// Pkg is the package import path the event belongs to. Set for all kinds
	// except EventRunFinished/EventRunError, where it stays empty.
	Pkg string
	// Test is the full test name including all parent subtest names joined by
	// "/", e.g. TestParent/Sub, passed through from the test2json Test field
	// as-is. Empty for package-level events (EventPackageDone).
	Test string
	// Line is one output line (with its trailing newline stripped) for
	// EventOutput.
	Line string
	// Err is the cause for EventRunError.
	Err error
	// ExitErr is the process wait error for EventRunFinished; nil when the
	// run completed successfully. Non-nil on cancellation (context killed)
	// or nonzero exit.
	ExitErr error
}
