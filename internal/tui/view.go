package tui

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

// truncateRune shortens s to at most width bytes, backing up to the start of
// the last fully fitting rune so a multi-byte sequence is never split. It
// returns s unchanged when it already fits.
func truncateRune(s string, width int) string {
	if len(s) <= width {
		return s
	}
	cut := width
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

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
	// The right pane takes whatever is left; on a one-column terminal it can
	// be 0, which outputBuffer.View treats as an empty pane. Clamping
	// rightW to a minimum of 1 independently of leftW would make the two
	// panes sum to more than m.width and push the combined row wider.
	rightW := m.width - leftW
	left := m.treePane(leftW, contentHeight)
	right := m.out.View(rightW, contentHeight)
	if m.focus == paneTree {
		right = dim(right)
	} else {
		left = dim(left)
	}

	pane := joinHorizontal(left, right)
	return pane + "\n" + m.statusBar(m.width)
}

// treePane renders the visible tree nodes as rows. Each row is indented by
// depth, prefixed with an expand arrow (for collapsible nodes) and a status
// icon, and the row under the cursor is highlighted. Every row is truncated
// (rune-boundary-safe) to width before rendering so a long package path or
// label never overflows into the output pane. The pane is padded to exactly
// height rows, each width runes wide.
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
		sb.WriteString(padLine(truncateRune(m.treeRow(n), width), width))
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
func (m *Model) statusBar(width int) string {
	if width <= 0 {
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
	return padLine(truncateRune(line, width), width)
}

// padCell returns s right-padded with spaces so its ANSI-visible width is
// exactly w (s unchanged when its visible width is already w or more). It
// under-pads rather than over-pads a line with wide (East Asian) characters,
// whose width StringWidth measures in grapheme clusters rather than display
// cells.
func padCell(s string, w int) string {
	d := w - ansi.StringWidth(s)
	if d <= 0 {
		return s
	}
	return s + strings.Repeat(" ", d)
}