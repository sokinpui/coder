package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/commands"
	"github.com/sokinpui/coder/internal/types"
)

func (m Model) handleStreamMessage(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case sessionEventMsg:
		targetSess := m.getSessionByID(msg.sessID)
		if targetSess == nil {
			return m, nil, true
		}

		isActive := m.Session != nil && targetSess.GetID() == m.Session.GetID()
		if isActive && (!m.Chat.IsStreaming || m.Chat.EventSub != msg.sub) {
			return m, listenForEvents(msg.sessID, msg.sub), true
		}

		if msg.event.Kind == types.EventError {
			targetSess.Cancel()
			delete(m.Chat.SessionSubs, targetSess.GetID())
			if isActive {
				m.Chat.IsStreaming = false
				m.Chat.IsAIRendering = false
				m.Chat.PendingAIRender = false
				m.Chat.LastInteractionFailed = true
				m.State = stateIdle
				m.StatusText = ""
				if m.ActiveOverlay == overlayConfirm {
					m.ActiveOverlay = overlayNone
				}
				m.ConfirmRequest = nil
				m.syncViewportFromDirty(m.streamingTailIndex(targetSess))
				if m.Chat.AutoScroll {
					m.Chat.Viewport.GotoBottom()
				}
				m.Chat.EventSub = nil
				if !m.canInputWhileStreaming() {
					m.resetInput()
				}
				if m.shouldFocusTextArea() {
					m.Chat.TextArea.Focus()
				}
				m.syncSessionDraft()
			} else if m.ActiveOverlay == overlaySelector && m.Selector.ActiveTab == 1 && len(m.Selector.Tabs) > 0 {
				m = m.refreshHistorySelectorItems()
			}
			return m, saveConversationCmd(targetSess), true
		}

		if msg.event.Kind == types.EventToolConfirm && isActive {
			m.ConfirmRequest = msg.event.Confirm
			if m.ActiveOverlay == overlayBtw {
				m.Btw.RestoreAfterConfirm = true
			}
			m.ActiveOverlay = overlayConfirm
			m.Chat.TextArea.Blur()
			m.syncViewportFromDirty(m.streamingTailIndex(targetSess))
			if m.Chat.AutoScroll {
				m.Chat.Viewport.GotoBottom()
			}
			return m, listenForEvents(msg.sessID, msg.sub), true
		}

		thinkingChanged := false
		if msg.event.Kind == types.EventThinking && isActive {
			if m.State != stateThinking {
				m.State = stateThinking
				m.Chat.StateStartTime = time.Now()
				thinkingChanged = true
			}
			if msg.event.Content != "" && m.StatusText != msg.event.Content {
				m.Chat.StateStartTime = time.Now()
				m.StatusText = msg.event.Content
				thinkingChanged = true
			}
		}

		if msg.event.Kind == types.EventToolCallDelta && isActive {
			m.State = stateThinking
			m.Chat.StateStartTime = time.Now()
			if msg.event.ToolName != "" {
				m.StatusText = fmt.Sprintf("Calling %s", msg.event.ToolName)
			} else {
				m.StatusText = "Preparing tool"
			}
			tailIdx := m.streamingTailIndex(targetSess)
			if m.isTailOffScreen(tailIdx) {
				m.markViewportDirty(tailIdx)
			} else {
				m.syncViewport(tailIdx)
				if m.Chat.AutoScroll {
					m.Chat.Viewport.GotoBottom()
				}
			}
		}

		if msg.event.Kind == types.EventToolOutputChunk && isActive {
			m.State = stateThinking
			tailIdx := m.streamingTailIndex(targetSess)
			if m.isTailOffScreen(tailIdx) {
				m.markViewportDirty(tailIdx)
			} else {
				m.syncViewport(tailIdx)
				if m.Chat.AutoScroll {
					m.Chat.Viewport.GotoBottom()
				}
			}
		}

		if msg.event.Kind == types.EventToolCall && isActive {
			m.State = stateThinking
			m.Chat.StateStartTime = time.Now()
			if msg.event.ToolName != "" {
				m.StatusText = fmt.Sprintf("Running %s", msg.event.ToolName)
			} else {
				m.StatusText = "Running tool"
			}
		}

		if msg.event.Kind == types.EventToolResult && isActive {
			m.State = stateThinking
			m.Chat.StateStartTime = time.Now()
			m.StatusText = "Processing"
		}

		var renderCmd tea.Cmd
		if msg.event.Kind == types.EventChunk && msg.event.Content != "" {
			if isActive {
				if m.State != stateGenerating {
					m.State = stateGenerating
					m.Chat.StateStartTime = time.Now()
					m.StatusText = "Generating"
				}
				msgs := targetSess.GetMessages()
				aiIdx := max(0, len(msgs)-1)
				if m.isTailOffScreen(aiIdx) {
					m.markViewportDirty(aiIdx)
				} else if !m.Chat.IsAIRendering {
					m.Chat.IsAIRendering = true
					m.Chat.PendingAIRender = false
					viewportWidth := max(10, m.Chat.Viewport.Width)
					latestContent := ""
					if aiIdx < len(msgs) {
						latestContent = msgs[aiIdx].Content
					}
					renderCmd = renderAIMessageCmd(msg.sessID, aiIdx, latestContent, viewportWidth)
				} else {
					m.Chat.PendingAIRender = true
				}
			}
		}

		if isActive && (msg.event.Kind == types.EventToolCall || msg.event.Kind == types.EventToolResult || thinkingChanged) {
			tailIdx := len(targetSess.GetMessages())
			if msg.event.Kind == types.EventToolCall || msg.event.Kind == types.EventToolResult {
				tailIdx = m.streamingTailIndex(targetSess)
			}
			if m.isTailOffScreen(tailIdx) {
				m.markViewportDirty(tailIdx)
			} else {
				m.syncViewport(tailIdx)
				if m.Chat.AutoScroll {
					m.Chat.Viewport.GotoBottom()
				}
			}
		}

		var extraCmds []tea.Cmd
		extraCmds = append(extraCmds, listenForEvents(msg.sessID, msg.sub))
		if renderCmd != nil {
			extraCmds = append(extraCmds, renderCmd)
		}
		if isActive && (msg.event.Kind == types.EventToolCall || msg.event.Kind == types.EventToolResult) {
			extraCmds = append(extraCmds, m.updateTokenCountCmd())
		}
		if isActive && msg.event.Kind == types.EventToolResult && m.KittyImage && !m.Chat.ViewportDirty {
			extraCmds = append(extraCmds, m.renderUncachedMediaCmd())
		}

		return m, tea.Batch(extraCmds...), true

	case sessionFinishedMsg:
		targetSess := m.getSessionByID(msg.sessID)
		if targetSess == nil {
			return m, nil, true
		}
		targetSess.Cancel()
		delete(m.Chat.SessionSubs, targetSess.GetID())

		messages := targetSess.GetMessages()
		if len(messages) > 0 && messages[len(messages)-1].Type == types.AIMessage && messages[len(messages)-1].Content == "" {
			targetSess.DeleteMessages([]int{len(messages) - 1})
		}

		isActive := m.Session != nil && targetSess.GetID() == m.Session.GetID()
		if !isActive || !m.Chat.IsStreaming {
			if !isActive {
				return m.finishBackgroundSession(targetSess)
			}
			return m, saveConversationCmd(targetSess), true
		}

		m.Chat.IsStreaming = false
		m.State = stateIdle
		if m.ActiveOverlay == overlayConfirm {
			m.ActiveOverlay = overlayNone
		}
		m.ConfirmRequest = nil
		if m.ActiveOverlay == overlayNone {
			m.Chat.TextArea.Focus()
		}

		m.Chat.EventSub = nil
		if !m.canInputWhileStreaming() {
			m.resetInput()
		}
		m.StatusText = ""
		m = m.updateLayout()
		m.syncSessionDraft()

		if q := m.currentQueuedPrompts(); !m.Chat.LastInteractionFailed && len(q) > 0 {
			nextInput := q[0]
			m.setQueuedPrompts(q[1:])
			nextModel, nextCmd := m.submitInput(nextInput, false)
			if updated, ok := nextModel.(Model); ok && updated.ActiveOverlay == overlaySelector && updated.Selector.Tag == queueSelectorTag {
				updated = updated.refreshQueueSelector()
				nextModel = updated
			}
			return nextModel, tea.Batch(saveConversationCmd(targetSess), nextCmd, m.renderUncachedCmd()), true
		}

		var cmds []tea.Cmd
		if saveCmd := saveConversationCmd(targetSess); saveCmd != nil {
			cmds = append(cmds, saveCmd)
		} else {
			targetSess.ReleaseMemory()
		}
		cmds = append(cmds, m.Chat.Spinner.Tick, m.renderUncachedCmd())
		if !m.Chat.LastInteractionFailed {
			cmds = append(cmds, m.updateTokenCountCmd())
		}
		if m.ActiveOverlay == overlayNone && m.shouldFocusTextArea() {
			cmds = append(cmds, textarea.Blink)
		}

		newModel, renderCmd := m.finalizeAIMessageRender(msg.sessID)
		if renderCmd != nil {
			cmds = append(cmds, renderCmd)
		}
		return newModel, tea.Batch(cmds...), true

	case errorMsg:
		targetSess := m.getSessionByID(msg.sessID)
		if targetSess == nil {
			return m, nil, true
		}
		targetSess.Cancel()
		delete(m.Chat.SessionSubs, targetSess.GetID())

		errorContent := fmt.Sprintf("\n**Error:**\n```\n%v\n```\n", msg.error)
		messages := targetSess.GetMessages()
		if len(messages) > 0 {
			lastMsg := messages[len(messages)-1]
			if lastMsg.Type == types.AIMessage && strings.TrimSpace(lastMsg.Content) != "" {
				targetSess.AddMessages(types.Message{Type: types.CommandErrorResultMessage, Content: errorContent})
			} else {
				lastMsg.Content = errorContent
				lastMsg.Type = types.CommandErrorResultMessage
				targetSess.ReplaceLastMessage(lastMsg)
			}
		}

		if m.Session != nil && targetSess.GetID() == m.Session.GetID() {
			m.Chat.IsStreaming = false
			m.Chat.IsAIRendering = false
			m.Chat.PendingAIRender = false
			m.Chat.LastInteractionFailed = true
			m.State = stateIdle
			m.syncViewportFromDirty(max(0, len(messages)-2))
			if m.Chat.AutoScroll {
				m.Chat.Viewport.GotoBottom()
			}
			m.Chat.EventSub = nil
			if !m.canInputWhileStreaming() {
				m.resetInput()
			}
			if m.shouldFocusTextArea() {
				m.Chat.TextArea.Focus()
			}
			m.syncSessionDraft()
		}
		return m, saveConversationCmd(targetSess), true

	case tokenCountResultMsg:
		if m.Session != nil && m.Session.GetID() == msg.sessID {
			m.TokenCount = msg.count
		}
		return m, nil, true
	}

	return m, nil, false
}

