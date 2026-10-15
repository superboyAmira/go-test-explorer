package pkg1

import "testing"

// TestPasses is a passing top-level test.
func TestPasses(t *testing.T) {}

// TestWithSubtests has t.Run subtests, including a nested a/b chain, to
// exercise subtest insertion in later tasks.
func TestWithSubtests(t *testing.T) {
	t.Run("first", func(t *testing.T) {})
	t.Run("second", func(t *testing.T) {
		t.Run("a", func(t *testing.T) {
			t.Run("b", func(t *testing.T) {})
		})
	})
}

// TestSkipped is a skipped top-level test.
func TestSkipped(t *testing.T) {
	t.Skip("skipped on purpose")
}
