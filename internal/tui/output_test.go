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

func TestOutputBufferViewWrapsWideLinesToWidth(t *testing.T) {
	b := newOutputBuffer()
	b.Append("abc")
	b.Append("longer-than-width")

	// A following height-2 view shows the last two *rows*, and a line wider than
	// the pane is wrapped into multiple rows instead of truncated: the tail
	// "n-wid" is a full row, and the last wrapped chunk "th" is padded. No row
	// may ever exceed the pane width (that is what previously spilled characters
	// past the half-screen boundary).
	rendered := b.View(5, 2)
	rows := strings.Split(rendered, "\n")
	if len(rows) != 2 {
		t.Fatalf("got %d rows, want 2", len(rows))
	}
	for i, r := range rows {
		if len([]rune(r)) != 5 {
			t.Fatalf("row %d width = %d runes, want 5 (%q)", i, len([]rune(r)), r)
		}
	}
	// Height 5 shows every wrapped row of the two lines: "abc", then the four
	// chunks of "longer-than-width" (17 runes at width 5 -> "longe","r-tha","n-wid","th").
	rendered = b.View(5, 6)
	got := trimRows(rendered)
	want := []string{"abc", "longe", "r-tha", "n-wid", "th"}
	assertStrings(t, got[:5], want)
	// A blank final row is padded, not dropped.
	if got[5] != "" {
		t.Fatalf("row 5 = %q, want blank", got[5])
	}
}

func TestOutputBufferScrollCountsWrappedRows(t *testing.T) {
	// Scrolling is in terminal rows, not raw log lines: a wide line takes
	// several rows, so ScrollUp moves by rows and cannot land mid-line.
	b := newOutputBuffer()
	// 3 raw lines; the middle is wide and wraps to 3 rows at width 5 -> rows
	// are ["a", "01234", "56789", "b"] (4 rows).
	b.Append("a")
	b.Append("0123456789")
	b.Append("b")

	// Following height-2 shows the last 2 rows: "56789","b".
	b.View(5, 2)
	got := trimRows(b.View(5, 2))
	assertStrings(t, got, []string{"56789", "b"})

	// Scroll up fills the window toward the top with wrapped rows.
	b.ScrollUp(2) // scroll = 2 -> first = 4-2-2 = 0 -> rows 0..1
	got = trimRows(b.View(5, 2))
	assertStrings(t, got, []string{"a", "01234"})

	// One more ScrollUp is clamped to the top (no change).
	b.ScrollUp(3)
	got = trimRows(b.View(5, 2))
	assertStrings(t, got, []string{"a", "01234"})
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

func TestOutputBufferViewWrapsAtRuneBoundary(t *testing.T) {
	// A multi-byte line wrapped at a width that is not a byte boundary must not
	// render a replacement character: wrapping works on runes, so each row is a
	// whole number of runes and never splits a multi-byte sequence.
	b := newOutputBuffer()
	b.Append("тест") // 8 bytes: each rune is 2 bytes. 4 runes fit width 5 whole.
	rendered := b.View(5, 1)
	row := strings.Split(rendered, "\n")[0]
	if strings.ContainsRune(row, '�') {
		t.Fatalf("view at width 5 split a rune: %q", row)
	}
	if n := len([]rune(row)); n > 5 {
		t.Fatalf("row width = %d runes, want <= 5", n)
	}
	if !utf8.ValidString(row) {
		t.Fatalf("row is not valid UTF-8: %q", row)
	}

	// A line wider than the pane splits on rune boundaries only: the cut is
	// between runes, so every emitted row stays valid UTF-8 with no replacement
	// characters.
	b = newOutputBuffer()
	b.Append("тест-с-длинным-названием")
	for _, row := range strings.Split(b.View(5, 20), "\n") {
		if strings.ContainsRune(row, '�') {
			t.Fatalf("wrapping split a rune: %q", row)
		}
		if !utf8.ValidString(row) {
			t.Fatalf("wrapped row is not valid UTF-8: %q", row)
		}
		if n := len([]rune(row)); n > 5 {
			t.Fatalf("wrapped row width = %d runes, want <= 5", n)
		}
	}
}
