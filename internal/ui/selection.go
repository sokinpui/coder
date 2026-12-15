package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sokinpui/coder/internal/clipboard"
)

type SelectionPoint struct {
	Row int
	Col int
}

type TextSelection struct {
	Active   bool
	Dragging bool
	Start    SelectionPoint
	End      SelectionPoint
}

func (s TextSelection) IsEmpty() bool {
	return s.Start.Row == s.End.Row && s.Start.Col == s.End.Col
}

func (s TextSelection) Normalize() (SelectionPoint, SelectionPoint) {
	if s.Start.Row < s.End.Row {
		return s.Start, s.End
	}
	if s.Start.Row > s.End.Row {
		return s.End, s.Start
	}
	if s.Start.Col <= s.End.Col {
		return s.Start, s.End
	}
	return s.End, s.Start
}

func (m Model) handleWheelScroll(lines int) (tea.Model, tea.Cmd) {
	if lines == 0 {
		return m, nil
	}

	if m.ActiveOverlay == overlayBtw {
		if lines < 0 && m.Btw.Viewport.YOffset() > 0 {
			m.Btw.AutoScroll = false
			m.Btw.Viewport.ScrollUp(-lines)
			return m, nil
		}
		if lines > 0 && !m.Btw.Viewport.AtBottom() {
			m.Btw.Viewport.ScrollDown(lines)
			if m.Btw.Viewport.AtBottom() {
				m.Btw.AutoScroll = true
			}
			return m, nil
		}
		return m, nil
	}

	if m.ActiveOverlay == overlayQuickView {
		if m.QuickView == nil {
			return m, nil
		}
		if lines < 0 && m.QuickView.Viewport.YOffset > 0 {
			m.QuickView.Viewport.LineUp(-lines)
			return m, nil
		}
		if lines > 0 && !m.QuickView.Viewport.AtBottom() {
			m.QuickView.Viewport.LineDown(lines)
			return m, nil
		}
		return m, nil
	}

	if m.ActiveOverlay == overlayContextPreview {
		if lines < 0 && m.ContextPreview.Viewport.YOffset > 0 {
			m.ContextPreview.Viewport.LineUp(-lines)
			return m, nil
		}
		if lines > 0 && !m.ContextPreview.Viewport.AtBottom() {
			m.ContextPreview.Viewport.LineDown(lines)
			return m, nil
		}
		return m, nil
	}

	if m.ActiveOverlay != overlayNone {
		return m, nil
	}

	if lines < 0 {
		if m.Chat.Viewport.YOffset <= 0 {
			return m, nil
		}
		m.Chat.AutoScroll = false
		m.Chat.Viewport.LineUp(-lines)
		if m.Chat.Selection.Active {
			(&m).ensureVisibleSelectionMetas()
		}
		return m, m.renderUncachedVisibleCmd()
	}

	flushCmd := m.flushDirtyViewportIfNearBottom(lines)
	if m.Chat.Viewport.AtBottom() {
		m.Chat.AutoScroll = true
		return m, flushCmd
	}
	m.Chat.Viewport.LineDown(lines)
	if m.Chat.Viewport.AtBottom() {
		m.Chat.AutoScroll = true
	}
	if m.Chat.Selection.Active {
		(&m).ensureVisibleSelectionMetas()
	}
	return m, tea.Batch(flushCmd, m.renderUncachedVisibleCmd())
}

