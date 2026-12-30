package tui

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/runner"
	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

func TestFolderSelection(t *testing.T) {
	const base = "example.org/mod/integration"
	pkgs := []string{base, base + "/01_first", base + "/nested/02_second", base + "_other"}
	tests := make(map[string][]string)
	for _, pkg := range pkgs {
		tests[pkg] = []string{"TestJob"}
	}
	m := New(runner.New(""))
	m.width, m.height = 110, 10
	m.Update(discoveryMsg{module: "example.org/mod", pkgs: pkgs, tests: tests})
	folder := m.tree.Cursor
	if folder.Kind != tree.KindFolder || folder.Name != "integration" || len(m.tree.VisibleNodes()) != 2 {
		t.Fatalf("unexpected collapsed tree:\n%s", m.View())
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "4 packages") ||
		!strings.Contains(view, "integration/  (3 packages)") || strings.Contains(view, "01_first") {
		t.Fatalf("unexpected folder counts:\n%s", view)
	}
	want := []runner.Target{{Pkg: pkgs[0]}, {Pkg: pkgs[1]}, {Pkg: pkgs[2]}}
	if got := m.targetsFor(folder); !reflect.DeepEqual(got, want) {
		t.Fatalf("collapsed folder targets = %v, want %v", got, want)
	}

	m.Update(key(tea.KeySpace))
	m.Update(key(tea.KeyDown))
	if !strings.Contains(m.View(), ". (this package)") || m.tree.Cursor != m.tree.Find(base) {
		t.Fatalf("missing local package:\n%s", m.View())
	}
	for _, pkg := range pkgs[:2] {
		got := m.targetsFor(m.tree.Cursor)
		if len(got) != 1 || got[0].Pkg != pkg || got[0].Run != "^(TestJob)$" {
			t.Fatalf("expected only %s, got %v", pkg, got)
		}
		m.Update(key(tea.KeyDown))
	}
	nested := m.tree.Cursor
	if nested.Name != "nested" || !reflect.DeepEqual(m.targetsFor(nested), want[2:]) {
		t.Fatalf("wrong subfolder targets: %v", m.targetsFor(nested))
	}
	m.Update(key(tea.KeyEnter))
	defer m.cancel()
	if counts := m.tree.CountByStatus(); counts[tree.StatusRunning] != 1 || counts[tree.StatusNotRun] != 3 {
		t.Fatalf("wrong selection: %v", counts)
	}
	if m.tree.StatusOf(folder) != tree.StatusRunning {
		t.Fatal("running descendant not reflected on folder")
	}
	m.Update(runner.Event{Kind: runner.EventTestFailed, Pkg: pkgs[2], Test: "TestJob"})
	m.Update(runner.Event{Kind: runner.EventRunFinished})
	if m.tree.StatusOf(folder) != tree.StatusFailed || m.tree.StatusOf(nested) != tree.StatusFailed {
		t.Fatal("failure not reflected on both ancestors")
	}
}

func TestFolderRunSequential(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOFLAGS", "-p=4")
	t.Setenv("GOWORK", "off")
	t.Setenv("SETUP_LOCK", filepath.Join(dir, "active"))
	write := func(name, data string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.org/suite\n\ngo 1.21\n")
	// Each package owns its environment for the entire TestMain lifetime.
	for _, pkg := range []string{"integration", "integration/child", "other"} {
		write(pkg+"/job_test.go", `//go:build integration

package suite
import ("testing"; "time"; "os")

func TestMain(m *testing.M) {
	lock := os.Getenv("SETUP_LOCK")
	if err := os.Mkdir(lock, 0700); err != nil { panic(err) }
	code := m.Run()
	if err := os.Remove(lock); err != nil { panic(err) }
	os.Exit(code)
}

func TestJob(t *testing.T) { time.Sleep(150*time.Millisecond) }
`)
	}
	m := New(runner.NewWithTags(dir, "integration"))
	pkgs, tests, module, err := m.runner.Discover(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	m.Update(discoveryMsg{module: module, pkgs: pkgs, tests: tests})
	run := func(key tea.KeyMsg, want int) {
		t.Helper()
		_, cmd := m.Update(key)
		deadline := time.After(30 * time.Second)
		for cmd != nil {
			msg := make(chan tea.Msg, 1)
			go func(c tea.Cmd) { msg <- c() }(cmd)
			select {
			case ev := <-msg:
				_, cmd = m.Update(ev)
			case <-deadline:
				t.Fatal("run did not finish")
			}
		}
		if counts := m.tree.CountByStatus(); m.err != nil || counts[tree.StatusPassed] != want ||
			counts[tree.StatusNotRun] != 3-want || m.tree.StatusOf(m.tree.Cursor) != tree.StatusPassed {
			t.Fatalf("run %s: error %v, counts %v, logs %v", key, m.err, counts, m.out.lines)
		}
	}
	run(key(tea.KeyEnter), 2)
	run(runeKey('r'), 3)
}
