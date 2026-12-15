package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sokinpui/coder/internal/engine/commands"
)

type ContextPreviewModel struct {
	Preview       commands.ContextPreview
	RawCommand    string
	ResetInput    bool
	Viewport      ChatViewport
	Selection     TextSelection
	renderedLines []string
	lineMetas     []LineMeta
	modalWidth    int
	lastWidth     int
	lastHeight    int
	needsRender   bool
}

type contextPreviewRect struct {
	modalX int
	modalY int
	modalW int
	modalH int
	vpX    int
	vpY    int
	vpW    int
	vpH    int
}

type ContextPreviewOverlay struct{}

func (o *ContextPreviewOverlay) IsVisible(main *Model) bool {
	return main.ActiveOverlay == overlayContextPreview
}

func (o *ContextPreviewOverlay) View(main *Model) string {
	return renderContextPreviewModal(main, &main.ContextPreview, main.renderView())
}

func (m Model) openContextPreview(preview commands.ContextPreview, rawCmd string, resetInput bool) (Model, tea.Cmd) {
	m.removeOverlayFromStack(overlayContextPreview)
	if m.ActiveOverlay != overlayContextPreview {
		m.pushOverlay(overlayContextPreview)
	}

	m.ContextPreview = ContextPreviewModel{
		Preview:     preview,
		RawCommand:  rawCmd,
		ResetInput:  resetInput,
		Viewport:    NewChatViewport(80, 12),
		needsRender: true,
	}
	m.ContextPreview.ensureRendered(m.Width, m.Height)
	return m, nil
}

func (m Model) confirmContextPreview() (tea.Model, tea.Cmd) {
	rawCmd := m.ContextPreview.RawCommand
	resetInput := m.ContextPreview.ResetInput
	popCmd := m.popOverlay()

	if strings.TrimSpace(rawCmd) != "" {
		_, _ = m.Session.ExecuteCommand(rawCmd)
	}
	if resetInput {
		m.resetInput()
	}

	m.syncViewport(0)
	m.Chat.Viewport.GotoBottom()
	m = m.updateLayout()

	return m, tea.Batch(popCmd, m.updateTokenCountCmd(), m.renderUncachedCmd())
}

func (m Model) cancelContextPreview() (tea.Model, tea.Cmd) {
	action := m.ContextPreview.Preview.Action
	popCmd := m.popOverlay()

	switch action {
	case commands.ContextActionExclude:
		m.StatusBarMessage = "Cancelled excluding files."
	default:
		m.StatusBarMessage = "Cancelled adding files."
	}

	return m, tea.Batch(popCmd, clearStatusBarCmd())
}

func (m Model) handleKeyPressContextPreview(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	switch msg.String() {
	case "enter":
		newModel, cmd := m.confirmContextPreview()
		return newModel, cmd, true
	case "ctrl+c", "q":
		newModel, cmd := m.cancelContextPreview()
		return newModel, cmd, true
	case "esc":
		if m.ContextPreview.Selection.Active {
			m.ContextPreview.Selection = TextSelection{}
			return m, nil, true
		}
		newModel, cmd := m.cancelContextPreview()
		return newModel, cmd, true
	case "up", "k":
		m.ContextPreview.Viewport.LineUp(1)
		return m, nil, true
	case "down", "j":
		m.ContextPreview.Viewport.LineDown(1)
		return m, nil, true
	case "u", "ctrl+u":
		m.ContextPreview.Viewport.HalfPageUp()
		return m, nil, true
	case "d", "ctrl+d":
		m.ContextPreview.Viewport.HalfPageDown()
		return m, nil, true
	case "pgup", "ctrl+b":
		m.ContextPreview.Viewport.PageUp()
		return m, nil, true
	case "pgdown", "ctrl+f", " ":
		m.ContextPreview.Viewport.PageDown()
		return m, nil, true
	case "g", "home":
		m.ContextPreview.Viewport.GotoTop()
		return m, nil, true
	case "G", "end":
		m.ContextPreview.Viewport.GotoBottom()
		return m, nil, true
	}

	return m, nil, true
}

