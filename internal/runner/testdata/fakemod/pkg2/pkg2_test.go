package pkg2

import (
	"testing"
	"time"
)

// TestFails is a failing top-level test; a later execution task relies on it.
func TestFails(t *testing.T) {
	t.Fatal("boom")
}

// TestSleeps sleeps long enough that a run-all is still in flight when a
// cancel arrives, while targeted runs whose -run regexp excludes it are
// unaffected. It exists so abort/cancel tests are deterministic: a run-all is
// guaranteed to be running when the cancel is issued.
func TestSleeps(t *testing.T) {
	time.Sleep(2 * time.Second)
}
