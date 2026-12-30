package runner

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// drainUntil reads events from ch until an event of one of the given kinds
// arrives (or the deadline expires) and returns everything including the
// terminator.
func drainUntil(t *testing.T, ch <-chan Event, kinds ...EventKind) []Event {
	t.Helper()
	var got []Event
	start := time.Now()
	deadline := time.After(30 * time.Second)
	for {
		select {
		case ev := <-ch:
			got = append(got, ev)
			for _, k := range kinds {
				if ev.Kind == k {
					return got
				}
			}
		case <-deadline:
			var lastKinds []EventKind
			for _, ev := range got {
				lastKinds = append(lastKinds, ev.Kind)
			}
			t.Fatalf("drainUntil: no %v within 30s; %d events received in %s, last kinds: %v", kinds, len(got), time.Since(start).Round(time.Millisecond), lastKinds)
		}
	}
}

// drainEvents reads events from ch until EventRunFinished arrives (or the
// deadline expires) and returns everything including the terminator.
func drainEvents(t *testing.T, ch <-chan Event) []Event {
	t.Helper()
	return drainUntil(t, ch, EventRunFinished)
}

// kinds returns just the kinds of events, for order assertions.
func kinds(evs []Event) []EventKind {
	out := make([]EventKind, len(evs))
	for i, ev := range evs {
		out[i] = ev.Kind
	}
	return out
}

// eventsFor returns the events whose kind matches any of want.
func eventsFor(evs []Event, want ...EventKind) []Event {
	var out []Event
	for _, ev := range evs {
		for _, k := range want {
			if ev.Kind == k {
				out = append(out, ev)
				break
			}
		}
	}
	return out
}

// testKinds returns the EventTest* kinds in stream order, dropping
// EventOutput and any EventRunError bookkeeping.
func testKinds(evs []Event) []Event {
	return eventsFor(evs, EventTestStarted, EventTestPassed, EventTestFailed, EventTestSkipped)
}

func TestRunPassFailSkipSubtests(t *testing.T) {
	r := New(fixtureDir(t))
	ctx := context.Background()

	err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg1", Run: "^(TestPasses|TestSkipped|TestWithSubtests)$"}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !r.Running() {
		t.Fatal("Running must be true right after Run starts a run")
	}

	evs := drainEvents(t, r.Events())

	// All four tests of pkg1 (including subtests) start, and each reaches its
	// terminal status; the full subtest path comes through in the Test field.
	started := eventsFor(evs, EventTestStarted)
	wantStarted := map[string]bool{
		"TestPasses": true, "TestSkipped": true, "TestWithSubtests": true,
		"TestWithSubtests/first": true, "TestWithSubtests/second": true,
		"TestWithSubtests/second/a": true, "TestWithSubtests/second/a/b": true,
	}
	gotStarted := map[string]bool{}
	for _, ev := range started {
		if ev.Pkg != "example.com/fakemod/pkg1" {
			t.Errorf("EventTestStarted pkg = %q, want example.com/fakemod/pkg1", ev.Pkg)
		}
		gotStarted[ev.Test] = true
	}
	for name := range wantStarted {
		if !gotStarted[name] {
			t.Errorf("EventTestStarted for %q missing; started = %v", name, gotStarted)
		}
	}

	passed := eventsFor(evs, EventTestPassed)
	wantPassed := map[string]bool{
		"TestPasses": true, "TestWithSubtests": true,
		"TestWithSubtests/first": true, "TestWithSubtests/second": true,
		"TestWithSubtests/second/a": true, "TestWithSubtests/second/a/b": true,
	}
	gotPassed := map[string]bool{}
	for _, ev := range passed {
		gotPassed[ev.Test] = true
	}
	for name := range wantPassed {
		if !gotPassed[name] {
			t.Errorf("EventTestPassed for %q missing; passed = %v", name, gotPassed)
		}
	}

	skipped := eventsFor(evs, EventTestSkipped)
	if len(skipped) != 1 || skipped[0].Test != "TestSkipped" {
		t.Fatalf("EventTestSkipped events = %v, want exactly one for TestSkipped", skipped)
	}
	if fails := eventsFor(evs, EventTestFailed); len(fails) != 0 {
		t.Errorf("unexpected EventTestFailed events: %v", fails)
	}

	// The nested chain passes bottom-up: a/b before a before second. The
	// sibling `first` is an independent subtree and its pass lands in stream
	// order wherever the parent test emits it.
	order := []string{}
	for _, ev := range testKinds(evs) {
		if ev.Kind == EventTestPassed && strings.HasPrefix(ev.Test, "TestWithSubtests/second") {
			order = append(order, ev.Test)
		}
	}
	wantOrder := []string{"TestWithSubtests/second/a/b", "TestWithSubtests/second/a", "TestWithSubtests/second"}
	if strings.Join(order, ",") != strings.Join(wantOrder, ",") {
		t.Errorf("nested chain pass order = %q, want %q (bottom-up)", order, wantOrder)
	}

	if fin := eventsFor(evs, EventRunFinished); len(fin) != 1 || fin[0].ExitErr != nil {
		t.Fatalf("EventRunFinished = %v, want exactly one with nil ExitErr", fin)
	}
	if r.Running() {
		t.Error("Running must be false after EventRunFinished")
	}

	// A new run must be possible after the previous one finished.
	err = r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg1", Run: "^(TestPasses)$"}})
	if err != nil {
		t.Fatalf("second Run after finished run: %v", err)
	}
	evs2 := drainEvents(t, r.Events())
	passes := eventsFor(evs2, EventTestPassed)
	if len(passes) != 1 || passes[0].Test != "TestPasses" {
		t.Errorf("second run passed events = %v, want exactly one for TestPasses", passes)
	}
}

