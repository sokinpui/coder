package ui

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/types"
)

func (m Model) handleSessionMessage(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case historyListResultMsg:
		if msg.err != nil {
			m.StatusBarMessage = fmt.Sprintf("Error loading history: %v", msg.err)
			if m.ActiveOverlay == overlaySelector {
				m.ActiveOverlay = overlayNone
			}
			if m.State == stateIdle && m.ActiveOverlay == overlayNone {
				m.Chat.TextArea.Focus()
			}
			return m, tea.Batch(clearStatusBarCmd(), textarea.Blink), true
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

		if m.ActiveOverlay == overlaySelector && m.Selector.ActiveTab == 0 {
			m.Selector.SetItems(selectorItems)
			currentFilename := m.Session.GetHistoryFilename()
			if currentFilename != "" {
				for i, item := range selectorItems {
					if item.ID == currentFilename {
						m.Selector.Cursor = i
						break
					}
				}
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
					if m.shouldFocusTextArea() {
						m.Chat.TextArea.Focus()
					}
					m = m.updateLayout()
					return m, textarea.Blink, true
				}
				m.Session.AddMessages(
					types.Message{Type: types.CommandErrorResultMessage, Content: fmt.Sprintf("Compaction failed: %v", msg.err)},
				)
				m.syncViewport(0)
				m.Chat.Viewport.GotoBottom()
				m.Chat.TextArea.Focus()
				m = m.updateLayout()
				return m, tea.Batch(m.updateTokenCountCmd(), m.renderUncachedCmd(), textarea.Blink), true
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
			m.Chat.TextArea.Focus()
			m = m.updateLayout()
			m.syncViewport(0)
			m.Chat.Viewport.GotoBottom()
			return m, tea.Batch(clearStatusBarCmd(), m.updateTokenCountCmd(), m.renderUncachedCmd(), textarea.Blink, m.retireSessionCmd(oldSess)), true
		}
		return m, nil, true

	case conversationLoadedMsg:
		if msg.err != nil {
			m.StatusBarMessage = fmt.Sprintf("Error loading conversation: %v", msg.err)
			m.ActiveOverlay = overlayNone
			if m.State == stateIdle {
				m.Chat.TextArea.Focus()
			}
			return m, tea.Batch(clearStatusBarCmd(), textarea.Blink), true
		}

		m.syncSessionDraft()
		oldSess := m.Session

		m.ActiveOverlay = overlayNone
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

		if m.Session.IsStreaming() {
			messages := m.Session.GetMessages()
			if len(messages) > 0 && messages[len(messages)-1].Type == types.AIMessage && messages[len(messages)-1].Content != "" {
				m.State = stateGenerating
			} else {
				m.State = stateAsking
			}
			m.Chat.IsStreaming = true
			if m.shouldFocusTextArea() {
				m.Chat.TextArea.Focus()
			} else {
				m.Chat.TextArea.Blur()
			}
		} else {
			m.State = stateIdle
			m.Chat.IsStreaming = false
			m.Chat.IsAIRendering = false
			m.Chat.PendingAIRender = false
			m.Chat.TextArea.Focus()
		}

		m.Chat.LastInteractionFailed = false
		m = m.restoreSessionDraft()
		m = m.updateLayout()
		m.syncViewport(0)
		m.Chat.Viewport.GotoBottom()
		var cmds []tea.Cmd
		cmds = append(cmds, textarea.Blink, m.updateTokenCountCmd(), m.renderUncachedCmd())
		if oldSess != nil && oldSess.GetID() != msg.sess.GetID() {
			cmds = append(cmds, m.retireSessionCmd(oldSess))
		}
		return m, tea.Batch(cmds...), true

	case switchActiveSessionMsg:
		m.syncSessionDraft()
		oldSess := m.Session
		m.ActiveOverlay = overlayNone
		m.Session = msg.sess
		m.Chat.EventSub = m.Chat.SessionSubs[msg.sess.GetID()]
		m.syncActiveQueue()
		m.ClearCache()
		m.AvailableCommands = msg.sess.GetSupportedCommands()
		m.CommandDescriptions = msg.sess.GetCommandDescriptions()
		sort.Strings(m.AvailableCommands)
		if m.Session.IsStreaming() {
			messages := m.Session.GetMessages()
			if len(messages) > 0 && messages[len(messages)-1].Type == types.AIMessage && messages[len(messages)-1].Content != "" {
				m.State = stateGenerating
			} else {
				m.State = stateAsking
			}
			m.Chat.IsStreaming = true
			if m.shouldFocusTextArea() {
				m.Chat.TextArea.Focus()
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
			m.Chat.TextArea.Focus()
		}
		m.Chat.LastInteractionFailed = false
		m = m.restoreSessionDraft()
		m = m.updateLayout()
		m.syncViewport(0)
		m.Chat.Viewport.GotoBottom()
		var cmds []tea.Cmd
		cmds = append(cmds, textarea.Blink, m.updateTokenCountCmd(), m.renderUncachedCmd())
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
		if m.ActiveOverlay == overlaySelector && m.Selector.ActiveTab == 1 && len(m.Selector.Tabs) > 0 {
			m = m.refreshHistorySelectorItems()
		}
		return m, nil, true
	}

	return m, nil, false
}
