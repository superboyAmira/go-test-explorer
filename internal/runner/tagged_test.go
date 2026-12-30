package runner

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestTaggedDiscoveryAndRun(t *testing.T) {
	t.Setenv("GOFLAGS", "")
	dir := t.TempDir()
	const pkg = "example.com/tagged"
	writeFile(t, filepath.Join(dir, "go.mod"), "module "+pkg+"\n\ngo 1.21\n")
	writeFile(t, filepath.Join(dir, "unit_test.go"), `package tagged
import "testing"
func TestUnit(t *testing.T) {}
`)
	writeFile(t, filepath.Join(dir, "integration_test.go"), `//go:build integration

package tagged_test
import (
	"os"
	check "testing"
)
func TestMain(m *check.M) {
	if err := os.WriteFile("booted", nil, 0600); err != nil { panic(err) }
	os.Exit(m.Run())
}
func TestIntegration(t *check.T) {}
type suite struct{}
func (suite) TestMethod(t *check.T) {}
`)
	writeFile(t, filepath.Join(dir, "review_test.go"), `//go:build integration && reviewcases

package tagged
import "testing"
func TestReview(t *testing.T) {}
`)

	ctx := context.Background()
	for _, tc := range []struct {
		tags string
		want []string
	}{
		{"", []string{"TestUnit"}},
		{"integration", []string{"TestIntegration", "TestUnit"}},
		{"integration,reviewcases", []string{"TestIntegration", "TestReview", "TestUnit"}},
	} {
		pkgs, tests, module, err := NewWithTags(dir, tc.tags).Discover(ctx, "")
		if err != nil {
			t.Fatalf("tags %q: %v", tc.tags, err)
		}
		if module != pkg || !slices.Equal(pkgs, []string{pkg}) || !slices.Equal(tests[pkg], tc.want) {
			t.Fatalf("tags %q: got %s %v %v, want %v", tc.tags, module, pkgs, tests, tc.want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "booted")); !os.IsNotExist(err) {
		t.Fatalf("expected no TestMain side effects during discovery, stat: %v", err)
	}

	r := NewWithTags(dir, "integration")
	if err := r.Run(ctx, []Target{{Pkg: pkg, Run: "^TestIntegration$"}}); err != nil {
		t.Fatal(err)
	}
	events := drainEvents(t, r.Events())
	passed := eventsFor(events, EventTestPassed)
	if len(passed) != 1 || passed[0].Test != "TestIntegration" || events[len(events)-1].ExitErr != nil {
		t.Fatalf("expected just TestIntegration to pass, got %v", events)
	}
}

func TestTaggedDiscoveryMatchesGoListOfTests(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/list\n\ngo 1.21\n")
	writeFile(t, filepath.Join(dir, "list_test.go"), `package list
import (
	"fmt"
	"testing"
)
func Test(t *testing.T) {}
func TestÉ(t *testing.T) {}
func BenchmarkSlow(b *testing.B) {}
func FuzzInput(f *testing.F) {}
func Example() {
	fmt.Println("hello")
	// Output: hello
}
func Example_noOutput() {}
`)
	ctx := context.Background()
	_, want, module, err := New(dir).Discover(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	_, got, _, err := NewWithTags(dir, "integration").Discover(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(want[module]) == 0 || !slices.Equal(got[module], want[module]) {
		t.Fatalf("discovered %v, go test -list returned %v", got, want)
	}
}
