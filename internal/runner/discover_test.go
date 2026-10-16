package runner

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fixtureDir resolves a path under testdata/fakemod relative to this test
// file's directory. This is the unified convention for all tasks: fixtures
// resolve relative to the test file, never from the cwd.
func fixtureDir(t *testing.T, parts ...string) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	base := filepath.Dir(thisFile)
	return filepath.Join(append([]string{base, "testdata", "fakemod"}, parts...)...)
}

func TestDiscoverFixtureModule(t *testing.T) {
	pkgs, tests, err := New("").Discover(context.Background(), fixtureDir(t))
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}

	wantPkgs := []string{"example.com/fakemod/pkg1", "example.com/fakemod/pkg2"}
	if len(pkgs) != len(wantPkgs) {
		t.Fatalf("pkgs = %q, want %q", pkgs, wantPkgs)
	}
	for i, want := range wantPkgs {
		if pkgs[i] != want {
			t.Fatalf("pkgs[%d] = %q, want %q", i, pkgs[i], want)
		}
	}

	wantTests := map[string][]string{
		"example.com/fakemod/pkg1": {"TestPasses", "TestSkipped", "TestWithSubtests"},
		"example.com/fakemod/pkg2": {"TestFails"},
	}
	if len(tests) != len(wantTests) {
		t.Fatalf("tests = %v, want %v", tests, wantTests)
	}
	for pkg, names := range wantTests {
		got := tests[pkg]
		if len(got) != len(names) {
			t.Fatalf("tests[%q] = %q, want %q", pkg, got, names)
		}
		for i, want := range names {
			if got[i] != want {
				t.Fatalf("tests[%q][%d] = %q, want %q", pkg, i, got[i], want)
			}
		}
	}
	if names := tests["example.com/fakemod/pkg1"]; names[0] != "TestPasses" || names[1] != "TestSkipped" || names[2] != "TestWithSubtests" {
		t.Errorf("tests[pkg1] contents = %q, want the pkg1 fixture tests", names)
	}
	if names := tests["example.com/fakemod/pkg2"]; len(names) != 1 || names[0] != "TestFails" {
		t.Errorf("tests[pkg2] contents = %q, want [TestFails]", names)
	}

	// pkgnotests has production code but no test files; -list reports it as
	// `? pkg [no test files]` and it must not appear anywhere.
	for _, pkg := range pkgs {
		if strings.Contains(pkg, "pkgnotests") {
			t.Errorf("pkgnotests leaked into pkgs: %q", pkg)
		}
	}
	if _, ok := tests["example.com/fakemod/pkgnotests"]; ok {
		t.Errorf("pkgnotests leaked into tests map")
	}
}

func TestDiscoverEmptyModule(t *testing.T) {
	// A module with no tests at all is not an error: empty results.
	empty := t.TempDir()
	writeFile(t, filepath.Join(empty, "go.mod"), "module example.com/empty\n\ngo 1.21\n")
	writeFile(t, filepath.Join(empty, "main.go"), "package main\n\nfunc main() {}\n")

	pkgs, tests, err := New("").Discover(context.Background(), empty)
	if err != nil {
		t.Fatalf("Discover on module without tests: %v", err)
	}
	if len(pkgs) != 0 {
		t.Fatalf("pkgs = %q, want empty", pkgs)
	}
	if len(tests) != 0 {
		t.Fatalf("tests = %v, want empty", tests)
	}
	if pkgs == nil || tests == nil {
		t.Fatalf("pkgs/tests must be non-nil empty: %q / %v", pkgs, tests)
	}
}

// TestDiscoverMissingDir: a dir that does not exist makes `go test -list`
// fail (Start chdir error) and Discover must report it.
func TestDiscoverMissingDir(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist")
	_, _, err := New("").Discover(context.Background(), missing)
	if err == nil {
		t.Fatal("Discover on missing dir must fail")
	}
	if !strings.Contains(err.Error(), "no such file") {
		t.Errorf("error %q does not mention the missing directory", err)
	}
}

func TestDiscoverDirWithoutModule(t *testing.T) {
	// No go.mod anywhere up the tree: go test ./... fails with a setup error
	// that lands on stderr; Discover must report it.
	plain := t.TempDir()
	writeFile(t, filepath.Join(plain, "x.txt"), "hello\n")

	_, _, err := New("").Discover(context.Background(), plain)
	if err == nil {
		t.Fatal("Discover on dir without a module must fail")
	}
	if !strings.Contains(err.Error(), "stderr") {
		t.Errorf("error %q does not include stderr content", err)
	}
}

func TestDiscoverCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err := New("").Discover(ctx, fixtureDir(t))
	if err == nil {
		t.Fatal("Discover with canceled context must fail")
	}
}

// TestDiscoverTimeout verifies that the 30-second discovery timeout is
// enforced: with a 100ms context deadline the call fails with a timeout
// error before the go toolchain can complete.
func TestDiscoverTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	_, _, err := New("").Discover(ctx, fixtureDir(t))
	if err == nil {
		t.Fatal("Discover with an expired deadline must fail")
	}
	// The error should mention the deadline or cancellation.
	if !strings.Contains(err.Error(), "deadline") &&
		!strings.Contains(err.Error(), "canceled") {
		t.Errorf("error %q does not mention deadline or canceled", err.Error())
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