func TestRunFailingTest(t *testing.T) {
	r := New(fixtureDir(t))
	ctx := context.Background()

	if err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg2"}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	evs := drainEvents(t, r.Events())

	fails := eventsFor(evs, EventTestFailed)
	if len(fails) != 1 || fails[0].Test != "TestFails" || fails[0].Pkg != "example.com/fakemod/pkg2" {
		t.Fatalf("EventTestFailed events = %v, want exactly one for pkg2/TestFails", fails)
	}
	// The test's output line (t.Fatal("boom")) arrives as EventOutput.
	var sawBoom bool
	for _, ev := range eventsFor(evs, EventOutput) {
		if ev.Test == "TestFails" && strings.Contains(ev.Line, "boom") {
			sawBoom = true
		}
	}
	if !sawBoom {
		t.Error("EventOutput with the t.Fatal message for TestFails missing")
	}
	// A failing test is a normal finished run: ExitErr is nonzero go test
	// exit, and the failure already arrived as events above.
	fin := eventsFor(evs, EventRunFinished)
	if len(fin) != 1 {
		t.Fatalf("EventRunFinished = %v, want exactly one", fin)
	}
	if r.Running() {
		t.Error("Running must be false after EventRunFinished")
	}
}

func TestRunSubtestOnly(t *testing.T) {
	// A subtest target runs only that subtest: -run '^(TestWithSubtests)$/^(first)$'.
	r := New(fixtureDir(t))
	ctx := context.Background()

	err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg1", Run: "^(TestWithSubtests)$/^(first)$"}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	evs := drainEvents(t, r.Events())

	started := eventsFor(evs, EventTestStarted)
	if len(started) != 2 {
		t.Fatalf("EventTestStarted events = %v, want two (parent + subtest)", started)
	}
	// The parent starts to enter the subtest, and the subtest itself starts.
	tests := map[string]bool{}
	for _, ev := range started {
		tests[ev.Test] = true
	}
	if !tests["TestWithSubtests"] || !tests["TestWithSubtests/first"] {
		t.Errorf("started tests = %v, want TestWithSubtests and TestWithSubtests/first", tests)
	}
	passed := eventsFor(evs, EventTestPassed)
	if len(passed) != 2 {
		t.Fatalf("EventTestPassed events = %v, want two", passed)
	}
	if skips := eventsFor(evs, EventTestSkipped); len(skips) != 0 {
		t.Errorf("unexpected EventTestSkipped events: %v", skips)
	}
	// Sibling subtests (second/a/b) must not run at all.
	for _, ev := range testKinds(evs) {
		if strings.Contains(ev.Test, "second") {
			t.Errorf("sibling subtest leaked into subtest-only run: %v", ev)
		}
	}
}