func (m Model) handleMouseMsg(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	mouse := msg.Mouse()

	if m.ActiveOverlay == overlayQuickView {
		return m.handleQuickViewMouseMsg(msg)
	}

	if m.ActiveOverlay == overlayContextPreview {
		return m.handleContextPreviewMouseMsg(msg)
	}

	if m.ActiveOverlay == overlayBtw && m.Btw.Active {
		return m.handleBtwMouseMsg(msg)
	}

	if m.ActiveOverlay != overlayNone {
		return m, nil
	}

	if wheelMsg, ok := msg.(tea.MouseWheelMsg); ok {
		if wheelMsg.Button == tea.MouseWheelUp {
			return m.handleWheelScroll(-1)
		}
		if wheelMsg.Button == tea.MouseWheelDown {
			return m.handleWheelScroll(1)
		}
		return m, nil
	}

	if m.Chat.TextArea.IsSelectionDragging() {
		return m.handleChatInputMouseMsg(msg)
	}

	if _, ok := msg.(tea.MouseMotionMsg); ok && !m.Chat.Selection.Dragging {
		return m, nil
	}

	if len(m.Chat.RenderedLines) == 0 {
		(&m).syncViewport(0)
	}

	switch msg.(type) {
	case tea.MouseClickMsg:
		if mouse.Button != tea.MouseLeft {
			return m, nil
		}

		if mouse.Y >= m.Chat.Viewport.Height {
			m.Chat.Selection.Active = false
			m.Chat.Selection.Dragging = false
			if m.inputBoxRect().contains(mouse.X, mouse.Y) {
				return m.handleChatInputMouseMsg(msg)
			}
			m.Chat.TextArea.ClearSelection()
			var focusCmd tea.Cmd
			if !m.Chat.TextArea.Focused() && m.shouldFocusTextArea() {
				focusCmd = m.Chat.TextArea.Focus()
			}
			return m, focusCmd
		}

		m.Chat.TextArea.ClearSelection()
		m.Chat.AutoScroll = false
		flushCmd := (&m).flushDirtyViewportIfNearBottom(0)
		absRow := m.Chat.Viewport.YOffset + mouse.Y
		col := max(0, mouse.X)
		m.Chat.Selection = TextSelection{
			Active:   true,
			Dragging: true,
			Start:    SelectionPoint{Row: absRow, Col: col},
			End:      SelectionPoint{Row: absRow, Col: col},
		}
		(&m).ensureLineMetasForRange(absRow, absRow, false)
		return m, flushCmd

	case tea.MouseMotionMsg:
		if !m.Chat.Selection.Dragging {
			return m, nil
		}

		var flushCmd tea.Cmd
		prevYOffset := m.Chat.Viewport.YOffset
		if mouse.Y <= 0 {
			m.Chat.Viewport.LineUp(1)
		} else if mouse.Y >= m.Chat.Viewport.Height-1 {
			flushCmd = (&m).flushDirtyViewportIfNearBottom(1)
			m.Chat.Viewport.LineDown(1)
		}

		clampedY := max(0, min(mouse.Y, m.Chat.Viewport.Height-1))
		absRow := m.Chat.Viewport.YOffset + clampedY
		col := max(0, mouse.X)

		if absRow == m.Chat.Selection.End.Row && col == m.Chat.Selection.End.Col && m.Chat.Viewport.YOffset == prevYOffset {
			return m, flushCmd
		}

		m.Chat.Selection.End = SelectionPoint{Row: absRow, Col: col}
		(&m).ensureVisibleSelectionMetas()
		if m.Chat.Viewport.YOffset != prevYOffset {
			return m, tea.Batch(flushCmd, m.renderUncachedVisibleCmd())
		}
		return m, flushCmd

	case tea.MouseReleaseMsg:
		if !m.Chat.Selection.Dragging {
			return m, nil
		}

		clampedY := max(0, min(mouse.Y, m.Chat.Viewport.Height-1))
		absRow := m.Chat.Viewport.YOffset + clampedY
		col := max(0, mouse.X)
		m.Chat.Selection.End = SelectionPoint{Row: absRow, Col: col}

		m.Chat.Selection.Dragging = false
		if m.Chat.Selection.IsEmpty() {
			m.Chat.Selection.Active = false
			return m, nil
		}

		startSel, endSel := m.Chat.Selection.Normalize()
		(&m).ensureLineMetasForRange(startSel.Row, endSel.Row, true)
		newModel, copyCmd := m.copySelectedText()
		return newModel, copyCmd
	}

	return m, nil
}