func (m Model) handleContextPreviewMouseMsg(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	mouse := msg.Mouse()
	rect := m.ContextPreview.bounds(m.Width, m.Height)
	m.ContextPreview.ensureRendered(m.Width, m.Height)

	switch mEv := msg.(type) {
	case tea.MouseWheelMsg:
		if mEv.Button == tea.MouseWheelUp {
			return m.handleWheelScroll(-1)
		}
		if mEv.Button == tea.MouseWheelDown {
			return m.handleWheelScroll(1)
		}

	case tea.MouseClickMsg:
		if mouse.Button != tea.MouseLeft {
			return m, nil
		}
		if mouse.X < rect.modalX || mouse.X >= rect.modalX+rect.modalW ||
			mouse.Y < rect.modalY || mouse.Y >= rect.modalY+rect.modalH {
			return m.cancelContextPreview()
		}

		relX := clamp(mouse.X-rect.vpX, 0, max(0, rect.vpW))
		relY := clamp(mouse.Y-rect.vpY, 0, max(0, rect.vpH-1))
		absRow := m.ContextPreview.Viewport.YOffset + relY
		m.ContextPreview.Selection = TextSelection{
			Active:   true,
			Dragging: true,
			Start:    SelectionPoint{Row: absRow, Col: relX},
			End:      SelectionPoint{Row: absRow, Col: relX},
		}
		return m, nil

	case tea.MouseMotionMsg:
		if !m.ContextPreview.Selection.Dragging {
			return m, nil
		}
		if mouse.Y <= rect.vpY {
			m.ContextPreview.Viewport.LineUp(1)
		} else if mouse.Y >= rect.vpY+rect.vpH-1 {
			m.ContextPreview.Viewport.LineDown(1)
		}
		relX := clamp(mouse.X-rect.vpX, 0, max(0, rect.vpW))
		relY := clamp(mouse.Y-rect.vpY, 0, max(0, rect.vpH-1))
		absRow := m.ContextPreview.Viewport.YOffset + relY
		m.ContextPreview.Selection.End = SelectionPoint{Row: absRow, Col: relX}
		return m, nil

	case tea.MouseReleaseMsg:
		if !m.ContextPreview.Selection.Dragging {
			return m, nil
		}
		relX := clamp(mouse.X-rect.vpX, 0, max(0, rect.vpW))
		relY := clamp(mouse.Y-rect.vpY, 0, max(0, rect.vpH-1))
		absRow := m.ContextPreview.Viewport.YOffset + relY
		m.ContextPreview.Selection.End = SelectionPoint{Row: absRow, Col: relX}
		m.ContextPreview.Selection.Dragging = false
		if m.ContextPreview.Selection.IsEmpty() {
			m.ContextPreview.Selection.Active = false
			return m, nil
		}
		text := extractSelectedTextFromLines(m.ContextPreview.renderedLines, m.ContextPreview.Selection, m.ContextPreview.getLineMetaForRow)
		if strings.TrimSpace(text) == "" {
			m.ContextPreview.Selection.Active = false
			return m, nil
		}
		return m.copyTextToClipboard(text)
	}

	return m, nil
}

func (cp *ContextPreviewModel) renderHeader(innerW int) string {
	var title string
	if cp.Preview.Action == commands.ContextActionExclude {
		title = fmt.Sprintf("Exclude from Context (-%d %s)  [Context: %d -> %d]",
			len(cp.Preview.Files),
			pluralizeFile(len(cp.Preview.Files)),
			cp.Preview.CurrentCount,
			cp.Preview.AfterCount,
		)
	} else {
		var parts []string
		if len(cp.Preview.Files) > 0 {
			parts = append(parts, fmt.Sprintf("+%d %s", len(cp.Preview.Files), pluralizeFile(len(cp.Preview.Files))))
		}
		if len(cp.Preview.PDFs) > 0 {
			parts = append(parts, fmt.Sprintf("+%d PDF", len(cp.Preview.PDFs)))
		}
		if len(cp.Preview.Images) > 0 {
			parts = append(parts, fmt.Sprintf("+%d image", len(cp.Preview.Images)))
		}
		summary := strings.Join(parts, ", ")
		if len(cp.Preview.Files) > 0 || cp.Preview.CurrentCount != cp.Preview.AfterCount {
			summary = fmt.Sprintf("%s  [Context: %d -> %d]", summary, cp.Preview.CurrentCount, cp.Preview.AfterCount)
		}
		title = fmt.Sprintf("Add to Context (%s)", summary)
	}

	if innerW > 0 {
		title = ansi.Truncate(title, innerW, "...")
	}
	return PaletteHeaderStyle.Render(title)
}

