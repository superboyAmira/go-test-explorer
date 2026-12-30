package tui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

// outputBuffer is the unbounded scrollback of the active/last test run with a
// windowed view: the right pane always renders the visible window (there are
// no per-node buffers in the MVP). It is appended to on every EventOutput and
// cleared when a new run starts.
//
// It implements a follow-mode auto-scrolling window: by default new lines push
// the view to the bottom; PageUp/PageDown steal the scroll and freeze it; the
// view resumes following as soon as it scrolls back to the bottom.
type outputBuffer struct {
	lines []string

	// follow is true when the window is pinned to the bottom (auto-scroll).
	follow bool
	// scroll is the number of rows the window is scrolled up from the bottom
	// while not following. 0 is the bottom (and the only valid value when
	// follow is true). Rows here are terminal rows (after wrapping), never raw
	// log lines: the window math in View counts rows so a wide log line that
	// wraps onto several screen rows takes up those rows instead of overflowing
	// the pane or misaligning on scroll.
	scroll int
	// height is the last window height the buffer was rendered at; it feeds
	// pageSize (PageUp/PageDown) and the window math in View.
	height int

	// Only the first wrapCount lines have been wrapped at wrapW.
	wrapW     int
	wrapCount int
	wrapRows  []string
}

// newOutputBuffer returns an empty buffer starting in follow mode.
func newOutputBuffer() *outputBuffer {
	return &outputBuffer{follow: true}
}

// Append normalizes test output before measuring it. Lip Gloss expands tabs
// during rendering, which would otherwise overflow an already wrapped pane.
// Keep terminal controls from moving the cursor or clearing other rows.
func (b *outputBuffer) Append(line string) {
	line = strings.ReplaceAll(ansi.Strip(line), "\t", "    ")
	line = strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, line)
	b.lines = append(b.lines, line)
}

// Reset invalidates the wrapped rows even if the next run has the same size.
func (b *outputBuffer) Reset() {
	b.lines = b.lines[:0]
	b.wrapRows = nil
	b.wrapCount = 0
	b.follow = true
	b.scroll = 0
}

// ScrollUp scrolls the window up by n lines and leaves follow mode. It is the
// per-line analog of PageUp, driven by the mouse wheel / arrow keys in the
// output pane.
func (b *outputBuffer) ScrollUp(n int) {
	if n <= 0 {
		return
	}
	b.scroll += n
	b.follow = false
}

// ScrollDown scrolls the window down by n lines. Reaching the bottom resumes
// follow mode, matching PageDown.
func (b *outputBuffer) ScrollDown(n int) {
	if n <= 0 {
		return
	}
	b.scroll -= n
	if b.scroll <= 0 {
		b.scroll = 0
		b.follow = true
	}
}

// PageUp scrolls the window up by one page (with one line of overlap) and
// leaves follow mode.
func (b *outputBuffer) PageUp() {
	b.ScrollUp(b.pageSize())
}

// PageDown scrolls the window down by one page (with one line of overlap). If
// the scroll reaches the bottom, the buffer resumes follow mode.
func (b *outputBuffer) PageDown() {
	page := b.pageSize()
	b.scroll -= page
	if b.scroll <= 0 {
		b.scroll = 0
		b.follow = true
	}
}

// pageSize is the number of lines scrolled per page key, leaving one line of
// overlap so context is not lost.
func (b *outputBuffer) pageSize() int {
	if b.height > 1 {
		return b.height - 1
	}
	return 1
}

// Reflow the history on resize. During a run, wrap only newly appended
// lines and reuse the same terminal rows while scrolling either pane.
func (b *outputBuffer) wrappedRows(width int) []string {
	if b.wrapW != width {
		b.wrapW = width
		b.wrapCount = 0
		b.wrapRows = nil
	}
	for _, line := range b.lines[b.wrapCount:] {
		b.wrapRows = append(b.wrapRows, logRows(line, width)...)
	}
	b.wrapCount = len(b.lines)
	return b.wrapRows
}

// View renders the visible window of the buffer, one padded row per screen row
// of the given size. Raw log lines are wrapped to width first (wrappedRows), so
// the window is a slice of the wrapped rows and a wide line fills several rows
// rather than truncating. Lines are left-aligned and padded; when there are
// fewer rows than height, the remaining rows are blank. width/height of 0 or
// less yield an empty rendering.
//
// The window width and height are recorded so Append can keep a following
// window pinned without an explicit size.
func (b *outputBuffer) View(width, height int) string {
	b.height = height
	if width <= 0 || height <= 0 {
		return ""
	}

	rows := b.wrappedRows(width)
	maxScroll := len(rows) - height
	if maxScroll < 0 {
		maxScroll = 0
	}
	// A window-shrink clamp brings the scroll to the bottom; that is the
	// bottom, so follow mode resumes (the only other way into follow is
	// PageDown, which sets it explicitly).
	if b.scroll > maxScroll {
		b.scroll = maxScroll
		if b.scroll == 0 {
			b.follow = true
		}
	}

	first := len(rows) - height - b.scroll
	if first < 0 {
		first = 0
	}

	var sb strings.Builder
	for row := 0; row < height; row++ {
		if row > 0 {
			sb.WriteByte('\n')
		}
		if first+row >= len(rows) {
			sb.WriteString(strings.Repeat(" ", width))
			continue
		}
		sb.WriteString(fitLine(rows[first+row], width))
	}
	return sb.String()
}
