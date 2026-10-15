// Package pkgnotests has production code but no test files; `go test -list`
// reports it as `? pkg [no test files]` and discovery must omit it.
package pkgnotests

// Add returns the sum of a and b.
func Add(a, b int) int { return a + b }