func (cp *ContextPreviewModel) renderFooter(innerW int) string {
	actionLabel := "[Enter] Confirm add"
	if cp.Preview.Action == commands.ContextActionExclude {
		actionLabel = "[Enter] Confirm exclude"
	}
	footer := lipgloss.JoinHorizontal(
		lipgloss.Top,
		ToolSuccessStyle.Bold(true).Render(actionLabel),
		"    ",
		ToolErrorStyle.Bold(true).Render("[Ctrl+C / Esc] Cancel"),
		"    ",
		ToolMutedStyle.Render("[j/k / C-u/d] Scroll"),
	)
	if innerW > 0 && lipgloss.Width(footer) > innerW {
		footer = ToolMutedStyle.Render(ansi.Truncate(actionLabel+"  |  [Ctrl+C / Esc] Cancel  |  [j/k] Scroll", innerW, "..."))
	}
	return lipgloss.NewStyle().MarginTop(1).Render(footer)
}

func (cp *ContextPreviewModel) bounds(totalWidth, totalHeight int) contextPreviewRect {
	if totalWidth <= 0 || totalHeight <= 0 {
		return contextPreviewRect{}
	}

	modalW := min(totalWidth, max(44, (totalWidth*3)/4))
	innerW := max(20, modalW-PaletteContainerStyle.GetHorizontalFrameSize())
	if cp.needsRender || cp.lastWidth != innerW {
		cp.renderedLines, cp.lineMetas = cp.buildLinesAndMetas(innerW)
		cp.lastWidth = innerW
	}

	headerH := lipgloss.Height(cp.renderHeader(innerW))
	footerH := lipgloss.Height(cp.renderFooter(innerW))
	frameV := PaletteContainerStyle.GetVerticalFrameSize()

	maxModalH := min(totalHeight, max(10, (totalHeight*3)/4))
	maxVpH := max(3, maxModalH-frameV-headerH-footerH)
	vpH := min(maxVpH, max(3, len(cp.renderedLines)))
	modalH := frameV + headerH + vpH + footerH

	modalX := clamp((totalWidth-modalW)/2, 0, max(0, totalWidth-modalW))
	modalY := clamp((totalHeight-modalH)/2, 0, max(0, totalHeight-modalH))

	leftInset := PaletteContainerStyle.GetBorderLeftSize() + PaletteContainerStyle.GetPaddingLeft()
	topInset := PaletteContainerStyle.GetBorderTopSize() + PaletteContainerStyle.GetPaddingTop()

	return contextPreviewRect{
		modalX: modalX,
		modalY: modalY,
		modalW: modalW,
		modalH: modalH,
		vpX:    modalX + leftInset,
		vpY:    modalY + topInset + headerH,
		vpW:    innerW,
		vpH:    vpH,
	}
}

func (cp *ContextPreviewModel) ensureRendered(totalWidth, totalHeight int) contextPreviewRect {
	rect := cp.bounds(totalWidth, totalHeight)
	cp.modalWidth = rect.modalW
	cp.Viewport.Width = rect.vpW
	cp.Viewport.Height = rect.vpH

	widthChanged := cp.lastWidth != rect.vpW
	if cp.needsRender || widthChanged || cp.lastHeight != rect.vpH {
		if cp.needsRender || widthChanged {
			cp.renderedLines, cp.lineMetas = cp.buildLinesAndMetas(rect.vpW)
			cp.Selection = TextSelection{}
		}
		cp.Viewport.SetLines(cp.renderedLines)
		if cp.needsRender {
			cp.Viewport.GotoTop()
		} else {
			cp.Viewport.SetYOffset(cp.Viewport.YOffset)
		}
		cp.lastWidth = rect.vpW
		cp.lastHeight = rect.vpH
		cp.needsRender = false
	}

	return rect
}