func (m Model) handleChatInputMouseMsg(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	content := m.inputContentRect()
	var focusCmd tea.Cmd
	if _, isClick := msg.(tea.MouseClickMsg); isClick && !m.Chat.TextArea.Focused() && m.shouldFocusTextArea() {
		focusCmd = m.Chat.TextArea.Focus()
	}
	cmd := (&m).handleTextAreaMouseMsg(&m.Chat.TextArea, content, msg)
	return m, tea.Batch(focusCmd, cmd)
}

func (m Model) handleBtwMouseMsg(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if wheelMsg, ok := msg.(tea.MouseWheelMsg); ok {
		if wheelMsg.Button == tea.MouseWheelUp {
			return m.handleWheelScroll(-1)
		}
		if wheelMsg.Button == tea.MouseWheelDown {
			return m.handleWheelScroll(1)
		}
		return m, nil
	}

	m.Btw.layout(m.Width, m.Height)
	box, content := m.btwInputBounds()
	mouse := msg.Mouse()
	if m.Btw.Input.IsSelectionDragging() {
		cmd := (&m).handleTextAreaMouseMsg(&m.Btw.Input, content, msg)
		return m, cmd
	}
	if clickMsg, ok := msg.(tea.MouseClickMsg); ok && clickMsg.Button == tea.MouseLeft && box.contains(mouse.X, mouse.Y) {
		var focusCmd tea.Cmd
		if !m.Btw.Input.Focused() {
			focusCmd = m.Btw.Input.Focus()
		}
		cmd := (&m).handleTextAreaMouseMsg(&m.Btw.Input, content, msg)
		return m, tea.Batch(focusCmd, cmd)
	}
	return m, nil
}

func (m *Model) handleTextAreaMouseMsg(ta *ChatTextArea, content screenRect, msg tea.MouseMsg) tea.Cmd {
	mouse := msg.Mouse()
	relX := mouse.X - content.x
	relY := mouse.Y - content.y

	switch msg.(type) {
	case tea.MouseClickMsg:
		if mouse.Button != tea.MouseLeft {
			return nil
		}
		ta.StartMouseSelection(relX, relY)
		return nil

	case tea.MouseMotionMsg:
		if !ta.IsSelectionDragging() {
			return nil
		}
		if mouse.Y < content.y {
			ta.ScrollUp(1)
		} else if mouse.Y >= content.y+content.h {
			ta.ScrollDown(1)
		}
		ta.UpdateMouseSelection(relX, relY)
		return nil

	case tea.MouseReleaseMsg:
		if !ta.IsSelectionDragging() {
			return nil
		}
		ta.EndMouseSelection(relX, relY)
		if !ta.HasSelection() {
			return nil
		}
		text := ta.SelectedText()
		if strings.TrimSpace(text) == "" {
			ta.ClearSelection()
			return nil
		}
		updated, cmd := m.copyTextToClipboard(text)
		*m = updated
		return cmd
	}

	return nil
}

