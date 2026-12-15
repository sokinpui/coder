package ui

import (
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/types"
	"github.com/sokinpui/coder/internal/ui/markdown"
)

func (m Model) getAIMessageLines(msg types.Message, idx, total, viewportWidth int, allowToolCache bool) ([]string, bool) {
	uncached := false
	var lines []string
	if len(msg.ToolCalls) > 0 {
		tcPart, tcUncached := m.renderToolCalls(msg.ToolCalls, viewportWidth, allowToolCache)
		if tcUncached {
			uncached = true
		}
		if tcPart != "" {
			lines = append(lines, strings.Split(tcPart, "\n")...)
		}
	}

	if msg.Content == "" {
		return lines, uncached
	}

	cache, isCached := m.Chat.RenderCache[idx]
	if isCached && cache.Width == viewportWidth {
		return append(lines, cache.Lines...), uncached
	}

	if !m.Chat.IsStreaming || idx != total-1 {
		uncached = true
	}
	wrapWidth := 0
	if viewportWidth > 0 {
		wrapWidth = max(1, viewportWidth-2)
	}
	return append(lines, wrapPlainLines(msg.Content, wrapWidth)...), uncached
}

func (m Model) getMessageLines(msg types.Message, idx, total, viewportWidth int, allowToolCache bool, toolNames map[string]string) ([]string, bool) {
	if msg.Type == types.AIMessage {
		return m.getAIMessageLines(msg, idx, total, viewportWidth, allowToolCache)
	}

	if msg.Type == types.ToolCallMessage {
		if len(msg.ToolCalls) > 0 {
			rendered, uncached := m.renderToolCalls(msg.ToolCalls, viewportWidth, allowToolCache)
			if rendered == "" {
				return nil, uncached
			}
			normalized := strings.ReplaceAll(rendered, "\r\n", "\n")
			return strings.Split(normalized, "\n"), uncached
		}
		if msg.Content == "" {
			return nil, false
		}
		normalized := strings.ReplaceAll(ToolCallStyle.Render("⚡ "+msg.Content), "\r\n", "\n")
		return strings.Split(normalized, "\n"), false
	}

	if msg.Type == types.ToolResultMessage {
		rendered, uncached := m.getOrRenderToolResult(msg, toolNames, viewportWidth, allowToolCache)
		if rendered == "" {
			return nil, uncached
		}
		normalized := strings.ReplaceAll(rendered, "\r\n", "\n")
		return strings.Split(normalized, "\n"), uncached
	}

	if msg.Type == types.CompactedSummaryMessage {
		rendered := RenderCompactedSummaryMessage(msg, viewportWidth)
		normalized := strings.ReplaceAll(rendered, "\r\n", "\n")
		return strings.Split(normalized, "\n"), false
	}

	if m.KittyImage && (msg.Type == types.ImageMessage || msg.Type == types.PDFMessage) {
		key := mediaMessageCacheKey(msg)
		if key != "" && !IsKittyImageCached(key) {
			rendered := RenderMessage(msg, viewportWidth, nil, false)
			if rendered == "" {
				return nil, true
			}
			return strings.Split(strings.ReplaceAll(rendered, "\r\n", "\n"), "\n"), true
		}
	}

	if cache, ok := m.Chat.RenderCache[idx]; ok && cache.Content == msg.Content && cache.Width == viewportWidth {
		return cache.Lines, false
	}

	rendered := m.renderMessage(msg, viewportWidth, allowToolCache)
	if rendered == "" {
		return nil, false
	}
	normalized := strings.ReplaceAll(rendered, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	m.Chat.RenderCache[idx] = markdown.CachedRender{
		Lines:   lines,
		Content: msg.Content,
		Width:   viewportWidth,
	}
	return lines, false
}

func (m *Model) renderConversationFrom(fromIdx int) {
	if m.Session == nil {
		return
	}

	messages := m.Session.GetMessages()
	total := len(messages)
	viewportWidth := m.Chat.Viewport.Width

	if fromIdx < 0 ||
		fromIdx > total ||
		fromIdx > len(m.Chat.MsgLineSlices) ||
		m.Chat.LastRenderedWidth != viewportWidth ||
		m.Chat.RenderedLines == nil {
		fromIdx = 0
	}

	if !m.Chat.IsStreaming && m.Chat.LastStreamingTailStart >= 0 && m.Chat.LastStreamingTailStart < fromIdx {
		fromIdx = m.Chat.LastStreamingTailStart
	}

	streamingTailStart := total
	if m.Chat.IsStreaming && total > 0 {
		lastGroup := messages[total-1].GroupID
		streamingTailStart = total - 1
		if lastGroup != "" {
			for streamingTailStart > 0 && messages[streamingTailStart-1].GroupID == lastGroup {
				streamingTailStart--
			}
		}
		m.Chat.LastStreamingTailStart = streamingTailStart
	} else {
		m.Chat.LastStreamingTailStart = -1
	}

	var (
		allLines           []string
		spans              []MessageLineSpan
		mediaSpans         []MediaLineSpan
		messageLineOffsets map[int]int
		msgLineSlices      [][]string
		uncachedIndices    map[int]struct{}
		currentLine        int
	)

	if fromIdx == 0 {
		messageLineOffsets = make(map[int]int, total)
		uncachedIndices = make(map[int]struct{})
		msgLineSlices = make([][]string, total)
		m.Chat.MsgLineMetas = nil
	} else {
		prefixEnd := m.rowForMsgIndex(fromIdx)
		allLines = append([]string(nil), m.Chat.RenderedLines[:prefixEnd]...)

		spansEnd := len(m.Chat.MessageSpans)
		for spansEnd > 0 && m.Chat.MessageSpans[spansEnd-1].MsgIndex >= fromIdx {
			spansEnd--
		}
		spans = append([]MessageLineSpan(nil), m.Chat.MessageSpans[:spansEnd]...)

		mediaEnd := len(m.Chat.MediaSpans)
		for mediaEnd > 0 && m.Chat.MediaSpans[mediaEnd-1].EndRow > prefixEnd {
			mediaEnd--
		}
		mediaSpans = append([]MediaLineSpan(nil), m.Chat.MediaSpans[:mediaEnd]...)

		messageLineOffsets = m.Chat.MessageLineOffsets
		if messageLineOffsets == nil {
			messageLineOffsets = make(map[int]int, total)
		} else {
			for k := range messageLineOffsets {
				if k >= fromIdx {
					delete(messageLineOffsets, k)
				}
			}
		}

		uncachedIndices = m.Chat.UncachedIndices
		if uncachedIndices == nil {
			uncachedIndices = make(map[int]struct{})
		} else {
			for k := range uncachedIndices {
				if k >= fromIdx {
					delete(uncachedIndices, k)
				}
			}
		}

		if m.Chat.MsgLineMetas != nil {
			for k := range m.Chat.MsgLineMetas {
				if k >= fromIdx {
					delete(m.Chat.MsgLineMetas, k)
				}
			}
		}

		msgLineSlices = make([][]string, total)
		copy(msgLineSlices, m.Chat.MsgLineSlices[:fromIdx])
		currentLine = prefixEnd
	}

	var toolNames map[string]string
	for i := fromIdx; i < total; i++ {
		if messages[i].Type == types.ToolResultMessage && messages[i].ToolCallID != "" {
			toolNames = buildToolNameMap(messages)
			break
		}
	}

	for i := fromIdx; i < total; i++ {
		msg := messages[i]
		messageLineOffsets[i] = currentLine
		lines, uncached := m.getMessageLines(msg, i, total, viewportWidth, i < streamingTailStart, toolNames)
		if uncached {
			uncachedIndices[i] = struct{}{}
		}
		if len(lines) == 0 {
			continue
		}

		expanded := make([]string, len(lines))
		for j, l := range lines {
			l = strings.TrimRight(l, "\r")
			if strings.Contains(l, "\t") {
				expanded[j] = markdown.ExpandTabs(l, 4)
			} else {
				expanded[j] = l
			}
		}
		msgLineSlices[i] = expanded

		endLine := currentLine + len(expanded)
		spans = append(spans, MessageLineSpan{
			MsgIndex: i,
			StartRow: currentLine,
			EndRow:   endLine,
		})
		if msg.Type == types.ImageMessage || msg.Type == types.PDFMessage {
			if key := mediaMessageCacheKey(msg); key != "" {
				mediaSpans = append(mediaSpans, MediaLineSpan{
					CacheKey: key,
					StartRow: currentLine,
					EndRow:   endLine,
				})
			}
		}

		allLines = append(allLines, expanded...)
		currentLine = endLine
	}

	thinkingLineCount := 0
	if m.State == stateAsking || m.State == stateThinking {
		thinkingLine := m.renderThinkingLine()
		tLines := strings.Split(thinkingLine, "\n")
		thinkingLineCount = len(tLines)
		allLines = append(allLines, tLines...)
	}

	m.Chat.LastRenderedWidth = viewportWidth
	m.Chat.MsgLineSlices = msgLineSlices
	m.Chat.MessageLineOffsets = messageLineOffsets
	m.Chat.UncachedIndices = uncachedIndices
	m.Chat.MessageSpans = spans
	m.Chat.MediaSpans = mediaSpans
	m.Chat.RenderedLines = allLines
	m.Chat.ThinkingLineCount = thinkingLineCount
	m.Chat.Viewport.SetLines(allLines)
	m.Chat.ViewportDirty = false
	m.Chat.DirtyFromMsg = 0
	m.ensureVisibleSelectionMetas()
}

func (m Model) renderThinkingLine() string {
	text := "Thinking "
	switch m.State {
	case stateAsking:
		text = "Asking "
	case stateThinking:
		if m.StatusText != "" {
			text = m.StatusText + " "
		}
	}
	return RenderThinkingSpinner(text, m.Chat.Spinner.View())
}

func (m Model) renderMessage(msg types.Message, viewportWidth int, allowToolCache bool) string {
	if msg.Type == types.ToolCallMessage {
		rendered, _ := m.renderToolCalls(msg.ToolCalls, viewportWidth, allowToolCache)
		return rendered
	}
	if msg.Type == types.ToolResultMessage {
		rendered, _ := m.getOrRenderToolResult(msg, nil, viewportWidth, allowToolCache)
		return rendered
	}
	if m.KittyImage && msg.Type == types.ImageMessage {
		if rendered, ok := RenderKittyImageMessageCached(msg, viewportWidth); ok {
			return rendered
		}
		return RenderMessage(msg, viewportWidth, nil, false)
	}
	if m.KittyImage && msg.Type == types.PDFMessage {
		if rendered, ok := RenderKittyPDFCached(msg, viewportWidth); ok {
			return rendered
		}
		return RenderMessage(msg, viewportWidth, nil, false)
	}
	return RenderMessage(msg, viewportWidth, nil, m.KittyImage)
}

func (m Model) renderToolCalls(toolCalls []types.ToolCall, width int, allowCache bool) (string, bool) {
	if len(toolCalls) == 0 {
		return "", false
	}
	lines := make([]string, 0, len(toolCalls))
	uncached := false
	for _, tc := range toolCalls {
		rendered, miss := m.getOrRenderToolCall(tc, width, allowCache)
		if miss {
			uncached = true
		}
		lines = append(lines, rendered)
	}
	return strings.Join(lines, "\n"), uncached
}

const maxToolRenderCacheEntries = 2000

func (m Model) getOrRenderToolCall(tc types.ToolCall, width int, allowCache bool) (string, bool) {
	if !allowCache {
		return RenderToolCall(tc, m.ToolMode, width), false
	}
	key := ToolCacheKey{
		ID:    ToolCallKeyID(tc),
		Mode:  m.ToolMode,
		Width: width,
	}
	if cached, ok := m.Chat.ToolRenderCache[key]; ok {
		return cached, false
	}
	if m.ToolMode == ToolViewFull {
		return RenderToolCall(tc, ToolViewCompact, width), true
	}
	rendered := RenderToolCall(tc, m.ToolMode, width)
	if len(m.Chat.ToolRenderCache) >= maxToolRenderCacheEntries {
		clear(m.Chat.ToolRenderCache)
	}
	m.Chat.ToolRenderCache[key] = rendered
	return rendered, false
}

func (m Model) getOrRenderToolResult(msg types.Message, toolNames map[string]string, width int, allowCache bool) (string, bool) {
	var toolName string
	if toolNames != nil {
		toolName = toolNames[msg.ToolCallID]
	} else {
		toolName = m.getToolNameForCallID(msg.ToolCallID)
	}
	if !allowCache {
		return RenderToolResult(msg.Content, msg.ToolCallID, toolName, m.ToolMode, width), false
	}
	key := ToolCacheKey{
		ID:    ToolResultKeyID(msg.ToolCallID, toolName, msg.Content),
		Mode:  m.ToolMode,
		Width: width,
	}
	if cached, ok := m.Chat.ToolRenderCache[key]; ok {
		return cached, false
	}
	if m.ToolMode == ToolViewFull {
		return RenderToolResult(msg.Content, msg.ToolCallID, toolName, ToolViewCompact, width), true
	}
	rendered := RenderToolResult(msg.Content, msg.ToolCallID, toolName, m.ToolMode, width)
	if len(m.Chat.ToolRenderCache) >= maxToolRenderCacheEntries {
		clear(m.Chat.ToolRenderCache)
	}
	m.Chat.ToolRenderCache[key] = rendered
	return rendered, false
}

func buildToolNameMap(messages []types.Message) map[string]string {
	m := make(map[string]string)
	for _, msg := range messages {
		for _, tc := range msg.ToolCalls {
			if tc.ID != "" {
				m[tc.ID] = tc.Name
			}
		}
	}
	return m
}

func (m Model) getToolNameForCallID(callID string) string {
	return GetToolNameForCallID(m.Session.GetMessages(), callID)
}

func GetToolNameForCallID(messages []types.Message, callID string) string {
	if callID == "" {
		return ""
	}
	for _, msg := range messages {
		for _, tc := range msg.ToolCalls {
			if tc.ID == callID {
				return tc.Name
			}
		}
	}
	return ""
}

func (m *Model) syncViewport(fromIdx int) {
	m.renderConversationFrom(fromIdx)
}

func (m *Model) syncViewportFromDirty(fromIdx int) {
	if m.Chat.ViewportDirty && m.Chat.DirtyFromMsg < fromIdx {
		fromIdx = m.Chat.DirtyFromMsg
	}
	m.syncViewport(fromIdx)
}

func (m *Model) syncViewportAnchored(fromIdx int) {
	wasAtBottom := m.Chat.AutoScroll || m.Chat.Viewport.AtBottom()
	oldY := m.Chat.Viewport.YOffset
	anchorMsgIdx := -1
	offsetInMsg := 0

	if !wasAtBottom && len(m.Chat.MessageSpans) > 0 {
		if span, ok := findMessageSpanForRow(m.Chat.MessageSpans, oldY); ok {
			anchorMsgIdx = span.MsgIndex
			offsetInMsg = oldY - span.StartRow
		} else {
			last := m.Chat.MessageSpans[len(m.Chat.MessageSpans)-1]
			if oldY >= last.EndRow {
				anchorMsgIdx = last.MsgIndex
				offsetInMsg = oldY - last.StartRow
			}
		}
	}

	m.syncViewportFromDirty(fromIdx)

	if wasAtBottom {
		m.Chat.Viewport.GotoBottom()
		m.Chat.AutoScroll = true
		return
	}

	if anchorMsgIdx != -1 {
		if newOffset, ok := m.Chat.MessageLineOffsets[anchorMsgIdx]; ok {
			maxOffset := max(0, len(m.Chat.RenderedLines)-m.Chat.Viewport.Height)
			m.Chat.Viewport.SetYOffset(clamp(newOffset+offsetInMsg, 0, maxOffset))
			return
		}
	}

	maxOffset := max(0, len(m.Chat.RenderedLines)-m.Chat.Viewport.Height)
	m.Chat.Viewport.SetYOffset(clamp(oldY, 0, maxOffset))
}

func (m *Model) markViewportDirty(fromIdx int) {
	if fromIdx < 0 {
		fromIdx = 0
	}
	if !m.Chat.ViewportDirty || fromIdx < m.Chat.DirtyFromMsg {
		m.Chat.DirtyFromMsg = fromIdx
	}
	m.Chat.ViewportDirty = true
}

func (m Model) rowForMsgIndex(msgIdx int) int {
	if len(m.Chat.RenderedLines) == 0 {
		return 0
	}
	baseEnd := max(0, len(m.Chat.RenderedLines)-m.Chat.ThinkingLineCount)
	if msgIdx < 0 {
		return baseEnd
	}
	row := baseEnd
	for i := len(m.Chat.MessageSpans) - 1; i >= 0; i-- {
		span := m.Chat.MessageSpans[i]
		if span.MsgIndex < msgIdx {
			break
		}
		row = span.StartRow
	}
	return row
}

func (m Model) isTailOffScreen(msgIdx int) bool {
	if m.Chat.AutoScroll || len(m.Chat.RenderedLines) == 0 || m.Chat.LastRenderedWidth != m.Chat.Viewport.Width {
		return false
	}
	visBottom := m.Chat.Viewport.YOffset + m.Chat.Viewport.Height
	return m.rowForMsgIndex(msgIdx) >= visBottom
}

func (m Model) streamingTailIndex(sess engine.EngineSession) int {
	if sess == nil {
		return 0
	}
	msgs := sess.GetMessages()
	total := len(msgs)
	if total == 0 {
		return 0
	}
	idx := total - 1
	lastGroup := msgs[idx].GroupID
	if lastGroup != "" {
		for idx > 0 && msgs[idx-1].GroupID == lastGroup {
			idx--
		}
	}
	return idx
}

func (m *Model) flushDirtyViewportIfNearBottom(extraRows int) tea.Cmd {
	if !m.Chat.ViewportDirty {
		return nil
	}
	visBottom := m.Chat.Viewport.YOffset + m.Chat.Viewport.Height + max(0, extraRows)
	if visBottom < m.rowForMsgIndex(m.Chat.DirtyFromMsg) {
		return nil
	}
	return m.flushDirtyViewport()
}

func (m *Model) flushDirtyViewport() tea.Cmd {
	if !m.Chat.ViewportDirty {
		return nil
	}
	m.syncViewportAnchored(m.Chat.DirtyFromMsg)

	var cmds []tea.Cmd
	if m.Session != nil {
		msgs := m.Session.GetMessages()
		lastIdx := len(msgs) - 1
		if lastIdx >= 0 && msgs[lastIdx].Type == types.AIMessage && msgs[lastIdx].Content != "" {
			cache, ok := m.Chat.RenderCache[lastIdx]
			expectedWidth := max(10, m.Chat.Viewport.Width)
			if !ok || cache.Content != msgs[lastIdx].Content || cache.Width != expectedWidth {
				if m.Chat.IsAIRendering {
					m.Chat.PendingAIRender = true
				} else {
					m.Chat.IsAIRendering = true
					m.Chat.PendingAIRender = false
					cmds = append(cmds, renderAIMessageCmd(m.Session.GetID(), lastIdx, msgs[lastIdx].Content, expectedWidth))
				}
			}
		}
	}
	if visCmd := m.renderUncachedVisibleCmd(); visCmd != nil {
		cmds = append(cmds, visCmd)
	}
	return tea.Batch(cmds...)
}

func visibleMessageIndexRange(
	messages []types.Message,
	spans []MessageLineSpan,
	totalLines int,
	yOffset int,
	vpHeight int,
	autoScroll bool,
) (int, int) {
	total := len(messages)
	if total == 0 {
		return 0, 0
	}
	if len(spans) == 0 || totalLines <= 0 || vpHeight <= 0 {
		return max(0, total-12), total
	}

	overscan := max(20, vpHeight)
	visStart := max(0, yOffset-overscan)
	visEnd := yOffset + vpHeight + overscan
	if autoScroll {
		visStart = max(0, totalLines-vpHeight-overscan)
		visEnd = totalLines
	}

	firstSpan := sort.Search(len(spans), func(i int) bool {
		return spans[i].EndRow > visStart
	})
	if firstSpan >= len(spans) {
		return max(0, total-12), total
	}

	minIdx := spans[firstSpan].MsgIndex
	maxIdx := minIdx
	for i := firstSpan; i < len(spans) && spans[i].StartRow < visEnd; i++ {
		if spans[i].MsgIndex < minIdx {
			minIdx = spans[i].MsgIndex
		}
		if spans[i].MsgIndex > maxIdx {
			maxIdx = spans[i].MsgIndex
		}
	}
	if autoScroll && maxIdx < total-1 {
		maxIdx = total - 1
	}
	return max(0, minIdx), min(total, maxIdx+1)
}

func findMessageSpanForRow(spans []MessageLineSpan, row int) (MessageLineSpan, bool) {
	idx := sort.Search(len(spans), func(i int) bool {
		return spans[i].EndRow > row
	})
	if idx < len(spans) && spans[idx].StartRow <= row && row < spans[idx].EndRow {
		return spans[idx], true
	}
	return MessageLineSpan{}, false
}

func (m *Model) updateThinkingSpinnerLine() bool {
	if m.Chat.ViewportDirty {
		return true
	}
	if m.Chat.ThinkingLineCount <= 0 || len(m.Chat.RenderedLines) < m.Chat.ThinkingLineCount {
		return false
	}
	baseLen := len(m.Chat.RenderedLines) - m.Chat.ThinkingLineCount
	if !m.Chat.AutoScroll && baseLen >= m.Chat.Viewport.YOffset+m.Chat.Viewport.Height {
		return true
	}
	tLines := strings.Split(m.renderThinkingLine(), "\n")
	if len(tLines) != m.Chat.ThinkingLineCount {
		return false
	}
	copy(m.Chat.RenderedLines[baseLen:], tLines)
	m.Chat.Viewport.SetLines(m.Chat.RenderedLines)
	return true
}

func mediaMessageCacheKey(msg types.Message) string {
	switch msg.Type {
	case types.ImageMessage:
		return ImageMessageCacheKey(msg)
	case types.PDFMessage:
		return PDFMessageCacheKey(msg)
	default:
		return ""
	}
}

func (m Model) ensureVisibleKittyImages() {
	if !m.KittyImage || len(m.Chat.MediaSpans) == 0 || len(m.Chat.RenderedLines) == 0 {
		return
	}

	totalLines := len(m.Chat.RenderedLines)
	visStart := max(0, m.Chat.Viewport.YOffset-10)
	visEnd := min(totalLines, m.Chat.Viewport.YOffset+m.Chat.Viewport.Height+10)

	for _, span := range m.Chat.MediaSpans {
		if span.EndRow <= visStart || span.StartRow >= visEnd {
			continue
		}
		EnsureKittyImageUploaded(span.CacheKey, m.Chat.Viewport.Width)
	}
}

func wrapPlainLines(content string, maxWidth int) []string {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	rawLines := strings.Split(normalized, "\n")
	if maxWidth <= 0 {
		return rawLines
	}

	wrapped := make([]string, 0, len(rawLines))
	for _, raw := range rawLines {
		if raw == "" || (len(raw) <= maxWidth && !strings.ContainsRune(raw, '\t')) {
			wrapped = append(wrapped, raw)
			continue
		}
		if strings.ContainsRune(raw, '\t') {
			raw = markdown.ExpandTabs(raw, 4)
		}
		if ansi.StringWidth(raw) <= maxWidth {
			wrapped = append(wrapped, raw)
			continue
		}
		wrapped = append(wrapped, wrapPlainSingleLine(raw, maxWidth)...)
	}
	return wrapped
}

func wrapPlainSingleLine(line string, maxWidth int) []string {
	runes := []rune(line)
	if len(runes) == 0 {
		return []string{""}
	}

	var out []string
	rowStart := 0
	rowWidth := 0
	lastSpace := -1

	for i := 0; i < len(runes); i++ {
		r := runes[i]
		rw := runeDisplayWidth(r)

		if rowWidth+rw > maxWidth {
			if r == ' ' {
				out = append(out, string(runes[rowStart:i]))
				rowStart = i + 1
				rowWidth = 0
				lastSpace = -1
				continue
			}
			if lastSpace >= rowStart {
				out = append(out, string(runes[rowStart:lastSpace+1]))
				rowStart = lastSpace + 1
				i = lastSpace
				rowWidth = 0
				lastSpace = -1
				continue
			}
			if i == rowStart {
				out = append(out, string(runes[rowStart:i+1]))
				rowStart = i + 1
				rowWidth = 0
				lastSpace = -1
				continue
			}
			out = append(out, string(runes[rowStart:i]))
			rowStart = i
			rowWidth = rw
			lastSpace = -1
			continue
		}

		rowWidth += rw
		if r == ' ' {
			lastSpace = i
		}
	}

	if rowStart < len(runes) {
		out = append(out, string(runes[rowStart:]))
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}