func (cp *ContextPreviewModel) buildLinesAndMetas(innerW int) ([]string, []LineMeta) {
	var lines []string
	var metas []LineMeta

	appendStyledEntry := func(prefix string, prefixStyle lipgloss.Style, label string, textStyle lipgloss.Style) {
		prefixW := ansi.StringWidth(prefix)
		availW := max(10, innerW-prefixW)
		wrapped := wrapPlainLines(label, availW)
		for i, part := range wrapped {
			var line string
			if i == 0 {
				line = prefixStyle.Render(prefix) + textStyle.Render(part)
			} else {
				line = strings.Repeat(" ", prefixW) + textStyle.Render(part)
			}
			plain := ansi.Strip(line)
			lines = append(lines, line)
			metas = append(metas, LineMeta{
				ContentColStart: 0,
				ContentColEnd:   ansi.StringWidth(strings.TrimRight(plain, " \r\n")),
				Text:            plain,
				IsContinuation:  i > 0,
			})
		}
	}

	if cp.Preview.Action == commands.ContextActionExclude {
		for _, f := range cp.Preview.Files {
			appendStyledEntry("- ", ToolErrorStyle, f, PaletteItemStyle)
		}
		return lines, metas
	}

	for _, f := range cp.Preview.Files {
		appendStyledEntry("+ ", ToolSuccessStyle, f, PaletteItemStyle)
	}
	for _, p := range cp.Preview.PDFs {
		appendStyledEntry("+ ", ToolSuccessStyle, "PDF: "+p, PaletteItemStyle)
	}
	for _, img := range cp.Preview.Images {
		appendStyledEntry("+ ", ToolSuccessStyle, "Image: "+img, PaletteItemStyle)
	}
	if cp.Preview.AlreadyInContext > 0 {
		msg := fmt.Sprintf("%d matching %s already in context", cp.Preview.AlreadyInContext, pluralizeFile(cp.Preview.AlreadyInContext))
		appendStyledEntry("• ", ToolMutedStyle, msg, ToolMutedStyle)
	}
	for _, inv := range cp.Preview.InvalidPaths {
		appendStyledEntry("! ", ToolErrorStyle, inv+" (not found)", ToolMutedStyle)
	}

	return lines, metas
}

func (cp *ContextPreviewModel) getLineMetaForRow(row int) (LineMeta, bool) {
	if row < 0 || row >= len(cp.lineMetas) {
		return LineMeta{}, false
	}
	return cp.lineMetas[row], true
}

func (cp *ContextPreviewModel) View() string {
	header := cp.renderHeader(cp.Viewport.Width)
	footer := cp.renderFooter(cp.Viewport.Width)

	var vpView string
	if cp.Selection.Active && !cp.Selection.IsEmpty() {
		vpView = renderHighlightedViewport(
			cp.renderedLines,
			cp.Viewport.YOffset,
			cp.Viewport.Height,
			cp.Viewport.Width,
			cp.Selection,
			cp.getLineMetaForRow,
		)
	} else {
		vpView = cp.Viewport.View()
	}

	body := lipgloss.JoinVertical(lipgloss.Left, header, vpView, footer)
	return PaletteContainerStyle.Width(cp.modalWidth).Render(body)
}

func renderContextPreviewModal(main *Model, cp *ContextPreviewModel, bg string) string {
	if cp == nil {
		return bg
	}
	cp.ensureRendered(main.Width, main.Height)
	content := cp.View()
	if content == "" {
		return bg
	}
	return OverlayCenter(content, bg)
}

func pluralizeFile(n int) string {
	if n == 1 {
		return "file"
	}
	return "files"
}