func (m Model) handleQuickViewMouseMsg(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.QuickView == nil {
		return m, nil
	}

	mouse := msg.Mouse()
	rect := m.quickViewBounds()
	m.QuickView.EnsureRendered(rect.modalW, rect.vpW, rect.vpH)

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
			cmd := m.popOverlay()
			return m, cmd
		}

		relX := clamp(mouse.X-rect.vpX, 0, max(0, rect.vpW))
		relY := clamp(mouse.Y-rect.vpY, 0, max(0, rect.vpH-1))
		absRow := m.QuickView.Viewport.YOffset + relY
		m.QuickView.Selection = TextSelection{
			Active:   true,
			Dragging: true,
			Start:    SelectionPoint{Row: absRow, Col: relX},
			End:      SelectionPoint{Row: absRow, Col: relX},
		}
		return m, nil

	case tea.MouseMotionMsg:
		if !m.QuickView.Selection.Dragging {
			return m, nil
		}
		if mouse.Y <= rect.vpY {
			m.QuickView.Viewport.LineUp(1)
		} else if mouse.Y >= rect.vpY+rect.vpH-1 {
			m.QuickView.Viewport.LineDown(1)
		}
		relX := clamp(mouse.X-rect.vpX, 0, max(0, rect.vpW))
		relY := clamp(mouse.Y-rect.vpY, 0, max(0, rect.vpH-1))
		absRow := m.QuickView.Viewport.YOffset + relY
		m.QuickView.Selection.End = SelectionPoint{Row: absRow, Col: relX}
		return m, nil

	case tea.MouseReleaseMsg:
		if !m.QuickView.Selection.Dragging {
			return m, nil
		}
		relX := clamp(mouse.X-rect.vpX, 0, max(0, rect.vpW))
		relY := clamp(mouse.Y-rect.vpY, 0, max(0, rect.vpH-1))
		absRow := m.QuickView.Viewport.YOffset + relY
		m.QuickView.Selection.End = SelectionPoint{Row: absRow, Col: relX}
		m.QuickView.Selection.Dragging = false
		if m.QuickView.Selection.IsEmpty() {
			m.QuickView.Selection.Active = false
			return m, nil
		}
		text := extractSelectedTextFromLines(m.QuickView.renderedLines, m.QuickView.Selection, m.QuickView.getLineMetaForRow)
		if strings.TrimSpace(text) == "" {
			m.QuickView.Selection.Active = false
			return m, nil
		}
		return m.copyTextToClipboard(text)
	}

	return m, nil
}

func renderHighlightedViewport(
	lines []string,
	yOffset int,
	vpHeight int,
	vpWidth int,
	sel TextSelection,
	getMeta func(row int) (LineMeta, bool),
) string {
	if vpHeight <= 0 {
		return ""
	}
	total := len(lines)
	startRow := clamp(yOffset, 0, total)
	endRow := min(total, startRow+vpHeight)

	startSel, endSel := sel.Normalize()
	var b strings.Builder
	for i := range vpHeight {
		if i > 0 {
			b.WriteByte('\n')
		}
		r := startRow + i
		if r >= endRow {
			continue
		}
		line := strings.TrimRight(lines[r], "\r")
		if vpWidth > 0 && len(line) > vpWidth && ansi.StringWidth(line) > vpWidth {
			line = ansi.Truncate(line, vpWidth, "")
		}
		if r >= startSel.Row && r <= endSel.Row {
			line = highlightVisibleRow(r, line, startSel, endSel, getMeta)
		}
		b.WriteString(line)
	}
	return b.String()
}

func (m Model) renderSelectionViewportView() string {
	return renderHighlightedViewport(
		m.Chat.RenderedLines,
		m.Chat.Viewport.YOffset,
		m.Chat.Viewport.Height,
		m.Chat.Viewport.Width,
		m.Chat.Selection,
		m.getLineMetaForRow,
	)
}

func highlightVisibleRow(
	r int,
	line string,
	start, end SelectionPoint,
	getMeta func(row int) (LineMeta, bool),
) string {
	if line == "" {
		return line
	}
	meta, ok := getMeta(r)
	if ok && meta.IsDecoration {
		return line
	}

	sc := meta.ContentColStart
	ec := meta.ContentColEnd
	if !ok || ec <= 0 {
		plain := ansi.Strip(line)
		ec = ansi.StringWidth(strings.TrimRight(plain, " \r\n"))
	}

	if r == start.Row {
		sc = max(sc, start.Col)
	}
	if r == end.Row {
		ec = min(ec, end.Col)
	}
	if sc >= ec {
		return line
	}

	lineWidth := ansi.StringWidth(line)
	if lineWidth == 0 {
		return line
	}
	return highlightLineRange(line, sc, ec, lineWidth)
}

func highlightLineRange(line string, sc, ec, lineWidth int) string {
	line = strings.TrimRight(line, "\r")
	left := ansi.Cut(line, 0, sc)
	mid := ansi.Cut(line, sc, ec)
	right := ansi.Cut(line, ec, lineWidth)

	if mid == "" {
		return line
	}

	return left + applySelectionBackground(mid, selectionBgParam()) + right
}

