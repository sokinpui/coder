package ui

import (
	"context"
	"errors"
	"fmt"
	"sort"

	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/types"
)

func (m Model) handleSessionMessage(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case historyListResultMsg:
		if msg.err != nil {
			m.StatusBarMessage = fmt.Sprintf("Error loading history: %v", msg.err)
			var blinkCmd tea.Cmd
			if m.ActiveOverlay == overlaySelector && m.Selector.Tag == "history" {
				blinkCmd = m.popOverlay()
			}
			return m, tea.Batch(clearStatusBarCmd(), blinkCmd), true
		}

		var selectorItems []SelectorItem
		for _, item := range msg.items {
			dateStr := ""
			displayTime := item.ModifiedAt
			if displayTime.IsZero() {
				displayTime = item.CreatedAt
			}
			if !displayTime.IsZero() {
				dateStr = fmt.Sprintf(" (%s)", displayTime.Format("2006-01-02 15:04"))
			}
			selectorItems = append(selectorItems, SelectorItem{
				ID:          item.Filename,
				Title:       item.Title,
				Description: dateStr,
				Data:        item,
			})
		}

		applyHistoryItems := func(sel *SelectorModel) {
			sel.SetItems(selectorItems)
			currentFilename := m.Session.GetHistoryFilename()
			if currentFilename != "" {
				for i, item := range selectorItems {
					if item.ID == currentFilename {
						sel.Cursor = i
						break
					}
				}
			}
		}
		if m.ActiveOverlay == overlaySelector && m.Selector.ActiveTab == 0 && len(m.Selector.Tabs) > 0 {
			applyHistoryItems(&m.Selector)
		}
		for i := range m.OverlayStack {
			frame := &m.OverlayStack[i]
			if frame.mode == overlaySelector && frame.selector != nil && frame.selector.ActiveTab == 0 && len(frame.selector.Tabs) > 0 {
				applyHistoryItems(frame.selector)
			}
		}
		return m, nil, true

	case conversationCompactedMsg:
		targetSess := m.getSessionByID(msg.sessID)
		if targetSess == nil {
			return m, nil, true
		}
		isActive := m.Session != nil && targetSess.GetID() == m.Session.GetID()
		if isActive {
			m.Chat.CompactCancel = nil
			m.State = stateIdle
			m.StatusText = ""
			if msg.err != nil {
				if errors.Is(msg.err, context.Canceled) {
					var blinkCmd tea.Cmd
					if m.shouldFocusTextArea() {
						blinkCmd = m.Chat.TextArea.Focus()
					}
					m = m.updateLayout()
					return m, blinkCmd, true
				}
				m.Session.AddMessages(
					types.Message{Type: types.CommandErrorResultMessage, Content: fmt.Sprintf("Compaction failed: %v", msg.err)},
				)
				m.syncViewport(0)
				m.Chat.Viewport.GotoBottom()
				blinkCmd := m.Chat.TextArea.Focus()
				m = m.updateLayout()
				return m, tea.Batch(m.updateTokenCountCmd(), m.renderUncachedCmd(), blinkCmd), true
			}

			m.syncSessionDraft()
			oldSess := m.Session
			var oldQueue []string
			var oldDraft string
			if oldSess != nil {
				oldQueue = oldSess.GetQueuedPrompts()
				oldSess.SetQueuedPrompts(nil)
				oldDraft = oldSess.GetDraftInput()
				oldSess.SetDraftInput("")
			}
			m.Session = msg.newSess
			m.Chat.EventSub = nil
			m.ClearCache()
			m.setQueuedPrompts(oldQueue)
			m.addActiveSession(msg.newSess)
			m.AvailableCommands = msg.newSess.GetSupportedCommands()
			m.CommandDescriptions = msg.newSess.GetCommandDescriptions()
			sort.Strings(m.AvailableCommands)
			m.StatusBarMessage = "Branched to compacted session."
			msg.newSess.SetDraftInput(oldDraft)
			m = m.restoreSessionDraft()
			blinkCmd := m.Chat.TextArea.Focus()
			m = m.updateLayout()
			m.syncViewport(0)
			m.Chat.Viewport.GotoBottom()
			return m, tea.Batch(clearStatusBarCmd(), m.updateTokenCountCmd(), m.renderUncachedCmd(), blinkCmd, m.retireSessionCmd(oldSess)), true
		}
		return m, nil, true

	case conversationLoadedMsg:
		if msg.err != nil {
			m.StatusBarMessage = fmt.Sprintf("Error loading conversation: %v", msg.err)
			m.clearOverlays()
			var blinkCmd tea.Cmd
			if m.State == stateIdle {
				blinkCmd = m.Chat.TextArea.Focus()
			}
			return m, tea.Batch(clearStatusBarCmd(), blinkCmd), true
		}

		m.syncSessionDraft()
		oldSess := m.Session

		m.clearOverlays()
		m.Session = msg.sess
		m.Chat.EventSub = nil
		m.ClearCache()
		m.syncActiveQueue()
		m.addActiveSession(msg.sess)
		m.AvailableCommands = msg.sess.GetSupportedCommands()
		m.CommandDescriptions = msg.sess.GetCommandDescriptions()
		sort.Strings(m.AvailableCommands)

		welcome := types.Message{Type: types.InitMessage, Content: welcomeMessage}
		dirInfo := types.Message{Type: types.DirectoryMessage, Content: project.DirInfo()}
		m.Session.PrependMessages(welcome, dirInfo)

		var blinkCmd tea.Cmd
		if m.Session.IsStreaming() {
			messages := m.Session.GetMessages()
			if len(messages) > 0 && messages[len(messages)-1].Type == types.AIMessage && messages[len(messages)-1].Content != "" {
				m.State = stateGenerating
			} else {
				m.State = stateAsking
			}
			m.Chat.IsStreaming = true
			if m.shouldFocusTextArea() {
				blinkCmd = m.Chat.TextArea.Focus()
			} else {
				m.Chat.TextArea.Blur()
			}
		} else {
			m.State = stateIdle
			m.Chat.IsStreaming = false
			m.Chat.IsAIRendering = false
			m.Chat.PendingAIRender = false
			blinkCmd = m.Chat.TextArea.Focus()
		}

		m.Chat.LastInteractionFailed = false
		m = m.restoreSessionDraft()
		m = m.updateLayout()
		m.syncViewport(0)
		m.Chat.Viewport.GotoBottom()
		var cmds []tea.Cmd
		cmds = append(cmds, blinkCmd, m.updateTokenCountCmd(), m.renderUncachedCmd())
		if oldSess != nil && oldSess.GetID() != msg.sess.GetID() {
			cmds = append(cmds, m.retireSessionCmd(oldSess))
		}
		return m, tea.Batch(cmds...), true

	case switchActiveSessionMsg:
		m.syncSessionDraft()
		oldSess := m.Session
		m.clearOverlays()
		m.Session = msg.sess
		m.Chat.EventSub = m.Chat.SessionSubs[msg.sess.GetID()]
		m.syncActiveQueue()
		m.ClearCache()
		m.AvailableCommands = msg.sess.GetSupportedCommands()
		m.CommandDescriptions = msg.sess.GetCommandDescriptions()
		sort.Strings(m.AvailableCommands)
		var blinkCmd tea.Cmd
		if m.Session.IsStreaming() {
			messages := m.Session.GetMessages()
			if len(messages) > 0 && messages[len(messages)-1].Type == types.AIMessage && messages[len(messages)-1].Content != "" {
				m.State = stateGenerating
			} else {
				m.State = stateAsking
			}
			m.Chat.IsStreaming = true
			if m.shouldFocusTextArea() {
				blinkCmd = m.Chat.TextArea.Focus()
			} else {
				m.Chat.TextArea.Blur()
			}
		} else {
			m.State = stateIdle
			m.StatusText = ""
			m.Chat.IsStreaming = false
			m.Chat.IsAIRendering = false
			m.Chat.PendingAIRender = false
			m.Chat.EventSub = nil
			blinkCmd = m.Chat.TextArea.Focus()
		}
		m.Chat.LastInteractionFailed = false
		m = m.restoreSessionDraft()
		m = m.updateLayout()
		m.syncViewport(0)
		m.Chat.Viewport.GotoBottom()
		var cmds []tea.Cmd
		cmds = append(cmds, blinkCmd, m.updateTokenCountCmd(), m.renderUncachedCmd())
		if oldSess != nil && oldSess.GetID() != msg.sess.GetID() {
			cmds = append(cmds, m.retireSessionCmd(oldSess))
		}
		return m, tea.Batch(cmds...), true

	case sessionSavedMsg:
		if msg.err != nil {
			targetSess := m.getSessionByID(msg.sessID)
			if targetSess != nil && m.Session != nil && targetSess.GetID() == m.Session.GetID() {
				m.StatusBarMessage = fmt.Sprintf("Error saving conversation: %v", msg.err)
				return m, clearStatusBarCmd(), true
			}
			return m, nil, true
		}
		targetSess := m.getSessionByID(msg.sessID)
		if targetSess == nil {
			return m, nil, true
		}
		if !targetSess.IsStreaming() {
			targetSess.ReleaseMemory()
		}
		m = m.refreshHistorySelectorItems()
		return m, nil, true
	}

	return m, nil, false
}
