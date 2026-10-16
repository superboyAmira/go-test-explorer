package runner

import (
	"bufio"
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

// discover implements Discover. It is split out so Discover keeps a
// named-result signature for documentation while the implementation stays
// free to return early.
func discover(ctx context.Context, dir string) (pkgs []string, tests map[string][]string, err error) {
	if dir == "" {
		return nil, nil, fmt.Errorf("discover: dir is empty")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("discover: resolve dir %q: %w", dir, err)
	}
	if _, err := exec.LookPath("go"); err != nil {
		return nil, nil, fmt.Errorf("discover: go binary not found in PATH: %w", err)
	}

	cmd := exec.CommandContext(ctx, "go", "test", "-list", listPattern, "./...")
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

	tests = map[string][]string{}
	scan := bufio.NewScanner(stdout)
	scan.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	// `go test -list` prints each package's test names first, then that
	// package's summary line, so names are buffered until the header that
	// closes them. Blank lines separate packages. A line that is neither a
	// bare test name nor a recognized `ok`/`?` summary (e.g. `FAIL <pkg>
	// [build failed]` or a `#` build-error line) is treated as a header: it
	// flushes any pending names without attributing them, so a package that
	// fails to build cannot steal the next package's names or vice versa.
	var pending []string
	for scan.Scan() {
		line := scan.Text()
		if line == "" {
			continue
		}
		if isPkgHeader(line) {
			// Packages with test files appear as `ok  <path>\t<elapsed>`;
			// packages without test files appear as `?   <path>\t[no test
			// files]`. Only the former can yield test names, so only the
			// former is listed; a package with no listed names has no tests
			// and is omitted per the contract.
			if strings.HasPrefix(line, "ok ") && len(pending) > 0 {
				if pkg, ok := pkgHeaderPath(line); ok {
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

	if scanErr := scan.Err(); scanErr != nil {
		// Drain the process before reporting; stderr content is included below.
		_ = cmd.Wait()
		return nil, nil, fmt.Errorf("discover: read go test stdout: %w; stderr: %s", scanErr, strings.TrimSpace(stderr.String()))
	}

	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return nil, nil, fmt.Errorf("discover: go test canceled: %w", ctx.Err())
		}
		return nil, nil, fmt.Errorf("discover: go test exited nonzero: %w; stderr: %s", err, strings.TrimSpace(stderr.String()))
	}

	sort.Strings(pkgs)
	for _, names := range tests {
		sort.Strings(names)
	}
	if len(pkgs) == 0 {
		return []string{}, map[string][]string{}, nil
	}
	return pkgs, tests, nil
}

// isPkgHeader reports whether line is a package summary line, e.g.
// `ok  example.com/mod/pkg1  0.034s` or `?  example.com/mod/pkg2  [no test files]`.
// These summaries start with a status word; listed test names never start
// with "ok " or "? ", so the prefix identifies summary lines unambiguously.
func isPkgHeader(line string) bool {
	return strings.HasPrefix(line, "ok ") || strings.HasPrefix(line, "? ")
}

// pkgHeaderPath extracts the package import path from a summary line
// (second tab-separated field). It reports ok=false when the line has no tab
// separator: the path cannot be determined reliably and the caller skips the
// package rather than inventing one.
func pkgHeaderPath(line string) (string, bool) {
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
// These lines are not package summary lines (isPkgHeader) and not bare test
// names; without distinguishing them their names would leak into the next
// package's pending list.
func isBuildNoise(line string) bool {
	return strings.HasPrefix(line, "FAIL") || strings.HasPrefix(line, "#")
}
