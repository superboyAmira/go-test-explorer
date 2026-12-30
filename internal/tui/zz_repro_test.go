package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/runner"
)

func TestReproModelViewFull(t *testing.T) {
	m := New(runner.New(""))
	m.tree.SetPackages(
		[]string{"pkg/a", "pkg/b", "pkg-long-path-to-test"},
		map[string][]string{"pkg/a": {"test1", "test2"}, "pkg/b": {"testA"}, "pkg-long-path-to-test": {"TestVeryLongSub"}},
	)
	if len(m.tree.Root.Children) > 0 {
		m.tree.Cursor = m.tree.Root.Children[0]
	}
	long := `2025-01-01 12:00:00.0000   INFO    example/tasks/worker.go:812    Job finished successfully       {"func": "func1"}`
	m.out.Append(long)
	m.out.Append("--- PASS: TestService_ProcessInventoryUpdates_ConflictingUpdatesLastRecordWins (0.00s)")

	for _, totalW := range []int{120, 160, 200} {
		for _, focus := range []pane{paneTree, paneOutput} {
			m.width, m.height = totalW, 20
			m.focus = focus
			view := m.View()
			bad := 0
			for i, r := range strings.Split(view, "\n") {
				if w := lipgloss.Width(r); w > totalW {
					bad++
					if bad <= 2 {
						t.Logf("W=%d focus=%v row%d cells=%d>%d %q", totalW, focus, i, w, totalW, r)
					}
				}
			}
			if bad > 0 {
				t.Errorf("W=%d focus=%v: %d rows exceed width", totalW, focus, bad)
			} else {
				t.Logf("W=%d focus=%v OK", totalW, focus)
			}
		}
	}
}
