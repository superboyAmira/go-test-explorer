package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

// View renders the whole UI: the tree on the left, the output buffer on the
// right, and a status line at the bottom.
func (m *Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}

	contentHeight := m.height
	if contentHeight > 1 {
		contentHeight-- // reserve one row for the status bar
	}

	leftW := m.width / 2
	if leftW < 1 {
		leftW = 1
	}
	rightW := m.width - leftW
	if rightW < 1 {
		rightW = 1
	}

	left := m.treePane(leftW, contentHeight)
	right := m.out.View(rightW, contentHeight)
	if m.focus == paneTree {
		right = dim(right)
	} else {
		left = dim(left)
	}

	pane := joinHorizontal(left, right)
	return pane + "\n" + m.statusBar(m.width, 1)
}

// treePane renders the visible tree nodes as rows. Each row is indented by
// depth, prefixed with an expand arrow (for collapsible nodes) and a status
// icon, and the row under the cursor is highlighted. The pane is padded to
// exactly height rows, each width runes wide.
func (m *Model) treePane(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	nodes := m.tree.VisibleNodes()
	var sb strings.Builder
	for row, n := range nodes {
		if row >= height {
			break
		}
		if row > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(padLine(m.treeRow(n), width))
	}
	// Fill any remaining rows with blank padded lines.
	for row := len(nodes); row < height; row++ {
		sb.WriteByte('\n')
		sb.WriteString(strings.Repeat(" ", width))
	}
	return sb.String()
}

// treeRow renders a single node row with indentation, arrow, icon and name.
func (m *Model) treeRow(n *tree.Node) string {
	depth := m.depth(n)
	indent := strings.Repeat("  ", depth)

	var arrow string
	if len(n.Children) > 0 {
		if n.Expanded {
			arrow = arrowStyle("v ")
		} else {
			arrow = arrowStyle("> ")
		}
	} else {
		arrow = "  "
	}

	status := n.Status
	if n.Kind == tree.KindPackage {
		status = m.tree.StatusOf(n)
	}
	icon := statusStyle(status).Render(statusIcon(status))

	label := n.Name
	if n.Kind == tree.KindPackage {
		label = n.PkgPath
	}

	row := indent + arrow + icon + " " + label
	if n == m.tree.Cursor {
		return selectedStyle(lipgloss.NewStyle()).Render(row)
	}
	return row
}

// depth returns the node's depth below the tree root (0 for a package node).
func (m *Model) depth(n *tree.Node) int {
	d := -1
	for cur := n; cur != nil && cur != m.tree.Root; cur = cur.Parent {
		d++
	}
	if d < 0 {
		d = 0
	}
	return d
}

// statusBar renders the bottom status line: run state, pass/fail counts from
// the tree, any error, and the keybinding hints. The line is padded (or
// truncated) to width.
func (m *Model) statusBar(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	var left string
	switch m.state {
	case stateRunning:
		left = "RUNNING"
	case stateIdle:
		left = "IDLE"
	}

	counts := m.tree.CountByStatus()
	stats := "passed " + strconv.Itoa(counts[tree.StatusPassed]) +
		" · failed " + strconv.Itoa(counts[tree.StatusFailed]) +
		" · skipped " + strconv.Itoa(counts[tree.StatusSkipped])

	var right string
	if m.err != nil {
		right = m.err.Error()
	} else {
		right = "↑↓ move · ←/→/space expand · enter run · tab focus · r all · esc cancels · ctrl+c cancel/quit"
	}

	line := ""
	if left != "" {
		line = left + "  "
	}
	line += stats
	if line != "" {
		line += "   " + dim(right)
	}
	return padLine(line, width)
}