package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

type ChatViewport struct {
	Width   int
	Height  int
	YOffset int
	lines   []string
}

func NewChatViewport(width, height int) ChatViewport {
	return ChatViewport{
		Width:  width,
		Height: height,
	}
}

func (v *ChatViewport) SetLines(lines []string) {
	v.lines = lines
	if v.YOffset < 0 {
		v.YOffset = 0
	}
}

func (v ChatViewport) maxYOffset() int {
	return max(0, len(v.lines)-v.Height)
}

func (v *ChatViewport) SetYOffset(n int) {
	v.YOffset = clamp(n, 0, v.maxYOffset())
}

func (v ChatViewport) AtBottom() bool {
	return v.YOffset >= v.maxYOffset()
}

func (v ChatViewport) PastBottom() bool {
	return v.YOffset > v.maxYOffset()
}

func (v *ChatViewport) GotoTop() []string {
	v.SetYOffset(0)
	return nil
}

func (v *ChatViewport) GotoBottom() []string {
	v.SetYOffset(v.maxYOffset())
	return nil
}

func (v *ChatViewport) LineUp(n int) []string {
	if n > 0 {
		v.SetYOffset(v.YOffset - n)
	}
	return nil
}

func (v *ChatViewport) LineDown(n int) []string {
	if n > 0 {
		v.SetYOffset(v.YOffset + n)
	}
	return nil
}

func (v *ChatViewport) HalfPageUp() []string {
	return v.LineUp(max(1, v.Height/2))
}

func (v *ChatViewport) HalfPageDown() []string {
	return v.LineDown(max(1, v.Height/2))
}

func (v *ChatViewport) PageUp() []string {
	return v.LineUp(max(1, v.Height))
}

func (v *ChatViewport) PageDown() []string {
	return v.LineDown(max(1, v.Height))
}

func (v ChatViewport) Update(msg tea.Msg) (ChatViewport, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyMsg)
	if !ok {
		return v, nil
	}

	switch keyMsg.Type {
	case tea.KeyPgDown:
		v.PageDown()
	case tea.KeyPgUp:
		v.PageUp()
	case tea.KeyDown:
		v.LineDown(1)
	case tea.KeyUp:
		v.LineUp(1)
	case tea.KeyHome:
		v.GotoTop()
	case tea.KeyEnd:
		v.GotoBottom()
	case tea.KeyRunes:
		switch string(keyMsg.Runes) {
		case "j":
			v.LineDown(1)
		case "k":
			v.LineUp(1)
		case "d":
			v.HalfPageDown()
		case "u":
			v.HalfPageUp()
		case "f", " ":
			v.PageDown()
		case "b":
			v.PageUp()
		}
	}

	return v, nil
}

func (v ChatViewport) View() string {
	if v.Height <= 0 {
		return ""
	}

	total := len(v.lines)
	start := clamp(v.YOffset, 0, total)
	end := min(total, start+v.Height)

	var b strings.Builder
	for i := range v.Height {
		if i > 0 {
			b.WriteByte('\n')
		}
		r := start + i
		if r < end {
			b.WriteString(strings.TrimRight(v.lines[r], "\r"))
		}
	}
	return b.String()
}

func isViewportScrollDownKey(msg tea.KeyMsg) bool {
	switch msg.Type {
	case tea.KeyPgDown, tea.KeyDown, tea.KeyEnd:
		return true
	case tea.KeyRunes:
		switch string(msg.Runes) {
		case "j", "d", "f", " ":
			return true
		}
	}
	return false
}
