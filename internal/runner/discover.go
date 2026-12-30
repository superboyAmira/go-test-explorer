package runner

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// listPattern is the -list regexp: `.*` lists every top-level test in each
// package matched by ./....
const listPattern = ".*"

// modulePath returns the main module path of the module rooted at dir, by
// running `go list -m`. The trailing newline is stripped; the module path is
// the prefix that Discovery strips from package import paths so the TUI can
// show module-relative package labels (e.g. "internal/tui" instead of the
// full "gitlab.wildberries.ru/.../go-test-explorer/internal/tui").
func modulePath(ctx context.Context, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", "list", "-m")
	cmd.Dir = dir
	var out bytes.Buffer
	var stderr strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("go list -m canceled: %w", ctx.Err())
		}
		return "", fmt.Errorf("go list -m: %w; stderr: %s", err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// discover implements Discover. It is split out so Discover keeps a
// named-result signature for documentation while the implementation stays
// free to return early.
//
// module is the main module path (from `go list -m`), resolved before the
// test list so a directory that is not a module fails fast without spawning
// the -list process. It is returned even or empty when there are no packages.
func discover(ctx context.Context, dir, tags string) (pkgs []string, tests map[string][]string, module string, err error) {
	if dir == "" {
		return nil, nil, "", fmt.Errorf("discover: dir is empty")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, nil, "", fmt.Errorf("discover: resolve dir %q: %w", dir, err)
	}
	if err := goBinary(); err != nil {
		return nil, nil, "", fmt.Errorf("discover: %w", err)
	}

	// Resolve the module path first: a non-module dir fails here, before the -list
	// process is spawned, and the module path is needed to shorten labels.
	if module, err = modulePath(ctx, absDir); err != nil {
		return nil, nil, "", fmt.Errorf("discover: %w", err)
	}

	if tags != "" {
		pkgs, tests, err = discoverTagged(ctx, absDir, tags)
	} else {
		pkgs, tests, err = listTests(ctx, absDir)
	}
	if err != nil && len(pkgs) == 0 {
		return nil, nil, module, err
	}
	sort.Strings(pkgs)
	for _, names := range tests {
		sort.Strings(names)
	}
	if len(pkgs) == 0 {
		return []string{}, map[string][]string{}, module, nil
	}
	return pkgs, tests, module, err
}

func listTests(ctx context.Context, absDir string) ([]string, map[string][]string, error) {
	// Even listing tests can invoke TestMain in each package.
	cmd := exec.CommandContext(ctx, "go", "test", "-p=1", "-list", listPattern, "./...")
	cmd.Dir = absDir
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, fmt.Errorf("discover: stdout pipe: %w", err)
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("discover: start go test: %w", err)
	}

	scan := bufio.NewScanner(stdout)
	scan.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	pkgs, tests := parseListOutput(scan)

	if scanErr := scan.Err(); scanErr != nil {
		// Drain the process before reporting; stderr content is included below.
		_ = cmd.Wait()
		return nil, nil, fmt.Errorf("discover: read go test stdout: %w; stderr: %s", scanErr, strings.TrimSpace(stderr.String()))
	}

	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return nil, nil, fmt.Errorf("discover: go test canceled: %w", ctx.Err())
		}
		// A failing package makes the whole command exit nonzero. The
		// parser already restricted the results to completed ok summaries.
		return pkgs, tests, fmt.Errorf("discover: go test -list: %w; stderr:\n%s", err, strings.TrimSpace(stderr.String()))
	}

	return pkgs, tests, nil
}

// parseListOutput parses the line-oriented stdout of `go test -list '.*'
// ./...` into a package list and a map from package path to its top-level
// test names.
//
// `go test -list` prints each package's test names first, then that
// package's summary line, so names are buffered (pending) until the summary
// that closes them: an `ok  <path>\t<elapsed>` summary attributes the
// pending names to <path> (the path is the second tab-separated field; a
// summary without a readable path is skipped rather than misattributed). A
// `?   <path>` summary carries no names (no test files) and is not listed.
// A line that is neither a bare test name nor a recognized summary (e.g.
// `FAIL <pkg> [build failed]` or a `#` build-error line) flushes any
// pending names without attributing them, so a package that fails to build
// cannot steal the next package's names or vice versa.
func parseListOutput(scan *bufio.Scanner) (pkgs []string, tests map[string][]string) {
	tests = map[string][]string{}
	var pending []string
	for scan.Scan() {
		line := scan.Text()
		if line == "" {
			continue
		}
		if isPkgSummary(line) {
			// Only `ok` summaries can yield test names (a package with test
			// files); `?` summaries carry none and are not listed.
			if hasSummaryNames(line) && len(pending) > 0 {
				if pkg, ok := summaryPath(line); ok {
					tests[pkg] = pending
					pkgs = append(pkgs, pkg)
				}
			}
			pending = nil
			continue
		}
		// A non-test-name, non-summary line (build failure marker etc.):
		// flush pending without attributing them.
		if isBuildNoise(line) {
			pending = nil
			continue
		}
		pending = append(pending, line)
	}
	return pkgs, tests
}

// hasSummaryNames reports whether the summary line carries test names, i.e.
// it is an `ok` summary (a package with test files).
func hasSummaryNames(line string) bool { return strings.HasPrefix(line, "ok ") }

// isPkgSummary reports whether line is a package summary line, e.g.
// `ok  example.com/mod/pkg1  0.034s` or `?  example.com/mod/pkg2  [no test
// files]`. These summaries start with a status word; listed test names never
// start with "ok " or "? ", so the prefix identifies summary lines
// unambiguously.
func isPkgSummary(line string) bool {
	return strings.HasPrefix(line, "ok ") || strings.HasPrefix(line, "? ")
}

// summaryPath extracts the package import path from a summary line (second
// tab-separated field). It reports ok=false when the line has no tab
// separator or an empty path: the path cannot be determined reliably and the
// caller skips the package rather than inventing one.
func summaryPath(line string) (string, bool) {
	fields := strings.Split(line, "\t")
	if len(fields) < 2 {
		return "", false
	}
	path := strings.TrimSpace(fields[1])
	if path == "" {
		return "", false
	}
	return path, true
}

// isBuildNoise reports whether line is a build-failure marker emitted by
// `go test -list` when a package's test files fail to build (e.g. `FAIL
// example.com/mod/pkg  [build failed]` or a `# ...` compile-error line).
// These lines are not package summary lines (isPkgSummary) and not bare test
// names; without distinguishing them their names would leak into the next
// package's pending list.
func isBuildNoise(line string) bool {
	return strings.HasPrefix(line, "FAIL") || strings.HasPrefix(line, "#")
}
