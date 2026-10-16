package tui

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// trimRows splits a rendered pane into rows and trims trailing padding so tests
// compare window content rather than the exact padding width.
func trimRows(rendered string) []string {
	lines := strings.Split(rendered, "\n")
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimRight(l, " ")
	}
	return out
}

func TestOutputBufferAppendKeepsFollowing(t *testing.T) {
	b := newOutputBuffer()
	b.Append("L0")
	b.Append("L1")
	b.Append("L2")
	b.Append("L3")

	// Render at a height of 2; a following buffer shows the last two lines.
	got := trimRows(b.View(20, 2))
	want := []string{"L2", "L3"}
	assertStrings(t, got, want)

	// A new append in follow mode still shows the newest two lines.
	b.Append("L4")
	got = trimRows(b.View(20, 2))
	want = []string{"L3", "L4"}
	assertStrings(t, got, want)
}

func TestOutputBufferFollowEmptyPadsBlank(t *testing.T) {
	b := newOutputBuffer()
	got := trimRows(b.View(4, 2))
	if len(got) != 2 {
		t.Fatalf("empty buffer rendered %d rows, want 2", len(got))
	}
	if got[0] != "" || got[1] != "" {
		t.Fatalf("empty buffer rows = %q, want two blank", got)
	}
	if !b.follow {
		t.Fatal("empty buffer should still be in follow mode")
	}
}

func TestOutputBufferPageUpFreezesFollow(t *testing.T) {
	b := newOutputBuffer()
	for i := 0; i < 10; i++ {
		b.Append("L" + strconv.Itoa(i))
	}
	b.View(20, 4) // record window height 4; pageSize = 3

	b.PageUp()
	if b.follow {
		t.Fatal("follow must be false after PageUp")
	}
	// Scroll 3 up from the bottom: first visible line = 10-4-3 = 3 -> L3..L6.
	got := trimRows(b.View(20, 4))
	want := []string{"L3", "L4", "L5", "L6"}
	assertStrings(t, got, want)

	// A new append while scrolled does not yank the window back to the bottom:
	// the buffer stays the same number of lines above the bottom (scrollback),
	// so the window slides down by one as L10 pushes the content up.
	b.Append("L10")
	got = trimRows(b.View(20, 4))
	assertStrings(t, got, []string{"L4", "L5", "L6", "L7"})
}

func TestOutputBufferPageDownResumesFollowAtBottom(t *testing.T) {
	b := newOutputBuffer()
	for i := 0; i < 10; i++ {
		b.Append("L" + strconv.Itoa(i))
	}
	b.View(20, 4)

	b.PageUp() // scroll=3, follow=false
	b.PageDown()

	if !b.follow {
		t.Fatal("follow must be true after scrolling back to the bottom")
	}
	got := trimRows(b.View(20, 4))
	assertStrings(t, got, []string{"L6", "L7", "L8", "L9"})
}

func TestOutputBufferScrollUpLeavesFollow(t *testing.T) {
	b := newOutputBuffer()
	for i := 0; i < 10; i++ {
		b.Append("L" + strconv.Itoa(i))
	}
	b.View(20, 4) // record window height 4

	b.ScrollUp(2)
	if b.follow {
		t.Fatal("follow must be false after ScrollUp")
	}
	// Scroll 2 up from the bottom: first visible = 10-4-2 = 4 -> L4..L7.
	got := trimRows(b.View(20, 4))
	assertStrings(t, got, []string{"L4", "L5", "L6", "L7"})
}

func TestOutputBufferScrollDownResumesFollowAtBottom(t *testing.T) {
	b := newOutputBuffer()
	for i := 0; i < 10; i++ {
		b.Append("L" + strconv.Itoa(i))
	}
	b.View(20, 4)

	b.ScrollUp(5) // scroll=5, follow=false
	b.ScrollDown(4)
	if b.follow {
		t.Fatal("follow must still be false mid-way back to the bottom")
	}
	got := trimRows(b.View(20, 4))
	assertStrings(t, got, []string{"L5", "L6", "L7", "L8"})

	// One more line down reaches the bottom and resumes follow.
	b.ScrollDown(1)
	if !b.follow {
		t.Fatal("follow must be true when ScrollDown reaches the bottom")
	}
	got = trimRows(b.View(20, 4))
	assertStrings(t, got, []string{"L6", "L7", "L8", "L9"})
}

func TestOutputBufferScrollDownOnEmptyIsNoop(t *testing.T) {
	b := newOutputBuffer()
	b.View(20, 2)
	b.ScrollDown(1) // already at the bottom, follow stays
	if !b.follow {
		t.Fatal("ScrollDown on a following buffer must not leave follow mode")
	}
	if b.scroll != 0 {
		t.Fatalf("scroll = %d, want 0", b.scroll)
	}
}

