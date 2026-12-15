package ui

import (
	"charm.land/lipgloss/v2"
	"github.com/sokinpui/coder/internal/types"
)

type ConfirmOverlay struct{}

func (c *ConfirmOverlay) IsVisible(main *Model) bool {
	return main.ActiveOverlay == overlayConfirm && main.ConfirmRequest != nil
}

func (c *ConfirmOverlay) View(main *Model) string {
	return renderConfirmModal(main, main.ConfirmRequest, main.renderView())
}

func renderConfirmModal(main *Model, req *types.ToolConfirmRequest, bg string) string {
	if req == nil {
		return bg
	}

	modalWidth := min(110, max(50, main.Width-4))
	contentWidth := max(20, modalWidth-PaletteContainerStyle.GetHorizontalFrameSize())

	header := PaletteHeaderStyle.Render("Tool Execution Approval")
	toolName := ToolCallStyle.Render("⚡ " + req.ToolName)

	renderer := DefaultToolRegistry.Get(req.ToolName)
	details := renderer.RenderConfirmPrompt(req.Arguments, contentWidth)

	actions := lipgloss.JoinHorizontal(
		lipgloss.Top,
		ToolSuccessStyle.Bold(true).Render("[y] Allow"),
		"    ",
		ModelInfoStyle.Bold(true).Render("[a] Always Allow (session)"),
		"    ",
		ToolErrorStyle.Bold(true).Render("[n] Deny"),
	)

	body := lipgloss.JoinVertical(
		lipgloss.Left,
		header,
		toolName,
		"\n",
		details,
		"\n",
		actions,
	)

	content := PaletteContainerStyle.Width(modalWidth).Render(body)
	return OverlayCenter(content, bg)
}
