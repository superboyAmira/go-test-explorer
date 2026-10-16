package tui

import (
	"strings"
	"unicode/utf8"
)

// outputBuffer is the single global buffer of the active/last test run. The
// right pane always renders it (there are no per-node buffers in the MVP). It
// is appended to on every EventOutput and cleared when a new run starts.
//
// It implements a follow-mode auto-scrolling window: by default new lines push
// the view to the bottom; PageUp/PageDown steal the scroll and freeze it; the
// view resumes following as soon as it scrolls back to the bottom.
type outputBuffer struct {
	lines []string

	// follow is true when the window is pinned to the bottom (auto-scroll).
	follow bool
	// scroll is the number of lines the window is scrolled up from the bottom
	// while not following. 0 is the bottom (and the only valid value when
	// follow is true).
	scroll int
	// height is the last window height the buffer was rendered at; it feeds
	// pageSize (PageUp/PageDown) and the window math in View.
	height int
}

// newOutputBuffer returns an empty buffer starting in follow mode.
func newOutputBuffer() *outputBuffer {
	return &outputBuffer{follow: true}
}

// Append adds one line to the buffer. While following, the window stays pinned
// to the bottom; otherwise the scrollback is preserved.
func (b *outputBuffer) Append(line string) {
	b.lines = append(b.lines, line)
	if b.follow {
		b.scroll = 0
	}
}

// Reset clears the buffer for a new run and returns to follow mode.
func (b *outputBuffer) Reset() {
	b.lines = b.lines[:0]
	b.follow = true
	b.scroll = 0
}

// Lines returns a copy of the buffered lines, for tests and status inspection.
func (b *outputBuffer) Lines() []string {
	out := make([]string, len(b.lines))
	copy(out, b.lines)
	return out
}

// Follow reports whether the buffer is currently pinned to the bottom.
func (b *outputBuffer) Follow() bool { return b.follow }

// PageUp scrolls the window up by one page (with one line of overlap) and
// leaves follow mode.
func (b *outputBuffer) PageUp() {
	page := b.pageSize()
	b.scroll += page
	b.follow = false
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

// View renders the visible window of the buffer, one padded line per row of
// the given size. Lines are left-aligned and padded to width; when there are
// fewer lines than height, the remaining rows are blank. width/height of 0 or
// less yield an empty rendering.
//
// The window width and height are recorded so Append can keep a following
// window pinned without an explicit size.
func (b *outputBuffer) View(width, height int) string {
	b.height = height
	if width <= 0 || height <= 0 {
		return ""
	}

	maxScroll := len(b.lines) - height
	if maxScroll < 0 {
		maxScroll = 0
	}
	if b.scroll > maxScroll {
		b.scroll = maxScroll
		if b.scroll == 0 {
			b.follow = true
		}
	}

	first := len(b.lines) - height - b.scroll
	if first < 0 {
		first = 0
	}
	last := first + height
	if last > len(b.lines) {
		last = len(b.lines)
	}

	var sb strings.Builder
	pad := strings.Repeat(" ", width)
	for row := 0; row < height; row++ {
		if row > 0 {
			sb.WriteByte('\n')
		}
		if first+row >= len(b.lines) {
			sb.WriteString(pad)
			continue
		}
		line := b.lines[first+row]
		if len(line) < width {
			line += pad[:width-len(line)]
		} else if len(line) > width {
			// Never split a multi-byte rune at the truncation point: back up
			// to the start of the last fully fitting rune. Use a local cut so
			// the shared width (used for padLine padding of later rows) is
			// untouched.
			cut := width
			for cut > 0 && !utf8.RuneStart(line[cut]) {
				cut--
			}
			line = line[:cut]
		}
		sb.WriteString(line)
	}
	return sb.String()
}