func TestRunMultipleTargetsOneInvocation(t *testing.T) {
	// Two targets across two packages collapse into one invocation: events
	// from both packages arrive and exactly one EventRunFinished terminates.
	r := New(fixtureDir(t))
	ctx := context.Background()

	err := r.Run(ctx, []Target{
		{Pkg: "example.com/fakemod/pkg2", Run: "^(TestFails)$"},
		{Pkg: "example.com/fakemod/pkg1", Run: "^(TestPasses)$"},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	evs := drainEvents(t, r.Events())

	pkgs := map[string]bool{}
	for _, ev := range testKinds(evs) {
		pkgs[ev.Pkg] = true
	}
	if !pkgs["example.com/fakemod/pkg1"] || !pkgs["example.com/fakemod/pkg2"] {
		t.Errorf("test events cover %v, want both pkg1 and pkg2", pkgs)
	}
	fails := eventsFor(evs, EventTestFailed)
	if len(fails) != 1 || fails[0].Test != "TestFails" {
		t.Errorf("EventTestFailed = %v, want exactly one for TestFails", fails)
	}
	passed := eventsFor(evs, EventTestPassed)
	if len(passed) != 1 || passed[0].Test != "TestPasses" {
		t.Errorf("EventTestPassed = %v, want exactly one for TestPasses", passed)
	}
	if fin := eventsFor(evs, EventRunFinished); len(fin) != 1 {
		t.Errorf("EventRunFinished count = %d, want 1", len(fin))
	}
}

func TestRunAllNoRunFlag(t *testing.T) {
	// An empty Run on the target means all tests run: no -run flag, so the
	// skipped and failing tests run too.
	r := New(fixtureDir(t))
	ctx := context.Background()

	if err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg1"}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	evs := drainEvents(t, r.Events())

	if skipped := eventsFor(evs, EventTestSkipped); len(skipped) != 1 {
		t.Errorf("EventTestSkipped count = %d, want 1 (all tests ran)", len(skipped))
	}
	// TestPasses, TestWithSubtests, first, second, second/a, second/a/b.
	if passed := eventsFor(evs, EventTestPassed); len(passed) != 6 {
		t.Errorf("EventTestPassed count = %d, want 6 (all passing tests and subtests)", len(passed))
	}
}

func TestRunCanceledContext(t *testing.T) {
	// Cancellation stops the process: Run has returned already, events drain
	// to EventRunFinished, Running goes false and a new run is possible.
	// The run does not complete normally, so the terminating finished event
	// reports the ended-early run through ExitErr or a preceding
	// EventRunError with "canceled".
	r := New(fixtureDir(t))
	ctx, cancel := context.WithCancel(context.Background())

	err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg1"}})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	cancel()

	evs := drainEvents(t, r.Events())
	fin := eventsFor(evs, EventRunFinished)
	if len(fin) != 1 {
		t.Fatalf("EventRunFinished count = %d, want 1", len(fin))
	}
	// ExitErr must be non-nil unconditionally for a canceled run.
	if fin[0].ExitErr == nil {
		t.Error("EventRunFinished.ExitErr must be non-nil for a canceled run")
	}
	if r.Running() {
		t.Error("Running must be false after the canceled run finished")
	}

	// A new run on a fresh context must succeed after cancellation.
	ctx2 := context.Background()
	if err := r.Run(ctx2, []Target{{Pkg: "example.com/fakemod/pkg1", Run: "^(TestPasses)$"}}); err != nil {
		t.Fatalf("Run after canceled run: %v", err)
	}
	evs2 := drainEvents(t, r.Events())
	if passed := eventsFor(evs2, EventTestPassed); len(passed) != 1 {
		t.Errorf("run after cancellation passed = %v, want exactly one", passed)
	}
}

func TestRunWhileRunningFails(t *testing.T) {
	r := New(fixtureDir(t))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg1"}}); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg1", Run: "^(TestPasses)$"}})
	if err == nil {
		t.Fatal("second Run while running must fail")
	}
	cancel()
	// Drain the first run to completion so it does not leak into other tests.
	drainEvents(t, r.Events())
}

func TestRunValidation(t *testing.T) {
	r := New(fixtureDir(t))
	ctx := context.Background()

	if err := r.Run(ctx, nil); err == nil {
		t.Error("Run with no targets must fail")
	}
	if err := r.Run(ctx, []Target{{Pkg: ""}}); err == nil {
		t.Error("Run with an empty package path must fail")
	}
	if r.Running() {
		t.Error("failed validation must not leave Running true")
	}
}

func TestRunMissingPackage(t *testing.T) {
	// A package path that does not exist in the module: go test exits with a
	// setup error on stderr; the run finishes (ExitErr non-nil) and Running
	// returns false.
	r := New(fixtureDir(t))
	ctx := context.Background()

	if err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/no-such-pkg"}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	evs := drainEvents(t, r.Events())
	fin := eventsFor(evs, EventRunFinished)
	if len(fin) != 1 {
		t.Fatalf("EventRunFinished count = %d, want 1", len(fin))
	}
	if fin[0].ExitErr == nil {
		t.Error("EventRunFinished.ExitErr must be non-nil for a missing package")
	}
	if r.Running() {
		t.Error("Running must be false after the failed run")
	}
}

