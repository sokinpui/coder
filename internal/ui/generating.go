package ui

import (
	"strings"
	"time"

	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/commands"
	"github.com/sokinpui/coder/internal/types"

	tea "charm.land/bubbletea/v2"
)

func (m Model) startGenerationEvents(eventChan <-chan types.SessionEvent) (Model, tea.Cmd) {
	m.State = stateAsking
	m.Chat.StateStartTime = time.Now()
	m.Chat.IsStreaming = true
	m.Chat.IsAIRendering = false
	m.Chat.PendingAIRender = false
	m.Chat.EventSub = eventChan
	if m.Chat.SessionSubs == nil {
		m.Chat.SessionSubs = make(map[string]<-chan types.SessionEvent)
	}
	m.Chat.SessionSubs[m.Session.GetID()] = eventChan
	m.Chat.AutoScroll = true
	var focusCmd tea.Cmd
	if m.shouldFocusTextArea() {
		focusCmd = m.Chat.TextArea.Focus()
	} else {
		m.Chat.TextArea.Blur()
	}
	m = m.updateLayout()

	m.Chat.LastInteractionFailed = false

	messages := m.Session.GetMessages()
	if len(messages) > 0 {
		delete(m.Chat.RenderCache, len(messages)-1)
	}

	m.syncViewportFromDirty(max(0, len(messages)-2))
	m.Chat.Viewport.GotoBottom()

	cmds := []tea.Cmd{
		listenForEvents(m.Session.GetID(), m.Chat.EventSub),
		m.Chat.Spinner.Tick,
		m.renderUncachedCmd(),
		m.updateTokenCountCmd(),
	}
	if focusCmd != nil {
		cmds = append(cmds, focusCmd)
	}
	return m, tea.Batch(cmds...)
}

func (m Model) cancelGeneration() (Model, tea.Cmd) {
	if m.Chat.CompactCancel != nil {
		m.Chat.CompactCancel()
		m.Chat.CompactCancel = nil
		m.State = stateIdle
		m.StatusText = ""
		m.StatusBarMessage = "Compaction cancelled."
		blinkCmd := m.Chat.TextArea.Focus()
		m.syncViewportFromDirty(max(0, len(m.Session.GetMessages())-1))
		return m, tea.Batch(clearStatusBarCmd(), blinkCmd)
	}
	if m.ConfirmRequest != nil {
		if approver, ok := m.Session.(engine.ToolApprover); ok {
			_ = approver.RespondToolConfirmation(m.ConfirmRequest.CallID, types.ToolConfirmResponse{Approved: false})
		}
		m.ConfirmRequest = nil
	}
	if m.Btw.Active {
		m.Btw.reset()
	}
	m.ActiveOverlay = overlayNone
	m.Session.Cancel()
	m.Chat.IsStreaming = false
	m.Chat.IsAIRendering = false
	m.Chat.PendingAIRender = false
	m.Chat.EventSub = nil
	if m.Session != nil {
		delete(m.Chat.SessionSubs, m.Session.GetID())
	}
	m.Chat.LastInteractionFailed = true
	m.StatusText = ""
	m.State = stateIdle

	messages := m.Session.GetMessages()
	if len(messages) > 0 {
		lastMsg := messages[len(messages)-1]
		if lastMsg.Type == types.AIMessage && strings.TrimSpace(lastMsg.Content) != "" {
			m.Session.AddMessages(types.Message{Type: types.InterruptedMessage, Content: "Interrupted by user."})
		} else if lastMsg.Type == types.AIMessage {
			lastMsg.Content = "Interrupted by user."
			lastMsg.Type = types.InterruptedMessage
			m.Session.ReplaceLastMessage(lastMsg)
		} else {
			m.Session.AddMessages(types.Message{Type: types.InterruptedMessage, Content: "Interrupted by user."})
		}
	}

	blinkCmd := m.Chat.TextArea.Focus()
	m.syncSessionDraft()
	m.syncViewportFromDirty(max(0, len(m.Session.GetMessages())-2))
	m.Chat.Viewport.GotoBottom()
	m = m.updateLayout()
	return m, tea.Batch(blinkCmd, m.updateTokenCountCmd(), m.renderUncachedCmd(), saveConversationCmd(m.Session))
}

func (m Model) handleKeyPressGenerating(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	keyStr := msg.String()
	km := m.Keymap()

	switch keyStr {
	case "ctrl+c":
		newModel, cmd := m.cancelGeneration()
		return newModel, cmd, true
	case "ctrl+n":
		newModel, cmd := m.newSession("")
		newModel.State = stateIdle
		return newModel, cmd, true
	case "esc":
		newModel, cmd := m.openAtomicMsgMode()
		return newModel, cmd, true
	}

	if m.canInputWhileStreaming() && keyStr == "enter" {
		input := m.Chat.TextArea.Value()
		if commands.IsCommand(input) {
			input = completeCommandInput(input, m.AvailableCommands)
			if cmdName, args, isCmd := commands.ParseCommand(input); isCmd && cmdName == "queue" {
				_ = args
				m.resetInput()
				m = m.updateLayout()
				newModel, cmd := m.openQueueSelector()
				return newModel, cmd, true
			} else if isCmd && cmdName == "btw" {
				m.resetInput()
				m = m.updateLayout()
				newModel, cmd, _ := m.openBtwOverlay(args)
				return newModel, cmd, true
			}
			m.enqueuePrompt(input)
			m.resetInput()
			m = m.updateLayout()
			return m, nil, true
		}
		return m, nil, false
	}

	if keyStr == km.Msg || keyStr == "esc" {
		newModel, cmd := m.openAtomicMsgMode()
		return newModel, cmd, true
	}

	switch keyStr {
	case km.New:
		newModel, cmd := m.newSession("")
		newModel.State = stateIdle
		return newModel, cmd, true
	case km.Branch:
		model, cmd := m.openAtomicMsgMode()
		return model, cmd, true
	case km.History:
		newModel, cmd := m.openHistorySelector(0)
		return newModel, cmd, true
	}

	if m.canInputWhileStreaming() {
		switch keyStr {
		case km.Submit:
			input := m.Chat.TextArea.Value()
			if strings.TrimSpace(input) == "" {
				return m, nil, true
			}
			if commands.IsCommand(input) {
				input = completeCommandInput(input, m.AvailableCommands)
			}
			if cmdName, args, isCmd := commands.ParseCommand(input); isCmd && cmdName == "queue" {
				m.resetInput()
				m = m.updateLayout()
				newModel, cmd := m.openQueueSelector()
				return newModel, cmd, true
			} else if isCmd && cmdName == "btw" {
				m.resetInput()
				m = m.updateLayout()
				newModel, cmd, _ := m.openBtwOverlay(args)
				return newModel, cmd, true
			}
			m.enqueuePrompt(input)
			m.resetInput()
			m = m.updateLayout()
			return m, nil, true
		case km.Editor:
			if m.Chat.TextArea.Focused() {
				return m, editInEditorCmd(m.Chat.TextArea.Value()), true
			}
		case km.Paste:
			m.Chat.IsPastingImage = true
			return m, tea.Batch(
				HandlePasteCmd(m.Session.GetConfig(), m.KittyImage, m.Chat.Viewport.Width),
				m.Chat.Spinner.Tick,
			), true
		}
		return m, nil, false
	}

	return m, nil, true
}
