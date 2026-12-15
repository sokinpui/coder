package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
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
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return v, nil
	}

	switch keyMsg.String() {
	case "pgdown", "f", "space":
		v.PageDown()
	case "pgup", "b":
		v.PageUp()
	case "down", "j":
		v.LineDown(1)
	case "up", "k":
		v.LineUp(1)
	case "home":
		v.GotoTop()
	case "end":
		v.GotoBottom()
	case "d":
		v.HalfPageDown()
	case "u":
		v.HalfPageUp()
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
	b.Grow(v.Height * max(1, v.Width))
	for i := range v.Height {
		if i > 0 {
			b.WriteByte('\n')
		}
		r := start + i
		if r < end {
			line := v.lines[r]
			if v.Width > 0 && len(line) > v.Width && ansi.StringWidth(line) > v.Width {
				line = ansi.Truncate(line, v.Width, "")
			}
			b.WriteString(line)
		}
	}
	return b.String()
}

func isViewportScrollDownKey(msg tea.KeyPressMsg) bool {
	switch msg.String() {
	case "pgdown", "down", "end", "j", "d", "f", "space":
		return true
	}
	return false
}