func TestBuildArgs(t *testing.T) {
	pkgs, runRe, err := buildArgs([]Target{
		{Pkg: "b/pkg", Run: "^(T2)$"},
		{Pkg: "a/pkg", Run: "^(T1)$"},
	})
	if err != nil {
		t.Fatalf("buildArgs: %v", err)
	}
	if want := []string{"a/pkg", "b/pkg"}; strings.Join(pkgs, ",") != strings.Join(want, ",") {
		t.Errorf("pkgs = %q, want %q (dedup, sorted)", pkgs, want)
	}
	if want := "^(T1)$|^(T2)$"; runRe != want {
		t.Errorf("runRe = %q, want %q (union, deterministic order)", runRe, want)
	}
	// Dedup: duplicate packages across targets collapse into one positional
	// argument.
	pkgs, _, err = buildArgs([]Target{
		{Pkg: "b/pkg", Run: "^(T2)$"},
		{Pkg: "a/pkg", Run: "^(T1)$"},
		{Pkg: "a/pkg", Run: "^(T1)$"},
	})
	if err != nil {
		t.Fatalf("buildArgs dedup: %v", err)
	}
	if want := []string{"a/pkg", "b/pkg"}; strings.Join(pkgs, ",") != strings.Join(want, ",") {
		t.Errorf("dedup pkgs = %q, want %q", pkgs, want)
	}

	pkgs, runRe, err = buildArgs([]Target{{Pkg: "a/pkg"}})
	if err != nil {
		t.Fatalf("buildArgs: %v", err)
	}
	if runRe != "" {
		t.Errorf("runRe with empty Run = %q, want empty (no -run flag)", runRe)
	}
	if len(pkgs) != 1 || pkgs[0] != "a/pkg" {
		t.Errorf("pkgs = %q, want [a/pkg]", pkgs)
	}

	_, _, err = buildArgs([]Target{{Pkg: ""}})
	if err == nil {
		t.Error("buildArgs with empty package path must fail")
	}

	// Mixing an empty Run (run all) with a non-empty Run is ambiguous: the
	// empty Run would silently disable the filter for the other package.
	_, _, err = buildArgs([]Target{
		{Pkg: "a/pkg", Run: "^(T1)$"},
		{Pkg: "b/pkg"},
	})
	if err == nil {
		t.Error("buildArgs with mixed empty/non-empty Run must fail")
	}
	if err != nil && !strings.Contains(err.Error(), "cannot mix") {
		t.Errorf("mixed Run error = %v, want the cannot-mix message", err)
	}
}

func TestTranslateEvent(t *testing.T) {
	// The action-to-event mapping, including the full subtest path pass-through
	// and the package-level pass/fail -> dropped mapping.
	got := (&streamState{}).translateEvent(&test2jsonEvent{Action: "run", Package: "p", Test: "TestParent/Sub"})
	if len(got) != 1 || got[0].Kind != EventTestStarted || got[0].Test != "TestParent/Sub" {
		t.Errorf("run -> %v, want one EventTestStarted with TestParent/Sub", got)
	}

	got = (&streamState{}).translateEvent(&test2jsonEvent{Action: "pass", Package: "p", Test: "TestParent/Sub"})
	if len(got) != 1 || got[0].Kind != EventTestPassed || got[0].Test != "TestParent/Sub" {
		t.Errorf("pass -> %v, want one EventTestPassed with TestParent/Sub", got)
	}

	got = (&streamState{}).translateEvent(&test2jsonEvent{Action: "fail", Package: "p", Test: "TestX"})
	if len(got) != 1 || got[0].Kind != EventTestFailed || got[0].Test != "TestX" {
		t.Errorf("fail -> %v, want one EventTestFailed with TestX", got)
	}

	got = (&streamState{}).translateEvent(&test2jsonEvent{Action: "skip", Package: "p", Test: "TestS"})
	if len(got) != 1 || got[0].Kind != EventTestSkipped || got[0].Test != "TestS" {
		t.Errorf("skip -> %v, want one EventTestSkipped with TestS", got)
	}

	got = (&streamState{}).translateEvent(&test2jsonEvent{Action: "output", Package: "p", Test: "TestX", Output: "line\n"})
	if len(got) != 1 || got[0].Kind != EventOutput || got[0].Line != "line" {
		t.Errorf("output -> %v, want one EventOutput with bare line", got)
	}

	// Package-level pass (empty Test) is dropped: package status is derived
	// from the test events, so no package-level event is emitted.
	got = (&streamState{}).translateEvent(&test2jsonEvent{Action: "pass", Package: "p"})
	if got != nil {
		t.Errorf("package pass -> %v, want dropped", got)
	}

	// Package-level output (empty Test) is dropped.
	got = (&streamState{}).translateEvent(&test2jsonEvent{Action: "output", Package: "p", Output: "ok p 0.1s\n"})
	if got != nil {
		t.Errorf("package-level output -> %v, want dropped", got)
	}

	// Bookkeeping actions (start/cont) map to nothing.
	got = (&streamState{}).translateEvent(&test2jsonEvent{Action: "start", Package: "p"})
	if got != nil {
		t.Errorf("start -> %v, want nil", got)
	}
}

