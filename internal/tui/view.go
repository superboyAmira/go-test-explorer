package tui

import (
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"gitlab.wildberries.ru/ext-delivery/extdelivery-quality/go-test-explorer/internal/tree"
)

// View renders the whole UI: the tree on the left, the output buffer on the
// right, and a status line at the bottom.
func (m *Model) View() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}

	if m.height == 1 {
		return m.statusBar(m.width)
	}

	height := m.treePaneHeight()
	// Reserve a divider and a gutter without changing widths on Tab.
	gutter := min(2, max(0, m.width-2))
	leftW := max(1, (m.width-gutter)/2)
	rightW := m.width - leftW - gutter
	left := m.treePane(leftW, height)
	right := m.out.View(rightW, height)
	if m.preparing() && len(m.out.lines) == 0 && rightW > 0 {
		// Draw the placeholder outside the scrollback and keep diagnostics visible.
		label := "Preparing test environment"
		if rightW < len(label)+2 {
			label = "Preparing"
		}
		line := spinnerStyle(m.spinnerChar() + " " + label)
		right = lipgloss.Place(rightW, height, lipgloss.Center, lipgloss.Center,
			ansi.Truncate(line, rightW, ""))
	}
	if m.hasHeaders() {
		packages := quantity(m.tree.Root.PackageCount(), "package")
		logs := quantity(len(m.out.lines), "line")
		if m.out.scroll > 0 {
			logs = "↑ " + quantity(m.out.scroll, "row")
		}
		left = paneHeader("TESTS", packages, leftW, m.focus == paneTree) + "\n" + left
		right = paneHeader("LOGS", logs, rightW, m.focus == paneOutput) + "\n" + right
	}

	divider := dim(fitLine("│", gutter))
	column := strings.Repeat(divider+"\n", m.height-2) + divider
	body := lipgloss.JoinHorizontal(lipgloss.Top, left, column, right)
	return body + "\n" + m.statusBar(m.width)
}

func quantity(n int, unit string) string {
	if n != 1 {
		unit += "s"
	}
	return strconv.Itoa(n) + " " + unit
}

func (m *Model) hasHeaders() bool {
	return m.height >= 3 && m.width >= 20
}

// treePane renders the visible tree nodes as rows. Each row is indented by
// depth, prefixed with an expand arrow (for collapsible nodes) and a status
// icon, and the row under the cursor is highlighted. Every row is truncated
// (rune-boundary-safe) to width before rendering so a long package path or
// label never overflows into the output pane. The pane is padded to exactly
// height rows, each width cells wide.
//
// A display window slides over VisibleNodes: treeScroll rows are hidden above
// the pane top, and when more nodes than height are visible the window clamps
// so the last rows can be reached by scrolling (there is no follow for the
// tree — scroll stays where it is unless the cursor is moved).
func (m *Model) treePane(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	nodes := m.tree.VisibleNodes()

	// Clamp the scroll to the valid range [0, len-height] (0 when everything
	// fits): a long list under a short pane can scroll all the way down.
	maxScroll := len(nodes) - height
	if maxScroll < 0 {
		maxScroll = 0
	}
	if m.treeScroll > maxScroll {
		m.treeScroll = maxScroll
	} else if m.treeScroll < 0 {
		m.treeScroll = 0
	}

	var sb strings.Builder
	if m.discovering && len(nodes) == 0 {
		// Discovery is still in flight and nothing is in the tree yet: show an
		// animated "discovering tests" line instead of an empty pane, so a slow
		// `go test -list` startup is never silent.
		line := spinnerStyle(m.spinnerChar()) + " discovering tests…"
		sb.WriteString(fitLine(line, width))
		for row := 1; row < height; row++ {
			sb.WriteByte('\n')
			sb.WriteString(strings.Repeat(" ", width))
		}
		return sb.String()
	}
	for row := 0; row < height; row++ {
		if row > 0 {
			sb.WriteByte('\n')
		}
		idx := m.treeScroll + row
		if idx >= len(nodes) {
			sb.WriteString(strings.Repeat(" ", width))
			continue
		}
		sb.WriteString(m.treeRow(nodes[idx], width))
	}
	return sb.String()
}

// spinnerChar returns the current spinner frame, cycling through
// spinnerFrames as spinnerFrame advances on each tick. The module is computed,
// not stored, so the animation is driven entirely by the tick counter.
func (m *Model) spinnerChar() string {
	if len(spinnerFrames) == 0 {
		return "⠋"
	}
	return spinnerFrames[m.spinnerFrame%len(spinnerFrames)]
}

