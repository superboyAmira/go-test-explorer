package tui

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"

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
		sb.WriteString(padLine(truncateRune(line, width), width))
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
		sb.WriteString(padLine(truncateRune(m.treeRow(nodes[idx]), width), width))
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
		label = shortPkgPath(m.module, n.PkgPath)
	}

	row := indent + arrow + icon + " " + label
	if n == m.tree.Cursor {
		return selectedStyle(lipgloss.NewStyle()).Render(row)
	}
	return row
}

// shortPkgPath shortens a package import path for display by stripping the
// module prefix, so the sidebar shows the module-relative path (e.g.
// "internal/tui") instead of the full "gitlab.wildberries.ru/.../internal/tui"
// — "начиная от имя проекта и выше". When the module is unknown (empty) or the
// package does not live under it, the full path is returned unchanged.
func shortPkgPath(module, pkg string) string {
	if module == "" || pkg == module {
		return pkg
	}
	prefix := module + "/"
	if strings.HasPrefix(pkg, prefix) {
		return strings.TrimPrefix(pkg, prefix)
	}
	return pkg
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

// treePaneHeight returns the height the tree pane renders at (the content
// height: the window excludes the status bar row). It feeds scrollTree's clamp
// so scroll and render agree on the window size.
func (m *Model) treePaneHeight() int {
	h := m.height
	if h > 1 {
		h--
	}
	return h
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
