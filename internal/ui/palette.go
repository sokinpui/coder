package ui

import (
	"strings"

	"charm.land/lipgloss/v2"
)

type PaletteOverlay struct{}

func (p *PaletteOverlay) IsVisible(main *Model) bool {
	return main.Chat.ShowPalette
}

func (p *PaletteOverlay) View(main *Model) string {
	return renderPaletteModal(main, main.renderView())
}

func renderPaletteModal(main *Model, bg string) string {
	paletteContent := main.PaletteView()
	if paletteContent == "" {
		return bg
	}

	yOffset := (main.Chat.TextArea.Height() + lipgloss.Height(main.StatusView()) + 1) * -1
	return Composite(paletteContent, bg, PositionLeft, PositionBottom, 0, yOffset)
}

func (m Model) renderPaletteItem(item string, isSelected bool, description string, nameWidth int) string {
	nameStyle := PaletteItemStyle
	if isSelected {
		nameStyle = PaletteSelectedItemStyle
	}

	descStyle := PaletteDescriptionStyle
	if isSelected {
		descStyle = PaletteSelectedItemStyle
	}

	namePart := nameStyle.Render(item)
	// Ensure a fixed gap between name and description
	padding := max(4, nameWidth-lipgloss.Width(namePart)+4)
	return lipgloss.JoinHorizontal(lipgloss.Top, namePart, strings.Repeat(" ", padding), descStyle.Render(description))
}

func (m Model) PaletteView() string {
	if !m.Chat.ShowPalette || (len(m.Chat.PaletteFilteredCommands) == 0 && len(m.Chat.PaletteFilteredArguments) == 0) {
		return ""
	}

	maxItems := max(5, m.Height/4)
	var b strings.Builder
	numCommands := len(m.Chat.PaletteFilteredCommands)
	numArgs := len(m.Chat.PaletteFilteredArguments)
	total := numCommands + numArgs

	start := m.Chat.PaletteOffset
	end := min(start+maxItems, total)

	// Calculate max width for command names for alignment
	maxNameWidth := 0
	for _, cmd := range m.Chat.PaletteFilteredCommands {
		w := lipgloss.Width(cmd)
		if w > maxNameWidth {
			maxNameWidth = w
		}
	}

	renderedCmds := 0
	if start < numCommands {
		if start == 0 {
			b.WriteString(PaletteHeaderStyle.Render("Commands"))
			b.WriteString("\n")
		}

		secEnd := min(end, numCommands)

		for i := start; i < secEnd; i++ {
			item := m.Chat.PaletteFilteredCommands[i]
			desc := m.CommandDescriptions[strings.TrimPrefix(item, "/")]
			b.WriteString(m.renderPaletteItem(item, i == m.Chat.PaletteCursor, desc, maxNameWidth))
			b.WriteString("\n")
			renderedCmds++
		}
	}

	if end > numCommands {
		if start <= numCommands {
			if renderedCmds > 0 {
				b.WriteString("\n")
			}
			if start <= numCommands {
				b.WriteString(PaletteHeaderStyle.Render("Arguments"))
				b.WriteString("\n")
			}
		}

		secStart := max(start, numCommands)

		for i := secStart; i < end; i++ {
			item := m.Chat.PaletteFilteredArguments[i-numCommands]
			if i == m.Chat.PaletteCursor {
				b.WriteString(PaletteSelectedItemStyle.Render(item))
			} else {
				b.WriteString(PaletteItemStyle.Render(item))
			}
			b.WriteString("\n")
		}
	}

	// Trim trailing newline
	content := strings.TrimRight(b.String(), "\n")

	return PaletteContainerStyle.Render(content)
}
