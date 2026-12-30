package runner

import (
	"bufio"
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
	pkgs, tests, module, err := New("").Discover(context.Background(), fixtureDir(t))
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}

	// The module path is the fixture's go.mod module statement; it is returned
	// so the TUI can strip it from package labels.
	if module != "example.com/fakemod" {
		t.Fatalf("module = %q, want %q", module, "example.com/fakemod")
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
		"example.com/fakemod/pkg2": {"TestFails", "TestSleeps"},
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
	if names := tests["example.com/fakemod/pkg2"]; len(names) != 2 || names[0] != "TestFails" || names[1] != "TestSleeps" {
		t.Errorf("tests[pkg2] contents = %q, want [TestFails TestSleeps]", names)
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

func TestPartialList(t *testing.T) {
	dir := t.TempDir()
	const module = "example.com/mixed"
	writeFile(t, filepath.Join(dir, "go.mod"), "module "+module+"\n\ngo 1.21\n")
	writeFile(t, filepath.Join(dir, "bad", "broken_test.go"), "package bad\nvar x = missingSymbol\n")
	writeFile(t, filepath.Join(dir, "good", "good_test.go"), `package good
import "testing"
func TestZ(t *testing.T) {}
func TestA(t *testing.T) {}
`)

	pkgs, tests, gotModule, err := New(dir).Discover(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "missingSymbol") {
		t.Fatalf("want compiler diagnostic, got %v", err)
	}
	const good = module + "/good"
	if gotModule != module || len(pkgs) != 1 || pkgs[0] != good {
		t.Fatalf("module = %q, packages = %v, want only %s", gotModule, pkgs, good)
	}
	if len(tests) != 1 || strings.Join(tests[good], ",") != "TestA,TestZ" {
		t.Fatalf("want sorted tests from the working package, got %v", tests)
	}
}

func TestDiscoverEmptyModule(t *testing.T) {
	// A module with no tests at all is not an error: empty results.
	empty := t.TempDir()
	writeFile(t, filepath.Join(empty, "go.mod"), "module example.com/empty\n\ngo 1.21\n")
	writeFile(t, filepath.Join(empty, "main.go"), "package main\n\nfunc main() {}\n")

	pkgs, tests, _, err := New("").Discover(context.Background(), empty)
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
	_, _, _, err := New("").Discover(context.Background(), missing)
	if err == nil {
		t.Fatal("Discover on missing dir must fail")
	}
	if !strings.Contains(err.Error(), "no such file") {
		t.Errorf("error %q does not mention the missing directory", err)
	}
}

func TestDiscoverDirWithoutModule(t *testing.T) {
	// No go.mod anywhere up the tree: `go list -m` yields "command-line-arguments"
	// (not an error) but `go test -list` fails with a module-setup error that
	// lands on stderr; Discover must report it.
	plain := t.TempDir()
	writeFile(t, filepath.Join(plain, "x.txt"), "hello\n")

	_, _, _, err := New("").Discover(context.Background(), plain)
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

	_, _, _, err := New("").Discover(ctx, fixtureDir(t))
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

	_, _, _, err := New("").Discover(ctx, fixtureDir(t))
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

func TestParseListOutputBuildNoiseFlush(t *testing.T) {
	// A build-failure package (its names followed by a FAIL marker) must not
	// steal the next package's names: the flush-without-attribution path.
	out := strings.Join([]string{
		"TestA",
		"TestB",
		"FAIL\texample.com/fakemod/pkgbad\t[build failed]",
		"",
		"TestC",
		"ok  \texample.com/fakemod/pkg1\t0.01s",
	}, "\n")
	pkgs, tests := parseListOutput(bufio.NewScanner(strings.NewReader(out)))
	if len(pkgs) != 1 || pkgs[0] != "example.com/fakemod/pkg1" {
		t.Fatalf("pkgs = %q, want [example.com/fakemod/pkg1]", pkgs)
	}
	got := tests["example.com/fakemod/pkg1"]
	if len(got) != 1 || got[0] != "TestC" {
		t.Fatalf("tests[pkg1] = %q, want [TestC] (the failed package's names must not leak)", got)
	}
	if len(tests) != 1 {
		t.Fatalf("tests = %v, want exactly one package", tests)
	}
}

func TestParseListOutputSummaryWithoutTab(t *testing.T) {
	// A summary line without a tab-separated path cannot be attributed: the
	// package is skipped rather than misparsed.
	out := strings.Join([]string{
		"TestA",
		"ok  example.com/fakemod/pkg1 0.01s", // no tab
	}, "\n")
	pkgs, tests := parseListOutput(bufio.NewScanner(strings.NewReader(out)))
	if len(pkgs) != 0 {
		t.Fatalf("pkgs = %q, want empty (no tab -> no path)", pkgs)
	}
	if len(tests) != 0 {
		t.Fatalf("tests = %v, want empty", tests)
	}
}

func TestSummaryPath(t *testing.T) {
	if pkg, ok := summaryPath("ok  \texample.com/fakemod/pkg1\t0.034s"); !ok || pkg != "example.com/fakemod/pkg1" {
		t.Fatalf("summaryPath(ok line) = %q, %v, want the path and true", pkg, ok)
	}
	if pkg, ok := summaryPath("ok without tab"); ok || pkg != "" {
		t.Fatalf("summaryPath(no tab) = %q, %v, want false", pkg, ok)
	}
	if pkg, ok := summaryPath("ok \t"); ok || pkg != "" {
		t.Fatalf("summaryPath(empty path) = %q, %v, want false", pkg, ok)
	}
}

func TestIsPkgSummaryQuestionPrefix(t *testing.T) {
	// A `?   <path>  [no test files]` summary line (a package with no test
	// files) is a package summary and must be recognized as such; the `? `
	// prefix is the discriminator.
	line := "?   example.com/mod/pkg2  [no test files]"
	if !isPkgSummary(line) {
		t.Fatalf("isPkgSummary(%q) = false, want true (the ? prefix marks a no-test-files summary)", line)
	}
	// And parseListOutput must skip such a summary: no package is listed and
	// no pending names are attributed to it.
	out := strings.Join([]string{
		"TestA",
		line,
	}, "\n")
	pkgs, tests := parseListOutput(bufio.NewScanner(strings.NewReader(out)))
	if len(pkgs) != 0 {
		t.Fatalf("pkgs = %q, want empty (a ? summary carries no names and is not listed)", pkgs)
	}
	if len(tests) != 0 {
		t.Fatalf("tests = %v, want empty", tests)
	}
}
