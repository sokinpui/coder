package ui

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/types"
)

func (m Model) handleProcessMessage(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case editorFinishedMsg:
		if msg.err != nil {
			errorContent := fmt.Sprintf("\n**Editor Error:**\n```\n%v\n```\n", msg.err)
			m.Session.AddMessages(types.Message{Type: types.CommandErrorResultMessage, Content: errorContent})
			m.syncViewport(0)
			m.Chat.Viewport.GotoBottom()
			m.Chat.EditingMessageIndex = -1
			return m, nil, true
		}

		if m.Chat.EditingMessageIndex != -1 {
			if msg.content != msg.originalContent {
				if err := m.Session.EditMessage(m.Chat.EditingMessageIndex, msg.content); err != nil {
					errorContent := fmt.Sprintf("\n**Editor Error:**\n```\nFailed to apply edit: %v\n```\n", err)
					m.Session.AddMessages(types.Message{Type: types.CommandErrorResultMessage, Content: errorContent})
				}
			}

			var cmd tea.Cmd
			if m.Chat.IsStreaming {
				messages := m.Session.GetMessages()
				if len(messages) > 0 && messages[len(messages)-1].Type == types.AIMessage && messages[len(messages)-1].Content == "" {
					m.State = stateAsking
				} else {
					m.State = stateGenerating
				}
				cmd = m.Chat.Spinner.Tick
			} else {
				m.State = stateIdle
				cmd = textarea.Blink
			}

			m.syncViewport(0)
			m.Chat.Viewport.GotoBottom()

			m.Chat.EditingMessageIndex = -1
			return m, tea.Batch(cmd, m.updateTokenCountCmd(), m.renderUncachedCmd()), true
		}

		if msg.content != msg.originalContent {
			if m.Chat.IsStreaming {
				if m.canInputWhileStreaming() && strings.TrimSpace(msg.content) != "" {
					m.enqueuePrompt(msg.content)
					m.Chat.TextArea.Reset()
					m = m.updateLayout()
				}
				m.Chat.TextArea.Focus()
				return m, textarea.Blink, true
			}
			m.Chat.TextArea.SetValue(msg.content)
			m.Chat.TextArea.CursorEnd()
			model, cmd := m.handleSubmit()
			return model, cmd, true
		}

		m.Chat.TextArea.SetValue(msg.originalContent)
		if m.shouldFocusTextArea() {
			m.Chat.TextArea.Focus()
		}
		return m, textarea.Blink, true

	case fileEditorFinishedMsg:
		if msg.err != nil {
			errorContent := fmt.Sprintf("\n**Editor Error:**\n```\n%v\n```\n", msg.err)
			m.Session.AddMessages(types.Message{Type: types.CommandErrorResultMessage, Content: errorContent})
			m.syncViewport(0)
			m.Chat.Viewport.GotoBottom()
			return m, nil, true
		}
		if m.State == stateIdle {
			m.Chat.TextArea.Focus()
			return m, textarea.Blink, true
		}
		return m, nil, true

	case shellFinishedMsg:
		if msg.cmdStr != "" {
			resType := types.ShellCmdResultMessage
			content := msg.output
			if msg.err != nil && content == "" {
				resType = types.CommandErrorResultMessage
				content = fmt.Sprintf("Command failed: %v", msg.err)
			} else if content == "" {
				content = "Command completed with no output."
			}
			groupID := ""
			currMsgs := m.Session.GetMessages()
			if len(currMsgs) > 0 && currMsgs[len(currMsgs)-1].Type == types.ShellCmdMessage {
				groupID = currMsgs[len(currMsgs)-1].GroupID
			}
			m.Session.AddMessages(types.Message{
				GroupID: groupID,
				Type:    resType,
				Content: content,
			})
		}
		m.State = stateIdle
		m.Chat.TextArea.Focus()
		m.syncViewportFromDirty(max(0, len(m.Session.GetMessages())-2))
		m.Chat.Viewport.GotoBottom()
		return m, tea.Batch(textarea.Blink, m.updateTokenCountCmd()), true
	}

	return m, nil, false
}