func selectionBgParam() string {
	if param := hexToSGRParam(ActiveTheme().SelectionBg, true); param != "" {
		return param
	}
	return "48;5;240"
}

func applySelectionBackground(s, selBgParam string) string {
	if s == "" || selBgParam == "" {
		return s
	}

	selBgSGR := "\x1b[" + selBgParam + "m"
	var sb strings.Builder
	sb.Grow(len(s) + len(selBgSGR)*2 + 8)
	sb.WriteString(selBgSGR)

	i := 0
	n := len(s)
	for i < n {
		if s[i] != '\x1b' {
			nextEsc := strings.IndexByte(s[i:], '\x1b')
			if nextEsc == -1 {
				sb.WriteString(s[i:])
				break
			}
			sb.WriteString(s[i : i+nextEsc])
			i += nextEsc
			continue
		}

		if i+1 >= n {
			sb.WriteByte(s[i])
			break
		}

		switch s[i+1] {
		case '[':
			end := i + 2
			for end < n && !(s[end] >= 0x40 && s[end] <= 0x7E) {
				end++
			}
			if end >= n {
				sb.WriteString(s[i:])
				i = n
				continue
			}
			if s[end] != 'm' {
				sb.WriteString(s[i : end+1])
				i = end + 1
				continue
			}
			rewriteSelectionSGR(&sb, s[i+2:end], selBgParam, selBgSGR)
			i = end + 1

		case ']':
			end := i + 2
			for end < n {
				if s[end] == 0x07 {
					end++
					break
				}
				if s[end] == '\x1b' && end+1 < n && s[end+1] == '\\' {
					end += 2
					break
				}
				end++
			}
			sb.WriteString(s[i:end])
			i = end

		case '_', 'P', 'X', '^':
			end := i + 2
			for end < n {
				if s[end] == '\x1b' && end+1 < n && s[end+1] == '\\' {
					end += 2
					break
				}
				end++
			}
			sb.WriteString(s[i:end])
			i = end

		default:
			sb.WriteString(s[i : i+2])
			i += 2
		}
	}

	sb.WriteString("\x1b[49m")
	return sb.String()
}

func rewriteSelectionSGR(sb *strings.Builder, params, selBgParam, selBgSGR string) {
	if params == "" || params == "0" {
		sb.WriteString("\x1b[0m")
		sb.WriteString(selBgSGR)
		return
	}
	if params == "49" {
		sb.WriteString(selBgSGR)
		return
	}

	parts := strings.Split(params, ";")
	out := make([]string, 0, len(parts)+2)

	for k := 0; k < len(parts); k++ {
		p := parts[k]
		switch p {
		case "38", "58":
			out = append(out, p)
			if k+1 < len(parts) && parts[k+1] == "5" && k+2 < len(parts) {
				out = append(out, parts[k+1], parts[k+2])
				k += 2
			} else if k+1 < len(parts) && parts[k+1] == "2" && k+4 < len(parts) {
				out = append(out, parts[k+1], parts[k+2], parts[k+3], parts[k+4])
				k += 4
			}
		case "48":
			if k+1 < len(parts) && parts[k+1] == "5" && k+2 < len(parts) {
				k += 2
			} else if k+1 < len(parts) && parts[k+1] == "2" && k+4 < len(parts) {
				k += 4
			}
			out = append(out, selBgParam)
		case "", "0":
			out = append(out, p, selBgParam)
		case "49":
			out = append(out, selBgParam)
		default:
			if isBasicBgSGR(p) {
				out = append(out, selBgParam)
				continue
			}
			out = append(out, p)
		}
	}

	sb.WriteString("\x1b[")
	sb.WriteString(strings.Join(out, ";"))
	sb.WriteByte('m')
}

