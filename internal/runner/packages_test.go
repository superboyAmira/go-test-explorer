package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIntegrationPackageProcesses(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "")
	t.Setenv("PARENTS", filepath.Join(dir, "parents"))
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.org/suite\n\ngo 1.21\n")
	for _, pkg := range []string{"first", "second"} {
		writeFile(t, filepath.Join(dir, pkg, "setup_test.go"), `package suite
import ("fmt"; "os"; "testing"; "path/filepath")
func TestMain(m *testing.M) {
	f, err := os.OpenFile(os.Getenv("PARENTS"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil { panic(err) }
	fmt.Fprintln(f, os.Getppid())
	f.Close()
	dir,_ := os.Getwd()
	if filepath.Base(dir)=="first" {
		fmt.Fprintln(os.Stderr, "integration setup failed: No such container")
		os.Exit(1)
	}
	os.Exit(m.Run())
}
func TestJob(t *testing.T) {}
`)
	}
	for _, targets := range [][]Target{{{Pkg: "./first"}, {Pkg: "./second"}}, {{Pkg: "./..."}}} {
		r := NewWithTags(dir, "integration,extra")
		if err := r.Run(t.Context(), targets); err != nil {
			t.Fatal(err)
		}
		evs := drainEvents(t, r.Events())
		data, err := os.ReadFile(os.Getenv("PARENTS"))
		if err != nil {
			t.Fatal(err)
		}
		ids := strings.Fields(string(data))
		if len(ids) != 2 || ids[0] == ids[1] {
			t.Errorf("expected separate parent processes, got %v", ids)
		}
		if err := os.Remove(os.Getenv("PARENTS")); err != nil {
			t.Fatal(err)
		}
		failures := eventsFor(evs, EventRunError)
		if len(failures) != 1 || failures[0].Pkg != "example.org/suite/first" ||
			!strings.Contains(failures[0].Err.Error(), "No such container") {
			t.Errorf("missing package setup failure: %v", failures)
		}
		passes := eventsFor(evs, EventTestPassed)
		if len(passes) != 1 || passes[0].Pkg != "example.org/suite/second" ||
			len(eventsFor(evs, EventTestFailed)) != 0 || evs[len(evs)-1].ExitErr == nil {
			t.Fatalf("wrong run outcome: %v", evs)
		}
	}
}

func TestInterleavedPackageFailure(t *testing.T) {
	st := &streamState{}
	for _, e := range []test2jsonEvent{
		{Action: "output", Package: "a", Output: "setup failed: missing service\n"},
		{Action: "output", Package: "b", Output: "other package\n"},
		{Action: "pass", Package: "b"},
		{Action: "output", Package: "a", Output: "FAIL\ta\t0.03s\n"},
	} {
		if evs := st.translateEvent(&e); len(evs) > 0 {
			t.Fatal(evs)
		}
	}
	got := st.translateEvent(&test2jsonEvent{Action: "fail", Package: "a"})
	if len(got) != 3 || got[0].Kind != EventOutput || got[0].Line != "setup failed: missing service" ||
		got[2].Kind != EventRunError || got[2].Pkg != "a" || got[2].Err.Error() != got[0].Line {
		t.Fatalf("missing or mixed diagnostics: %v", got)
	}
}

func TestCancelIntegrationQueue(t *testing.T) {
	r := NewWithTags(fixtureDir(t), "integration")
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithCancel(t.Context())
		if err := r.Run(ctx, []Target{{Pkg: "./pkg2", Run: "^TestSleeps$"}, {Pkg: "./z-never-started", Run: "^TestSleeps$"}}); err != nil {
			cancel()
			t.Fatal(err)
		}
		first := drainUntil(t, r.Events(), EventTestStarted, EventRunFinished)
		cancel()
		if first[len(first)-1].Kind != EventTestStarted {
			t.Fatalf("expected sleeping test to start: %v", first)
		}
		rest := drainEvents(t, r.Events())
		if len(eventsFor(rest, EventPackageStarted, EventTestPassed)) > 0 || rest[len(rest)-1].ExitErr != context.Canceled {
			t.Fatalf("canceled run continued: %v", rest)
		}
	}
}
