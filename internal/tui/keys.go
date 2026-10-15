package tui

import tea "github.com/charmbracelet/bubbletea"

// keyAction is the semantic action derived from a bubbletea KeyMsg. Decoding a
// key into one of these keeps the Update switch flat and lets tests drive the
// same logic by constructing a KeyMsg.
type keyAction int

const (
	keyNone keyAction = iota
	keyUp
	keyDown
	keyToggleExpand // left/right/space on a tree row
	keyEnter
	keyEsc
	keyCtrlC
	keyPageUp
	keyPageDown
	keyTab      // toggle pane focus
	keyRunAll   // r
	keyUnknown
)

// decodeKey maps a bubbletea KeyMsg to a keyAction. It uses the key's String()
// rendering so arrow keys, control keys and the 'j'/'k'/'r' runes are handled
// uniformly. Unrecognized keys map to keyUnknown so the update loop can ignore
// them without treating them as errors.
func decodeKey(msg tea.KeyMsg) keyAction {
	switch msg.String() {
	case "up", "k":
		return keyUp
	case "down", "j":
		return keyDown
	case "left", "right":
		return keyToggleExpand
	case " ":
		return keyToggleExpand
	case "enter":
		return keyEnter
	case "esc":
		return keyEsc
	case "ctrl+c":
		return keyCtrlC
	case "pgup":
		return keyPageUp
	case "pgdown":
		return keyPageDown
	case "tab":
		return keyTab
	case "r":
		return keyRunAll
	default:
		return keyUnknown
	}
}