// TestTranslateEventBuildFailure pins the X1 contract: a package that fails to
// build must surface diagnostics and a run error. The compiler diagnostics
// arrive as "build-output" events (ImportPath only) BEFORE the package's own
// events; the package-level "output" events then carry the summary line; the
// package-level "fail" with FailedBuild flushes everything as
// package-level output followed by EventRunError. A package whose tests fail
// (no FailedBuild) must NOT get a run error.
func TestTranslateEventBuildFailure(t *testing.T) {
	st := &streamState{}

	// 1. build-output lines (no Package field, ImportPath set): buffered, not
	//    emitted yet.
	got := st.translateEvent(&test2jsonEvent{Action: "build-output", ImportPath: "p", Output: "# p\n"})
	if got != nil {
		t.Errorf("build-output (first) -> %v, want buffered (nil)", got)
	}
	got = st.translateEvent(&test2jsonEvent{Action: "build-output", ImportPath: "p", Output: "./bad.go:3:9: undefined: notDefined\n"})
	if got != nil {
		t.Errorf("build-output (second) -> %v, want buffered (nil)", got)
	}

	// 2. Package-level "start" for the same package: buffered diagnostics are
	//    flushed (the package's own event stream begins, so the build phase is
	//    over); the start itself is bookkeeping and maps to nothing.
	got = st.translateEvent(&test2jsonEvent{Action: "start", Package: "p"})
	if got != nil {
		t.Errorf("start after buffered build-output -> %v, want nil (buffer flushed silently)", got)
	}

	// 3. Package-level "output" for a healthy package (no build in flight):
	//    still dropped.
	got = st.translateEvent(&test2jsonEvent{Action: "output", Package: "p", Output: "ok p 0.1s\n"})
	if got != nil {
		t.Errorf("healthy package output -> %v, want dropped", got)
	}

	// 4. A real build failure: buffer the diagnostics, then the package-level
	//    "output" for the failing package is forwarded (with the buffered
	//    build-output lines flushed before it), and the package-level "fail"
	//    with FailedBuild emits EventRunError.
	st = &streamState{}
	got = st.translateEvent(&test2jsonEvent{Action: "build-output", ImportPath: "p", Output: "# p\n"})
	got = st.translateEvent(&test2jsonEvent{Action: "build-output", ImportPath: "p", Output: "./bad.go:3:9: undefined: notDefined\n"})
	// The package's own stream begins: its package-level "output" (the
	// "FAIL\tp [build failed]" summary) is forwarded, preceded by the two
	// buffered build-output lines (flushed in order).
	got = st.translateEvent(&test2jsonEvent{Action: "output", Package: "p", Output: "FAIL\tp [build failed]\n"})
	if len(got) != 3 {
		t.Fatalf("package-level output during build failure -> %d events, want 3 (2 buffered + summary)", len(got))
	}
	if got[0].Kind != EventOutput || got[0].Line != "# p" {
		t.Errorf("event 0 = %v, want EventOutput '# p'", got[0])
	}
	if got[1].Kind != EventOutput || got[1].Line != "./bad.go:3:9: undefined: notDefined" {
		t.Errorf("event 1 = %v, want EventOutput compiler line", got[1])
	}
	if got[2].Kind != EventOutput || got[2].Line != "FAIL\tp [build failed]" {
		t.Errorf("event 2 = %v, want EventOutput 'FAIL p [build failed]'", got[2])
	}
	// The package-level fail with FailedBuild emits the run error (no more
	// buffered lines to flush).
	got = st.translateEvent(&test2jsonEvent{Action: "fail", Package: "p", FailedBuild: "p"})
	if len(got) != 1 || got[0].Kind != EventRunError || got[0].Err == nil || !strings.Contains(got[0].Err.Error(), "build failed") {
		t.Errorf("package-level fail with FailedBuild -> %v, want exactly one EventRunError with 'build failed'", got)
	}

	// 5. A package whose tests fail (no FailedBuild): package-level fail is
	//    still dropped (the individual test failures already arrived).
	st.translateEvent(&test2jsonEvent{Action: "fail", Package: "p", Test: "TestFails"})
	got = st.translateEvent(&test2jsonEvent{Action: "fail", Package: "p"})
	if got != nil {
		t.Errorf("package-level fail without FailedBuild -> %v, want dropped", got)
	}
}