// treeRow renders selection as one style. Nested ANSI resets inside a
// highlighted row would clear its background after the arrow or status.
func (m *Model) treeRow(n *tree.Node, width int) string {
	indent := strings.Repeat("  ", m.depth(n))
	arrow := "  "
	if len(n.Children) > 0 {
		arrow = "> "
		if n.Expanded {
			arrow = "v "
		}
	}

	status, label := n.Status, n.Name
	group := n.Kind == tree.KindPackage || n.Kind == tree.KindFolder
	if group {
		status = m.tree.StatusOf(n)
	}
	if n.Kind == tree.KindFolder {
		label += "/  (" + quantity(n.PackageCount(), "package") + ")"
	} else if n.Kind == tree.KindPackage && label == "." {
		label = ". (this package)"
	}
	icon := statusIcon(status)
	marker := "  "
	if n == m.tree.Cursor {
		marker = "› "
		if m.focus == paneTree {
			row := marker + indent + arrow + icon + " " + label
			return selectionStyle.Render(fitLine(row, width))
		}
	}
	if group {
		label = lipgloss.NewStyle().Bold(true).Render(label)
	}
	row := marker + indent + dim(arrow) + statusStyle(status).Render(icon) + " " + label
	return fitLine(row, width)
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

// scrollTree shifts the tree display window by delta visible rows, clamping to
// the valid range (the same clamp treePane applies). It is the mouse-wheel and
// arrow scroll for the tree when that pane is focused.
func (m *Model) scrollTree(delta int) {
	vis := m.tree.VisibleNodes()
	max := len(vis) - m.treePaneHeight()
	if max < 0 {
		max = 0
	}
	m.treeScroll += delta
	if m.treeScroll > max {
		m.treeScroll = max
	} else if m.treeScroll < 0 {
		m.treeScroll = 0
	}
}

// Navigation, wheel scrolling and rendering share the same viewport.
func (m *Model) treePaneHeight() int {
	h := m.height - 1
	if m.hasHeaders() {
		h--
	}
	return max(0, h)
}

// ensureCursorVisible slides the tree display window so the cursor's row is on
// screen after a MoveCursor. It keeps navigation and scroll consistent: arrows
// move the cursor, and if that would take it out of the window the window
// follows. A node not currently visible (cursor index < 0) is treated as the
// closest edge in the cursor's move keeps it reachable — the caller's
// MoveCursor has already clamped the index into VisibleNodes, so the cursor is
// always present here.
func (m *Model) ensureCursorVisible() {
	vis := m.tree.VisibleNodes()
	if len(vis) == 0 {
		return
	}
	idx := -1
	for i, n := range vis {
		if n == m.tree.Cursor {
			idx = i
			break
		}
	}
	if idx < 0 {
		return // cursor is nil/absent; keep the window as it is
	}
	// The window is [cursorLine, cursorLine+win]. If the cursor is above the
	// window top, bring it to the top; if below the bottom, to the bottom (or
	// the last valid scroll).
	win := m.treePaneHeight()
	if win <= 0 {
		return
	}
	if idx < m.treeScroll {
		m.treeScroll = idx
	} else if idx >= m.treeScroll+win {
		m.treeScroll = idx - win + 1
		if m.treeScroll < 0 {
			m.treeScroll = 0
		}
	}
}

// statusBar renders the bottom status line: run state, pass/fail counts from
// the tree, any error, and the keybinding hints. The line is padded (or
// truncated) to width.
func (m *Model) statusBar(width int) string {
	if width <= 0 {
		return ""
	}
	state := lipgloss.NewStyle().Bold(true).Render("IDLE")
	if m.state == stateRunning {
		label := "RUNNING"
		if m.preparing() {
			elapsed := time.Since(m.preparingSince).Truncate(time.Second)
			label = m.spinnerChar() + " PREPARING " + elapsed.String()
		}
		state = statusStyle(tree.StatusRunning).Bold(true).Render(label)
	}

	counts := m.tree.CountByStatus()
	count := func(label string, status tree.Status) string {
		text := label + " " + strconv.Itoa(counts[status])
		if counts[status] == 0 {
			return dim(text)
		}
		return statusStyle(status).Bold(true).Render(text)
	}
	stats := count("passed", tree.StatusPassed) + " · " +
		count("failed", tree.StatusFailed) + " · " + count("skipped", tree.StatusSkipped)

	hint := "tab → logs · ↑↓ move · space expand · enter run · r all · esc cancel · ctrl+c quit"
	if m.focus == paneOutput {
		hint = "tab → tests · ↑↓ scroll · pgup/pgdn page · esc cancel · ctrl+c quit"
	}
	if m.err != nil {
		hint = statusStyle(tree.StatusFailed).Render(m.err.Error())
	} else if len(m.packageFailures) > 0 {
		hint = "see logs"
	}
	if len(m.packageFailures) > 0 {
		stats = statusStyle(tree.StatusFailed).Bold(true).Render(quantity(len(m.packageFailures), "package error")) + " · " + stats
	}
	return fitLine(state+"  "+stats+"   "+hint, width)
}
