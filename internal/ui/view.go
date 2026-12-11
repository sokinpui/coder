package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

func (m Model) renderView() string {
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

func (m Model) View() tea.View {
	content := applyCanvasTheme(m.renderView(), m.Width, m.Height, ActiveTheme())
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (m Model) inputView() string {
	return TextAreaContainerStyle.Render(m.Chat.TextArea.View())
}