func isBasicBgSGR(p string) bool {
	if len(p) == 2 && p[0] == '4' && p[1] >= '0' && p[1] <= '7' {
		return true
	}
	return len(p) == 3 && strings.HasPrefix(p, "10") && p[2] >= '0' && p[2] <= '7'
}

func extractSelectedTextFromLines(
	lines []string,
	sel TextSelection,
	getMeta func(row int) (LineMeta, bool),
) string {
	if !sel.Active || sel.IsEmpty() || len(lines) == 0 {
		return ""
	}

	start, end := sel.Normalize()
	if start.Row >= len(lines) {
		return ""
	}

	firstRow := max(0, start.Row)
	lastRow := min(len(lines)-1, end.Row)

	var sb strings.Builder
	hasOutput := false
	lastOutputRow := -1
	pendingBlankLines := 0

	for r := firstRow; r <= lastRow; r++ {
		line := lines[r]
		plain := ansi.Strip(line)
		trimmed := strings.TrimRight(plain, " \r\n")
		if len(trimmed) == 0 {
			if hasOutput && r < lastRow {
				pendingBlankLines++
			}
			continue
		}

		meta, ok := getMeta(r)
		if ok && meta.IsDecoration {
			continue
		}

		sc := meta.ContentColStart
		ec := meta.ContentColEnd
		if ec <= 0 {
			ec = ansi.StringWidth(trimmed)
		}
		if ec <= meta.ContentColStart {
			if hasOutput && r < lastRow {
				pendingBlankLines++
			}
			continue
		}
		if r == start.Row {
			sc = max(sc, start.Col)
		}
		if r == end.Row {
			ec = min(ec, end.Col)
		}
		if sc >= ec {
			continue
		}

		selectedPart := ansi.Cut(plain, sc, ec)
		selectedPart = strings.TrimRight(selectedPart, "\r\n")

		if !hasOutput {
			sb.WriteString(selectedPart)
			hasOutput = true
			lastOutputRow = r
			pendingBlankLines = 0
			continue
		}

		if pendingBlankLines == 0 && lastOutputRow == r-1 && meta.IsContinuation && sc == meta.ContentColStart {
			trimmedPart := strings.TrimLeft(selectedPart, " ")
			if meta.WrapJoinSpace && !strings.HasSuffix(sb.String(), " ") && trimmedPart != "" {
				sb.WriteByte(' ')
			}
			sb.WriteString(trimmedPart)
			lastOutputRow = r
			continue
		}

		for range pendingBlankLines + 1 {
			sb.WriteByte('\n')
		}
		pendingBlankLines = 0
		sb.WriteString(selectedPart)
		lastOutputRow = r
	}

	return cleanPlaceholders(sb.String())
}

func (m Model) extractSelectedText() string {
	return extractSelectedTextFromLines(m.Chat.RenderedLines, m.Chat.Selection, m.getLineMetaForRow)
}

func cleanPlaceholders(text string) string {
	return strings.Map(func(r rune) rune {
		if r == '\U0010EEEE' || (r >= 0x0300 && r <= 0x036F) {
			return -1
		}
		return r
	}, text)
}

func (m Model) copySelectedText() (Model, tea.Cmd) {
	text := m.extractSelectedText()
	if strings.TrimSpace(text) == "" {
		m.Chat.Selection.Active = false
		return m, nil
	}
	return m.copyTextToClipboard(text)
}

func (m Model) copyTextToClipboard(text string) (Model, tea.Cmd) {
	m.StatusBarMessage = "Selected text copied to clipboard"
	var copyCmdStr string
	if m.Session != nil {
		if cfg := m.Session.GetConfig(); cfg != nil {
			copyCmdStr = cfg.Clipboard.CopyCmd
		}
	}

	return m, tea.Batch(
		copyToClipboardCmd(text, copyCmdStr),
		tea.SetClipboard(text),
		clearStatusBarCmd(),
	)
}

func copyToClipboardCmd(text, customCmd string) tea.Cmd {
	return func() tea.Msg {
		_ = clipboard.Copy(text, customCmd)
		return nil
	}
}