func TestOutputBufferScrollNonPositiveIsNoop(t *testing.T) {
	b := newOutputBuffer()
	for i := 0; i < 10; i++ {
		b.Append("L" + strconv.Itoa(i))
	}
	b.View(20, 4)
	b.follow = false // manually scrolled state
	b.ScrollUp(0)
	b.ScrollDown(0)
	b.ScrollUp(-3)
	b.ScrollDown(-3)
	if b.follow || b.scroll != 0 {
		t.Fatalf("non-positive scrolls must be no-ops: follow=%v scroll=%d", b.follow, b.scroll)
	}
}

func TestOutputBufferPageUpClampsToTop(t *testing.T) {
	b := newOutputBuffer()
	for i := 0; i < 5; i++ {
		b.Append("L" + strconv.Itoa(i))
	}
	b.View(20, 2) // pageSize = 1

	// Many PageUp presses cannot scroll above the first line.
	for i := 0; i < 10; i++ {
		b.PageUp()
	}
	got := trimRows(b.View(20, 2))
	assertStrings(t, got, []string{"L0", "L1"})
}

func TestOutputBufferResetClearsAndReturnsToFollow(t *testing.T) {
	b := newOutputBuffer()
	for i := 0; i < 10; i++ {
		b.Append("L" + strconv.Itoa(i))
	}
	b.View(20, 4)
	b.PageUp()

	b.Reset()
	if !b.follow {
		t.Fatal("Reset must return to follow mode")
	}
	if len(b.lines) != 0 {
		t.Fatalf("Reset left %d lines, want 0", len(b.lines))
	}
	got := trimRows(b.View(20, 2))
	if len(got) != 2 || got[0] != "" || got[1] != "" {
		t.Fatalf("after Reset rows = %q, want two blank", got)
	}
}

func TestOutputBufferViewPadsAndTruncatesToWidth(t *testing.T) {
	b := newOutputBuffer()
	b.Append("abc")
	b.Append("longer-than-width")

	// Height 2 shows both lines; each line is exactly 5 runes wide.
	rendered := b.View(5, 2)
	rows := strings.Split(rendered, "\n")
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	if len(rows[0]) != 5 {
		t.Fatalf("row 0 width = %d, want 5", len(rows[0]))
	}
	if len(rows[1]) != 5 {
		t.Fatalf("row 1 width = %d, want 5", len(rows[1]))
	}
	if rows[0] != "abc  " {
		t.Fatalf("row 0 = %q, want %q", rows[0], "abc  ")
	}
	if rows[1] != "longe" {
		t.Fatalf("row 1 = %q, want %q", rows[1], "longe")
	}
}

func TestOutputBufferZeroSize(t *testing.T) {
	b := newOutputBuffer()
	b.Append("x")
	if got := b.View(0, 5); got != "" {
		t.Fatalf("View(0,h) = %q, want empty", got)
	}
	if got := b.View(5, 0); got != "" {
		t.Fatalf("View(w,0) = %q, want empty", got)
	}
}

func assertStrings(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("row count = %d, want %d\n got %q\nwant %q", len(got), len(want), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d = %q, want %q\n got %q\nwant %q", i, got[i], want[i], got, want)
		}
	}
}
func TestOutputBufferPageUpEdges(t *testing.T) {
	// PageUp on an empty buffer: scroll stays clamped to 0, rendering two
	// blank rows, and the buffer is usable afterwards.
	b := newOutputBuffer()
	b.View(10, 2)
	b.PageUp()
	got := trimRows(b.View(10, 2))
	if len(got) != 2 || got[0] != "" || got[1] != "" {
		t.Fatalf("empty buffer after PageUp rows = %q, want two blank", got)
	}

	// A window resize between Appends changes the follow window.
	b.Append("only")
	got = trimRows(b.View(10, 3)) // height 3 > 1 line: window shows the one line
	if len(got) != 3 || got[0] != "only" {
		t.Fatalf("height-3 view = %q, want only plus two blanks", got)
	}
	b.Append("second")
	got = trimRows(b.View(10, 2)) // smaller window, still following
	assertStrings(t, got, []string{"only", "second"})
}

func TestOutputBufferViewTruncationAtRuneBoundary(t *testing.T) {
	// A multi-byte line truncated mid-rune must not render a replacement
	// character: the cut backs up to the last full rune.
	b := newOutputBuffer()
	b.Append("тест")         // 8 bytes: each rune is 2 bytes
	rendered := b.View(5, 1) // 5 is not a rune boundary
	row := strings.Split(rendered, "\n")[0]
	if strings.ContainsRune(row, '�') {
		t.Fatalf("view at width 5 split a rune: %q", row)
	}
	if len(row) > 5 {
		t.Fatalf("row width = %d, want <= 5", len(row))
	}
	// The visible prefix must be valid UTF-8.
	if !utf8.ValidString(row) {
		t.Fatalf("row is not valid UTF-8: %q", row)
	}
}
