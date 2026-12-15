package ui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/types"
	"github.com/sokinpui/coder/internal/ui/markdown"
)

func (m Model) handleRenderMessage(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case aiRenderedMsg:
		if m.Session == nil || m.Session.GetID() != msg.sessID {
			return m, nil, true
		}
		m.Chat.IsAIRendering = false
		messages := m.Session.GetMessages()
		if msg.msgIdx < 0 || msg.msgIdx >= len(messages) {
			return m, nil, true
		}
		if messages[msg.msgIdx].Type != types.AIMessage {
			return m, nil, true
		}

		m.Chat.RenderCache[msg.msgIdx] = markdown.CachedRender{
			Lines:   msg.lines,
			Content: msg.content,
			Width:   msg.width,
		}

		if m.Chat.IsStreaming && m.isTailOffScreen(msg.msgIdx) {
			m.markViewportDirty(msg.msgIdx)
			return m, nil, true
		}

		m.syncViewportAnchored(msg.msgIdx)
		expectedWidth := max(10, m.Chat.Viewport.Width)
		if m.Chat.PendingAIRender || messages[msg.msgIdx].Content != msg.content || msg.width != expectedWidth {
			return m.renderLastAIMessage(msg.sessID)
		}
		return m, nil, true

	case markdownBatchRenderedMsg:
		if m.Session == nil || m.Session.GetID() != msg.sessID || msg.width != m.Chat.Viewport.Width {
			return m, nil, true
		}

		messages := m.Session.GetMessages()
		minIdx := len(messages)
		updated := false
		for _, res := range msg.results {
			delete(m.Chat.PendingMdRenders, res.Index)
			if res.Index >= 0 && res.Index < len(messages) && messages[res.Index].Content == res.Content {
				m.Chat.RenderCache[res.Index] = markdown.CachedRender{
					Lines:   res.Lines,
					Content: res.Content,
					Width:   res.Width,
				}
				updated = true
				if res.Index < minIdx {
					minIdx = res.Index
				}
			}
		}

		if updated {
			prevY := m.Chat.Viewport.YOffset
			m.syncViewportAnchored(minIdx)
			if m.ActiveOverlay == overlaySelector && isAtomicSelectorTag(m.Selector.Tag) {
				if primary := m.Selector.GetPrimaryItem(); primary != nil {
					if idx, ok := primary.Data.(int); ok {
						m = m.syncViewportToMessage(idx)
					}
				}
			}
			return m, m.selectorScrollCmd(prevY), true
		}
		return m, nil, true

	case toolsBatchRenderedMsg:
		if m.Session == nil || m.Session.GetID() != msg.sessID || msg.width != m.Chat.Viewport.Width {
			return m, nil, true
		}

		if len(m.Chat.ToolRenderCache)+len(msg.results) >= maxToolRenderCacheEntries {
			clear(m.Chat.ToolRenderCache)
		}

		minIdx := len(m.Session.GetMessages())
		hasRelevant := false
		for _, res := range msg.results {
			delete(m.Chat.PendingToolRenders, res.key)
			m.Chat.ToolRenderCache[res.key] = res.value
			if res.key.Mode == m.ToolMode {
				hasRelevant = true
				if res.msgIdx < minIdx {
					minIdx = res.msgIdx
				}
			}
		}

		if hasRelevant {
			m.syncViewportAnchored(minIdx)
		}
		return m, nil, true

	case mediaBatchRenderedMsg:
		if m.Session == nil || m.Session.GetID() != msg.sessID {
			return m, nil, true
		}

		minIdx := len(m.Session.GetMessages())
		for _, idx := range msg.indices {
			delete(m.Chat.RenderCache, idx)
			if idx < minIdx {
				minIdx = idx
			}
		}
		if m.Chat.IsStreaming && len(msg.indices) > 0 && m.isTailOffScreen(minIdx) {
			m.markViewportDirty(minIdx)
			return m, nil, true
		}

		if len(msg.indices) > 0 {
			m.syncViewportAnchored(minIdx)
		}

		if msg.hasMore {
			return m, m.renderUncachedMediaCmd(), true
		}
		return m, nil, true
	}

	return m, nil, false
}

func (m Model) renderLastAIMessage(sessID string) (tea.Model, tea.Cmd, bool) {
	messages := m.Session.GetMessages()
	lastIdx := len(messages) - 1
	if lastIdx < 0 || messages[lastIdx].Type != types.AIMessage {
		return m, nil, true
	}

	m.Chat.PendingAIRender = false
	m.Chat.IsAIRendering = true
	viewportWidth := max(10, m.Chat.Viewport.Width)
	return m, renderAIMessageCmd(sessID, lastIdx, messages[lastIdx].Content, viewportWidth), true
}

func (m Model) finalizeAIMessageRender(sessID string) (Model, tea.Cmd) {
	if m.Chat.IsAIRendering {
		m.Chat.PendingAIRender = true
		return m, nil
	}

	messages := m.Session.GetMessages()
	lastIdx := len(messages) - 1
	if lastIdx < 0 || messages[lastIdx].Type != types.AIMessage {
		m.syncViewportFromDirty(max(0, len(messages)-1))
		if m.Chat.AutoScroll {
			m.Chat.Viewport.GotoBottom()
		}
		return m, nil
	}

	cache, ok := m.Chat.RenderCache[lastIdx]
	expectedWidth := max(10, m.Chat.Viewport.Width)
	isStale := !ok || cache.Content != messages[lastIdx].Content || cache.Width != expectedWidth
	if isStale {
		if m.Chat.ViewportDirty && m.Chat.DirtyFromMsg < lastIdx {
			m.syncViewport(m.Chat.DirtyFromMsg)
		}
		m.Chat.IsAIRendering = true
		m.Chat.PendingAIRender = false
		viewportWidth := max(10, m.Chat.Viewport.Width)
		return m, renderAIMessageCmd(sessID, lastIdx, messages[lastIdx].Content, viewportWidth)
	}

	m.syncViewportAnchored(lastIdx)
	return m, nil
}
