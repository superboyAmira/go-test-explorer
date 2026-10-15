package pkg2

import "testing"

// TestFails is a failing top-level test; a later execution task relies on it.
func TestFails(t *testing.T) {
	t.Fatal("boom")
}
