package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sokinpui/coder/internal/engine/commands"
)

type contextPreviewItemKind int

const (
	previewItemFile contextPreviewItemKind = iota
	previewItemPDF
	previewItemImage
)

type contextPreviewItem struct {
	kind     contextPreviewItemKind
	path     string
	label    string
	selected bool
}

type contextPreviewRowSpan struct {
	start int
	end   int
}

type ContextPreviewModel struct {
	Preview       commands.ContextPreview
	RawCommand    string
	ResetInput    bool
	Items         []contextPreviewItem
	Cursor        int
	Viewport      ChatViewport
	Selection     TextSelection
	renderedLines []string
	lineMetas     []LineMeta
	itemSpans     []contextPreviewRowSpan
	rowToItem     []int
	modalWidth    int
	layoutWidth   int
	lastWidth     int
	lastHeight    int
	needsRender   bool
	viewportDirty bool
	scrollToTop   bool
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

func buildContextPreviewItems(preview commands.ContextPreview) []contextPreviewItem {
	var items []contextPreviewItem
	for _, f := range preview.Files {
		items = append(items, contextPreviewItem{
			kind:     previewItemFile,
			path:     f,
			label:    f,
			selected: true,
		})
	}
	if preview.Action == commands.ContextActionExclude {
		return items
	}
	for _, p := range preview.PDFs {
		items = append(items, contextPreviewItem{
			kind:     previewItemPDF,
			path:     p,
			label:    "PDF: " + p,
			selected: true,
		})
	}
	for _, img := range preview.Images {
		items = append(items, contextPreviewItem{
			kind:     previewItemImage,
			path:     img,
			label:    "Image: " + img,
			selected: true,
		})
	}
	return items
}

func (m Model) openContextPreview(preview commands.ContextPreview, rawCmd string, resetInput bool) (Model, tea.Cmd) {
	m.removeOverlayFromStack(overlayContextPreview)
	if m.ActiveOverlay != overlayContextPreview {
		m.pushOverlay(overlayContextPreview)
	}

	m.ContextPreview = ContextPreviewModel{
		Preview:       preview,
		RawCommand:    rawCmd,
		ResetInput:    resetInput,
		Items:         buildContextPreviewItems(preview),
		Viewport:      NewChatViewport(80, 12),
		needsRender:   true,
		viewportDirty: true,
		scrollToTop:   true,
	}
	m.ContextPreview.ensureRendered(m.Width, m.Height)
	return m, nil
}

func (m Model) confirmContextPreview() (tea.Model, tea.Cmd) {
	selectedPaths, allSelected := m.ContextPreview.selectedPaths()
	if len(selectedPaths) == 0 {
		action := m.ContextPreview.Preview.Action
		popCmd := m.popOverlay()
		if action == commands.ContextActionExclude {
			m.StatusBarMessage = "No files selected to exclude."
		} else {
			m.StatusBarMessage = "No files selected to add."
		}
		return m, tea.Batch(popCmd, clearStatusBarCmd())
	}

	rawCmd := m.ContextPreview.RawCommand
	resetInput := m.ContextPreview.ResetInput
	action := m.ContextPreview.Preview.Action
	popCmd := m.popOverlay()

	cmdToRun := rawCmd
	if !allSelected || strings.TrimSpace(cmdToRun) == "" {
		cmdToRun = buildContextCommand(action, rawCmd, selectedPaths)
	}
	if strings.TrimSpace(cmdToRun) != "" {
		_, _ = m.Session.ExecuteCommand(cmdToRun)
	}
	if resetInput {
		m.resetInput()
	}

	m.syncViewport(0)
	m.Chat.Viewport.GotoBottom()
	m = m.updateLayout()

	return m, tea.Batch(popCmd, m.updateTokenCountCmd(), m.renderUncachedCmd())
}

func buildContextCommand(action, rawCmd string, paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	prefix := "/file"
	switch {
	case action == commands.ContextActionExclude:
		prefix = "/exclude"
	case strings.HasPrefix(rawCmd, "/@"):
		prefix = "/@"
	case strings.HasPrefix(rawCmd, "@"):
		prefix = "@"
	}
	return prefix + " " + commands.FormatArgs(paths)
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
	case " ", "space", "x":
		m.ContextPreview.toggleAtCursor(0)
		m.ContextPreview.ensureRendered(m.Width, m.Height)
		m.ContextPreview.ensureCursorVisible()
		return m, nil, true
	case "tab":
		m.ContextPreview.toggleAtCursor(1)
		m.ContextPreview.ensureRendered(m.Width, m.Height)
		m.ContextPreview.ensureCursorVisible()
		return m, nil, true
	case "shift+tab":
		m.ContextPreview.toggleAtCursor(-1)
		m.ContextPreview.ensureRendered(m.Width, m.Height)
		m.ContextPreview.ensureCursorVisible()
		return m, nil, true
	case "a":
		m.ContextPreview.toggleAll()
		m.ContextPreview.ensureRendered(m.Width, m.Height)
		return m, nil, true
	case "up", "k", "ctrl+p":
		m.ContextPreview.moveCursor(-1)
		m.ContextPreview.ensureRendered(m.Width, m.Height)
		m.ContextPreview.ensureCursorVisible()
		return m, nil, true
	case "down", "j", "ctrl+n":
		m.ContextPreview.moveCursor(1)
		m.ContextPreview.ensureRendered(m.Width, m.Height)
		m.ContextPreview.ensureCursorVisible()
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
	case "pgdown", "ctrl+f":
		m.ContextPreview.Viewport.PageDown()
		return m, nil, true
	case "g", "home":
		m.ContextPreview.moveCursor(-len(m.ContextPreview.Items))
		m.ContextPreview.ensureRendered(m.Width, m.Height)
		m.ContextPreview.Viewport.GotoTop()
		return m, nil, true
	case "G", "end":
		m.ContextPreview.moveCursor(len(m.ContextPreview.Items))
		m.ContextPreview.ensureRendered(m.Width, m.Height)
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
			if absRow >= 0 && absRow < len(m.ContextPreview.rowToItem) {
				if itemIdx := m.ContextPreview.rowToItem[absRow]; itemIdx >= 0 && itemIdx < len(m.ContextPreview.Items) {
					m.ContextPreview.Cursor = itemIdx
					m.ContextPreview.Items[itemIdx].selected = !m.ContextPreview.Items[itemIdx].selected
					m.ContextPreview.markDirty()
					m.ContextPreview.ensureRendered(m.Width, m.Height)
				}
			}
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

func (cp *ContextPreviewModel) markDirty() {
	cp.needsRender = true
	cp.viewportDirty = true
}

func (cp *ContextPreviewModel) moveCursor(delta int) {
	if len(cp.Items) == 0 {
		return
	}
	next := clamp(cp.Cursor+delta, 0, len(cp.Items)-1)
	if next == cp.Cursor {
		return
	}
	cp.Cursor = next
	cp.markDirty()
}

func (cp *ContextPreviewModel) toggleAtCursor(advance int) {
	if cp.Cursor < 0 || cp.Cursor >= len(cp.Items) {
		return
	}
	cp.Items[cp.Cursor].selected = !cp.Items[cp.Cursor].selected
	if advance != 0 {
		cp.Cursor = clamp(cp.Cursor+advance, 0, len(cp.Items)-1)
	}
	cp.markDirty()
}

func (cp *ContextPreviewModel) toggleAll() {
	if len(cp.Items) == 0 {
		return
	}
	allSelected := true
	for _, it := range cp.Items {
		if !it.selected {
			allSelected = false
			break
		}
	}
	target := !allSelected
	for i := range cp.Items {
		cp.Items[i].selected = target
	}
	cp.markDirty()
}

func (cp *ContextPreviewModel) selectedCounts() (files, pdfs, images int) {
	for _, it := range cp.Items {
		if !it.selected {
			continue
		}
		switch it.kind {
		case previewItemFile:
			files++
		case previewItemPDF:
			pdfs++
		case previewItemImage:
			images++
		}
	}
	return files, pdfs, images
}

func (cp *ContextPreviewModel) selectedPaths() ([]string, bool) {
	var selected []string
	allSelected := true
	for _, it := range cp.Items {
		if it.selected {
			selected = append(selected, it.path)
		} else {
			allSelected = false
		}
	}
	return selected, allSelected
}

func (cp *ContextPreviewModel) renderHeader(innerW int) string {
	fileCount, pdfCount, imageCount := cp.selectedCounts()
	var title string
	if cp.Preview.Action == commands.ContextActionExclude {
		title = fmt.Sprintf("Exclude from Context (-%d %s)  [Context: %d -> %d]",
			fileCount,
			pluralizeFile(fileCount),
			cp.Preview.CurrentCount,
			max(0, cp.Preview.CurrentCount-fileCount),
		)
	} else {
		var parts []string
		if fileCount > 0 || (pdfCount == 0 && imageCount == 0) {
			parts = append(parts, fmt.Sprintf("+%d %s", fileCount, pluralizeFile(fileCount)))
		}
		if pdfCount > 0 {
			parts = append(parts, fmt.Sprintf("+%d PDF", pdfCount))
		}
		if imageCount > 0 {
			parts = append(parts, fmt.Sprintf("+%d image", imageCount))
		}
		summary := strings.Join(parts, ", ")
		if len(cp.Preview.Files) > 0 {
			summary = fmt.Sprintf("%s  [Context: %d -> %d]", summary, cp.Preview.CurrentCount, cp.Preview.CurrentCount+fileCount)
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
		"  ",
		ModelInfoStyle.Bold(true).Render("[Space/Tab] Toggle"),
		"  ",
		ModelInfoStyle.Bold(true).Render("[a] All"),
		"  ",
		ToolErrorStyle.Bold(true).Render("[Ctrl+C / Esc] Cancel"),
		"  ",
		ToolMutedStyle.Render("[j/k] Move"),
	)
	if innerW > 0 && lipgloss.Width(footer) > innerW {
		footer = ToolMutedStyle.Render(ansi.Truncate(actionLabel+"  |  [Space/Tab] Toggle  |  [a] All  |  [Ctrl+C / Esc] Cancel", innerW, "..."))
	}
	return lipgloss.NewStyle().MarginTop(1).Render(footer)
}

func (cp *ContextPreviewModel) bounds(totalWidth, totalHeight int) contextPreviewRect {
	if totalWidth <= 0 || totalHeight <= 0 {
		return contextPreviewRect{}
	}

	modalW := min(totalWidth, max(44, (totalWidth*3)/4))
	innerW := max(20, modalW-PaletteContainerStyle.GetHorizontalFrameSize())
	if cp.needsRender || cp.layoutWidth != innerW {
		cp.renderedLines, cp.lineMetas, cp.itemSpans, cp.rowToItem = cp.buildLinesAndMetas(innerW)
		cp.layoutWidth = innerW
		cp.needsRender = false
		cp.viewportDirty = true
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
	if cp.viewportDirty || widthChanged || cp.lastHeight != rect.vpH {
		if widthChanged {
			cp.Selection = TextSelection{}
		}
		cp.Viewport.SetLines(cp.renderedLines)
		if cp.scrollToTop {
			cp.Viewport.GotoTop()
			cp.scrollToTop = false
		} else {
			cp.Viewport.SetYOffset(cp.Viewport.YOffset)
		}
		cp.lastWidth = rect.vpW
		cp.lastHeight = rect.vpH
		cp.viewportDirty = false
	}

	return rect
}

func (cp *ContextPreviewModel) ensureCursorVisible() {
	if cp.Cursor < 0 || cp.Cursor >= len(cp.itemSpans) || cp.Viewport.Height <= 0 {
		return
	}
	span := cp.itemSpans[cp.Cursor]
	scrollOff := min(3, max(0, (cp.Viewport.Height-1)/2))
	topLimit := cp.Viewport.YOffset + scrollOff
	bottomLimit := cp.Viewport.YOffset + cp.Viewport.Height - scrollOff

	if span.start < topLimit {
		cp.Viewport.SetYOffset(span.start - scrollOff)
	} else if span.end > bottomLimit {
		cp.Viewport.SetYOffset(span.end - cp.Viewport.Height + scrollOff)
	}
}

func (cp *ContextPreviewModel) buildLinesAndMetas(innerW int) ([]string, []LineMeta, []contextPreviewRowSpan, []int) {
	var lines []string
	var metas []LineMeta
	itemSpans := make([]contextPreviewRowSpan, len(cp.Items))
	var rowToItem []int

	appendStyledEntry := func(prefix string, prefixStyle lipgloss.Style, label string, textStyle lipgloss.Style, itemIdx int) {
		prefixW := ansi.StringWidth(prefix)
		availW := max(10, innerW-prefixW)
		wrapped := wrapPlainLines(label, availW)
		startRow := len(lines)
		for i, part := range wrapped {
			var line string
			if i == 0 {
				line = prefixStyle.Render(prefix) + textStyle.Render(part)
			} else {
				line = strings.Repeat(" ", prefixW) + textStyle.Render(part)
			}
			plain := ansi.Strip(line)
			lines = append(lines, line)
			rowToItem = append(rowToItem, itemIdx)
			endCol := ansi.StringWidth(strings.TrimRight(plain, " \r\n"))
			metas = append(metas, LineMeta{
				ContentColStart: min(prefixW, endCol),
				ContentColEnd:   endCol,
				Text:            plain,
				IsContinuation:  i > 0,
			})
		}
		if itemIdx >= 0 && itemIdx < len(itemSpans) {
			itemSpans[itemIdx] = contextPreviewRowSpan{start: startRow, end: len(lines)}
		}
	}

	actionSym := "+ "
	actionStyle := ToolSuccessStyle
	if cp.Preview.Action == commands.ContextActionExclude {
		actionSym = "- "
		actionStyle = ToolErrorStyle
	}

	for i, item := range cp.Items {
		isCursor := i == cp.Cursor
		cursorPrefix := "  "
		if isCursor {
			cursorPrefix = "▸ "
		}
		checkPrefix := "[ ] "
		if item.selected {
			checkPrefix = "[✓] "
		}

		prefix := cursorPrefix + checkPrefix + actionSym
		prefixStyle := actionStyle
		labelStyle := PaletteItemStyle
		if !item.selected {
			prefixStyle = ToolMutedStyle
			labelStyle = ToolMutedStyle
		}
		if isCursor {
			prefixStyle = PaletteSelectedItemStyle
			labelStyle = PaletteSelectedItemStyle
		}
		appendStyledEntry(prefix, prefixStyle, item.label, labelStyle, i)
	}
	if cp.Preview.AlreadyInContext > 0 {
		msg := fmt.Sprintf("%d matching %s already in context", cp.Preview.AlreadyInContext, pluralizeFile(cp.Preview.AlreadyInContext))
		appendStyledEntry("• ", ToolMutedStyle, msg, ToolMutedStyle, -1)
	}
	for _, inv := range cp.Preview.InvalidPaths {
		appendStyledEntry("! ", ToolErrorStyle, inv+" (not found)", ToolMutedStyle, -1)
	}

	return lines, metas, itemSpans, rowToItem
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
