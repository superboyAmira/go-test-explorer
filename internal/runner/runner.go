// Package runner executes go test as a child process: discovery via
// `go test -list '.*' ./...` and targeted runs via `go test -json -run ...`.
// It turns the raw command output into structured data (package/test lists,
// typed events) for the TUI layer.
package runner

import "context"

// Discover runs `go test -list '.*' ./...` in dir and returns the sorted list
// of package import paths that have tests, plus a map from each package path
// to its top-level test names, sorted.
//
// Packages without test files are omitted from both the list and the map.
// A module with no tests at all is not an error: it yields empty results.
func Discover(ctx context.Context, dir string) (pkgs []string, tests map[string][]string, err error) {
	return discover(ctx, dir)
}
