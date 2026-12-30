package runner

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBurstDelivery(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/burst\n\ngo 1.21\n")
	writeFile(t, filepath.Join(dir, "burst_test.go"), `package burst
import "testing"
func TestBurst(t *testing.T) {
	for i := 0; i < 1000; i++ { t.Logf("message %d", i) }
}
func TestLast(t *testing.T) {}
`)
	r := New(dir)
	if err := r.Run(t.Context(), []Target{{Pkg: "./..."}}); err != nil {
		t.Fatal(err)
	}
	// Simulate a slow display. Read only once the queue is saturated.
	deadline := time.After(20 * time.Second)
	for len(r.Events()) < cap(r.Events()) {
		select {
		case <-deadline:
			t.Fatal("event queue did not fill")
		case <-time.After(time.Millisecond):
		}
	}
	time.Sleep(50 * time.Millisecond)
	events := drainEvents(t, r.Events())
	lines := 0
	for _, ev := range events {
		if ev.Kind == EventOutput && strings.Contains(ev.Line, "message ") {
			lines++
		}
	}
	passed := eventsFor(events, EventTestPassed)
	if lines != 1000 || len(passed) != 2 || passed[1].Test != "TestLast" {
		t.Fatalf("received %d of 1000 logs, passed %v", lines, passed)
	}
}

func TestRepeatedRunsExecuteAgain(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/repeat\n\ngo 1.21\n")
	writeFile(t, filepath.Join(dir, "repeat_test.go"), `package repeat
import (
	"testing"
	"time"
)
func TestRepeat(t *testing.T) { t.Log("timestamp", time.Now().UnixNano()) }
`)
	r := New(dir)
	run := func() string {
		t.Helper()
		if err := r.Run(t.Context(), []Target{{Pkg: ".", Run: "^TestRepeat$"}}); err != nil {
			t.Fatal(err)
		}
		events := drainEvents(t, r.Events())
		if err := events[len(events)-1].ExitErr; err != nil {
			t.Fatalf("run failed: %v", err)
		}
		for _, ev := range events {
			if ev.Kind == EventOutput && strings.Contains(ev.Line, "timestamp ") {
				return ev.Line
			}
		}
		t.Fatal("missing timestamp")
		return ""
	}
	if first, second := run(), run(); first == second {
		t.Fatalf("second run replayed cached output: %s", second)
	}
}

func TestTimeoutReport(t *testing.T) {
	t.Setenv("GOFLAGS", "-timeout=150ms")
	r := New(fixtureDir(t))
	if err := r.Run(t.Context(), []Target{{Pkg: "./pkg2", Run: "^TestSleeps$"}}); err != nil {
		t.Fatal(err)
	}
	events := drainEvents(t, r.Events())
	failures := eventsFor(events, EventTestFailed)
	if len(failures) == 0 || failures[0].Test != "TestSleeps" {
		t.Errorf("missing failure for TestSleeps: %v", failures)
	}
	errs := eventsFor(events, EventRunError)
	if len(errs) != 1 || !strings.Contains(errs[0].Err.Error(), "timed out after 150ms") {
		t.Fatalf("expected timeout in status, got %v", errs)
	}
}