func (m Model) finishBackgroundSession(targetSess engine.EngineSession) (tea.Model, tea.Cmd, bool) {
	msgs := targetSess.GetMessages()
	lastFailed := len(msgs) > 0 && (msgs[len(msgs)-1].Type == types.CommandErrorResultMessage || msgs[len(msgs)-1].Type == types.InterruptedMessage)

	if !lastFailed {
		for q := targetSess.GetQueuedPrompts(); len(q) > 0; q = targetSess.GetQueuedPrompts() {
			nextInput := q[0]
			targetSess.SetQueuedPrompts(q[1:])
			if strings.TrimSpace(nextInput) == "" {
				continue
			}
			if !commands.IsCommand(nextInput) {
				var cmds []tea.Cmd
				if !targetSess.IsTitleGenerated() {
					cmds = append(cmds, generateTitleCmd(targetSess, nextInput))
				}
				eventChan, err := targetSess.Submit(context.Background(), nextInput)
				if err != nil {
					targetSess.AddMessages(types.Message{
						Type:    types.CommandErrorResultMessage,
						Content: err.Error(),
					})
					break
				}
				if m.Chat.SessionSubs == nil {
					m.Chat.SessionSubs = make(map[string]<-chan types.SessionEvent)
				}
				m.Chat.SessionSubs[targetSess.GetID()] = eventChan
				cmds = append(cmds, listenForEvents(targetSess.GetID(), eventChan))
				return m, tea.Batch(cmds...), true
			}

			cmdOut, _ := targetSess.ExecuteCommand(nextInput)
			if cmdOut.SubmitPrompt != "" {
				var cmds []tea.Cmd
				if !targetSess.IsTitleGenerated() {
					cmds = append(cmds, generateTitleCmd(targetSess, cmdOut.SubmitPrompt))
				}
				eventChan, err := targetSess.Submit(context.Background(), cmdOut.SubmitPrompt)
				if err != nil {
					targetSess.AddMessages(types.Message{
						Type:    types.CommandErrorResultMessage,
						Content: err.Error(),
					})
					break
				}
				if m.Chat.SessionSubs == nil {
					m.Chat.SessionSubs = make(map[string]<-chan types.SessionEvent)
				}
				m.Chat.SessionSubs[targetSess.GetID()] = eventChan
				cmds = append(cmds, listenForEvents(targetSess.GetID(), eventChan))
				return m, tea.Batch(cmds...), true
			}
		}
	}

	if m.ActiveOverlay == overlaySelector && m.Selector.ActiveTab == 1 && len(m.Selector.Tabs) > 0 {
		m = m.refreshHistorySelectorItems()
	}
	if cmd := m.retireSessionCmd(targetSess); cmd != nil {
		return m, cmd, true
	}
	return m, nil, true
}