// TestRunBuildFailedPackageSurfacesNotSilent pins the X1 end-to-end contract
// against a real fixture: a package that does not compile must surface an
// EventRunError (or the diagnostics as EventOutput) so the TUI is not silent.
// Before the fix, such a run produced zero events and returned to idle as if
// nothing ran.
//
// The buildfail fixture is a separate module from fakemod so that its
// build-failure does not affect fakemod's discovery (go test -list exits
// non-zero if any package in the module fails to build, which would break
// TestDiscoverFixtureModule and the TUI integration tests).
func TestRunBuildFailedPackageSurfacesNotSilent(t *testing.T) {
	buildFailDir := fixtureDir(t, "..", "buildfail")
	r := New(buildFailDir)
	ctx := context.Background()

	if err := r.Run(ctx, []Target{{Pkg: "example.com/buildfail"}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	evs := drainEvents(t, r.Events())

	// The run must produce SOME visible signal: either an EventRunError with
	// "build failed" or EventOutput lines carrying the compiler diagnostics.
	// (Both are expected in practice; at least one is required to not be silent.)
	var sawRunError, sawDiag bool
	for _, ev := range evs {
		if ev.Kind == EventRunError && ev.Err != nil && strings.Contains(ev.Err.Error(), "build failed") {
			sawRunError = true
		}
		if ev.Kind == EventOutput && (strings.Contains(ev.Line, "undefined") || strings.Contains(ev.Line, "build failed") || strings.HasPrefix(ev.Line, "#")) {
			sawDiag = true
		}
	}
	if !sawRunError && !sawDiag {
		t.Errorf("build-failed package produced no visible signal (no EventRunError 'build failed' and no diagnostic EventOutput); event kinds = %v", kinds(evs))
	}
	if fin := eventsFor(evs, EventRunFinished); len(fin) != 1 {
		t.Fatalf("EventRunFinished = %v, want exactly one", fin)
	}
	if r.Running() {
		t.Error("Running must be false after the build-failed run")
	}
}

func TestRunInvalidJSONLinesSkipped(t *testing.T) {
	// Package-level bookkeeping between test events (empty Test output lines,
	// start/cont actions) does not crash the decoder: the run completes with
	// the correct test events. This exercises the skip path of the decoder
	// against the real fixture stream's mixed content.
	r := New(fixtureDir(t))
	ctx := context.Background()

	if err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg1", Run: "^(TestWithSubtests)$/^(first)$"}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	evs := drainEvents(t, r.Events())

	// Exactly the parent and the subtest reach terminal statuses.
	term := eventsFor(evs, EventTestPassed, EventTestFailed, EventTestSkipped)
	if len(term) != 2 {
		t.Errorf("terminal test events = %v, want exactly two", term)
	}
	if runErrs := eventsFor(evs, EventRunError); len(runErrs) != 0 {
		t.Errorf("unexpected EventRunError for a clean fixture stream: %v", runErrs)
	}
}

func TestStreamInvalidJSONLine(t *testing.T) {
	// The decode-failure path of stream() with an injected fake reader: a
	// garbage mid-stream line must surface EventRunError (the stream ends
	// there; events after the garbage are not delivered).
	r := New("")
	pr, pw := io.Pipe()
	defer pr.Close()
	go func() {
		defer pw.Close()
		io.WriteString(pw, `{"Action":"run","Package":"p","Test":"TestX"}`+"\n")
		io.WriteString(pw, `{not valid json`)
		io.WriteString(pw, `{"Action":"pass","Package":"p","Test":"TestX"}`+"\n")
	}()

	err := r.stream(&exec.Cmd{}, pr)
	if err == nil {
		t.Error("stream with a dead dummy cmd must return a wait error")
	}
	// No EventRunFinished follows here: stream() is called directly (not
	// through run), so the drain stops at the decode EventRunError.
	evs := drainUntil(t, r.Events(), EventRunError)
	started := eventsFor(evs, EventTestStarted)
	if len(started) != 1 || started[0].Test != "TestX" {
		t.Errorf("started events = %v, want one TestX before the garbage", started)
	}
	errs := eventsFor(evs, EventRunError)
	if len(errs) != 1 || errs[0].Err == nil || !strings.Contains(errs[0].Err.Error(), "decode test2json stream") {
		t.Errorf("EventRunError events = %v, want exactly one decode error", errs)
	}
	// The valid line after the garbage is not delivered: the decoder stops at
	// the first failure.
	if passed := eventsFor(evs, EventTestPassed); len(passed) != 0 {
		t.Errorf("unexpected pass events after a decode failure: %v", passed)
	}
}

func TestRunAlreadyCanceledContext(t *testing.T) {
	// A context that is canceled before the call fails validation
	// synchronously: an error is returned, no run is started.
	r := New(fixtureDir(t))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg1"}})
	if err == nil {
		t.Fatal("Run with an already-canceled context must fail")
	}
	if r.Running() {
		t.Error("Running must be false after a failed validation")
	}
}

func TestRunSurfacesSetupError(t *testing.T) {
	// A package that does not exist: go test exits nonzero with the setup
	// error on stderr; the run must still terminate with exactly one
	// EventRunFinished (the stderr itself reaches go's own JSON build-output
	// stream, which the runner drops by design).
	r := New(fixtureDir(t))
	ctx := context.Background()

	if err := r.Run(ctx, []Target{{Pkg: "no/such//pattern"}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	evs := drainEvents(t, r.Events())
	fin := eventsFor(evs, EventRunFinished)
	if len(fin) != 1 {
		t.Fatalf("EventRunFinished = %v, want exactly one", fin)
	}
	if fin[0].ExitErr == nil {
		t.Error("EventRunFinished.ExitErr must be non-nil for a setup error")
	}
}

func TestKillProcessGroupNilProcess(t *testing.T) {
	// A cmd whose Process is nil (never started, or already reaped) must be
	// tolerated: no panic.
	cmd := exec.Command("true")
	if cmd.Process != nil {
		t.Fatal("a not-started cmd unexpectedly has a Process")
	}
	killProcessGroup(New(""), cmd) // must not panic
}

// TestKillProcessGroupKillsOnce pins the killKilled once-guard: a second
// call on the same (non-nil Process) cmd must be a no-op, so a stale or
// reused pgid is never signaled a second time.
func TestKillProcessGroupKillsOnce(t *testing.T) {
	r := New("")
	cmd := exec.Command("true")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer cmd.Process.Kill()

	killProcessGroup(r, cmd)
	killProcessGroup(r, cmd) // second call must be a no-op
	if got := r.killKilled.Load(); got != 1 {
		t.Fatalf("killKilled = %d after two calls, want 1 (the once-guard must fire)", got)
	}
}

func TestRunCancelKillsProcessGroup(t *testing.T) {
	// Process-group kill behavior: canceling the run must terminate the go
	// test process (the group leader), not just the parent shell. The child's
	// death is the observable effect of killing the group.
	r := New(fixtureDir(t))
	ctx, cancel := context.WithCancel(context.Background())

	if err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg1"}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	cancel()
	evs := drainEvents(t, r.Events())
	fin := eventsFor(evs, EventRunFinished)
	if len(fin) != 1 {
		t.Fatalf("EventRunFinished count = %d, want 1", len(fin))
	}
	// The process group was killed: the run did not complete its normal
	// fixture (which includes a failing and a skipped test). A killed run
	// ends early with a preceding EventRunError.
	if len(eventsFor(evs, EventRunError)) == 0 && fin[0].ExitErr == nil {
		t.Error("canceled run must report EventRunError or a non-nil ExitErr")
	}
	if r.Running() {
		t.Error("Running must be false after the killed run")
	}
}

// TestRunCancelForceClosesStdout verifies that the cancellation watcher's
// stdout.Close() unblocks a child that has stopped producing output. It uses
// a real `go test` on the fixture (which is fast) but cancels immediately:
// the child is killed and the stream reader unblocks via both the process
// death and the stdout close. The key assertion is that EventRunFinished
// arrives within a short deadline even though the child's stdout was
// force-closed mid-stream.
func TestRunCancelForceClosesStdout(t *testing.T) {
	r := New(fixtureDir(t))
	ctx, cancel := context.WithCancel(context.Background())

	if err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg1"}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	// Cancel immediately: the watcher kills the process group AND force-
	// closes stdout. The stream reader (blocked in cmd.Wait) must unblock.
	cancel()

	// Assert EventRunFinished arrives within a short deadline (the fixture
	// is fast; 10s is generous). If the stdout close didn't work, the reader
	// would hang in Wait and this would time out.
	done := make(chan []Event, 1)
	go func() {
		done <- drainEvents(t, r.Events())
	}()
	select {
	case evs := <-done:
		fin := eventsFor(evs, EventRunFinished)
		if len(fin) != 1 {
			t.Fatalf("EventRunFinished count = %d, want 1", len(fin))
		}
		if fin[0].ExitErr == nil {
			t.Error("canceled run must have non-nil ExitErr")
		}
		if r.Running() {
			t.Error("Running must be false after cancel + force-close")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("EventRunFinished not received within 10s; stdout force-close may not have unblocked the reader")
	}
}

// TestStreamWGDrainedAfterStream verifies T6: after stream() returns the wg
// is drained (Wait with a short deadline). This is a regression guard: if
// stream's defer r.wg.Done() is removed, Wait would block.
func TestStreamWGDrainedAfterStream(t *testing.T) {
	r := New("")
	pr, pw := io.Pipe()
	go func() {
		defer pw.Close()
		io.WriteString(pw, `{"Action":"run","Package":"p","Test":"TestX"}`+"\n")
	}()

	done := make(chan error, 1)
	go func() {
		done <- r.stream(&exec.Cmd{}, pr)
	}()
	// Wait for stream to return (the pipe closes after the one line).
	select {
	case <-done:
		// stream returned; wg should now be drained.
	case <-time.After(5 * time.Second):
		t.Fatal("stream did not return within 5s")
	}
	// Assert wg is drained: Wait should return immediately.
	wgWaitDone := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(wgWaitDone)
	}()
	select {
	case <-wgWaitDone:
		// Success: wg is drained.
	case <-time.After(5 * time.Second):
		t.Fatal("wg.Wait blocked after stream returned; wg.Done was not called")
	}
}

// TestRunCancelAfterFinishIsNoop pins the done-gate contract: canceling the
// context AFTER a run has finished normally must be a no-op (no spurious
// EventRunError, and a subsequent run works).
func TestRunCancelAfterFinishIsNoop(t *testing.T) {
	r := New(fixtureDir(t))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg1", Run: "^(TestPasses)$"}}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	evs := drainEvents(t, r.Events())
	if fin := eventsFor(evs, EventRunFinished); len(fin) != 1 || fin[0].ExitErr != nil {
		t.Fatalf("first run finished = %v, want exactly one with nil ExitErr", fin)
	}

	// Cancel AFTER the run finished: the done-gate must make the watcher a
	// no-op (no kill, no spurious cancel event).
	cancel()
	// No further EventRunError may be sent: nothing should arrive after the
	// finished run. The watcher is spawned synchronously inside Run, so any
	// spurious event would arrive in microseconds; 300ms is generous.
	select {
	case ev := <-r.Events():
		t.Fatalf("unexpected event after cancel-after-finish: %v", ev)
	case <-time.After(300 * time.Millisecond):
		// Success: nothing was sent.
	}

	// A subsequent run on a fresh context must work.
	if err := r.Run(context.Background(), []Target{{Pkg: "example.com/fakemod/pkg1", Run: "^(TestPasses)$"}}); err != nil {
		t.Fatalf("Run after cancel-after-finish: %v", err)
	}
	evs2 := drainEvents(t, r.Events())
	if passed := eventsFor(evs2, EventTestPassed); len(passed) != 1 {
		t.Errorf("second run passed = %v, want exactly one", passed)
	}
}

// TestRunFinishedDeliveredWhenBufferFullAtTerminator pins the C3 fix:
// waitAndFinish uses a blocking send for EventRunFinished, so the terminator
// is delivered even when the buffer was full at the moment the run finished
// (the non-blocking send in the old code dropped it, wedging the TUI in
// stateRunning forever). The test fills the buffer by running a fixture test
// with a goroutine that does NOT read the channel until the run is nearly
// done, then starts draining. The blocking send in waitAndFinish blocks until
// the reader is ready, guaranteeing delivery.
func TestRunFinishedDeliveredWhenBufferFullAtTerminator(t *testing.T) {
	r := New(fixtureDir(t))

	ctx := context.Background()
	if err := r.Run(ctx, []Target{{Pkg: "example.com/fakemod/pkg1", Run: ""}}); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Do NOT drain the channel initially. Let events accumulate in the
	// buffer. Wait a short while for the run to produce some events and
	// finish (the fixture is fast). Then start draining. The key assertion
	// is that EventRunFinished arrives even if the buffer was full when
	// waitAndFinish tried to send it: the blocking send waits for the
	// reader, so it cannot be dropped.
	//
	// Sleep briefly so the run has time to produce events and finish.
	// The fixture tests are fast (< 1s); 200ms is enough for the run to
	// complete and waitAndFinish to block on the full buffer.
	time.Sleep(200 * time.Millisecond)

	// Now drain. The blocking send in waitAndFinish is waiting for a
	// reader; this drain provides one, so the send completes and
	// EventRunFinished is delivered.
	evs := drainEvents(t, r.Events())
	fin := eventsFor(evs, EventRunFinished)
	if len(fin) != 1 {
		t.Fatalf("EventRunFinished count = %d, want 1 (C3: terminator must not be dropped on a full buffer)", len(fin))
	}
}
