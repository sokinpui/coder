package ui

import (
	"strings"
)

func (m Model) View() string {
	if m.Quitting {
		return ""
	}

	m.ensureVisibleKittyImages()

	var b strings.Builder
	if m.Chat.Selection.Active && !m.Chat.Selection.IsEmpty() {
		b.WriteString(m.renderSelectionViewportView())
	} else {
		b.WriteString(m.Chat.Viewport.View())
	}
	b.WriteString("\n")
	b.WriteString(m.inputView())
	b.WriteString("\n")
	b.WriteString(m.StatusView())

	return b.String()
}

func (m Model) inputView() string {
	return TextAreaContainerStyle.Render(m.Chat.TextArea.View())
}
