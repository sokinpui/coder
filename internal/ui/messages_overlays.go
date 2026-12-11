package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/types"
)

func (m Model) handleOverlayMessage(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case btwStreamChunkMsg:
		if !m.Btw.Active || msg.sub != m.Btw.StreamSub {
			return m, nil, true
		}
		if msg.chunk.Error != nil {
			if m.Btw.CancelFunc != nil {
				m.Btw.CancelFunc()
				m.Btw.CancelFunc = nil
			}
			m.Btw.StreamSub = nil
			m.Btw.IsStreaming = false
			m.Btw.StatusText = ""
			m.Btw.Messages = append(m.Btw.Messages, types.Message{
				Type:    types.CommandErrorResultMessage,
				Content: fmt.Sprintf("Error: %v", msg.chunk.Error),
			})
			m.Btw.refreshViewport(m.Chat.Spinner.View())
			return m, nil, true
		}
		if msg.chunk.ReasoningContent != "" {
			m.Btw.StatusText = "Thinking"
		}
		if msg.chunk.Content != "" {
			m.Btw.StatusText = "Generating"
			if n := len(m.Btw.Messages); n > 0 && m.Btw.Messages[n-1].Type == types.AIMessage {
				m.Btw.Messages[n-1].Content += msg.chunk.Content
			} else {
				m.Btw.Messages = append(m.Btw.Messages, types.Message{
					Type:    types.AIMessage,
					Content: msg.chunk.Content,
				})
			}
			m.Btw.refreshViewport(m.Chat.Spinner.View())
		}
		return m, listenForBtwChunks(msg.sub), true

	case btwStreamFinishedMsg:
		if !m.Btw.Active || msg.sub != m.Btw.StreamSub {
			return m, nil, true
		}
		if m.Btw.CancelFunc != nil {
			m.Btw.CancelFunc()
			m.Btw.CancelFunc = nil
		}
		m.Btw.StreamSub = nil
		m.Btw.IsStreaming = false
		m.Btw.StatusText = ""
		m.Btw.refreshViewport(m.Chat.Spinner.View())
		return m, nil, true

	case btwPasteResultMsg:
		if !m.Btw.Active || m.ActiveOverlay != overlayBtw {
			return m, nil, true
		}
		if msg.err != nil {
			m.StatusBarMessage = fmt.Sprintf("Paste error: %v", msg.err)
			return m, clearStatusBarCmd(), true
		}
		m.Btw.Input.InsertString(CleanSGRLeakedText(msg.content))
		m.Btw.layout(m.Width, m.Height)
		return m, nil, true

	case commandPalettePasteResultMsg:
		if m.ActiveOverlay != overlayCommandPalette {
			return m, nil, true
		}
		if msg.err != nil {
			m.StatusBarMessage = fmt.Sprintf("Paste error: %v", msg.err)
			return m, clearStatusBarCmd(), true
		}
		pasted := strings.ReplaceAll(strings.ReplaceAll(msg.content, "\r\n", " "), "\n", " ")
		pasted = strings.ReplaceAll(pasted, "\r", " ")
		var cmd tea.Cmd
		m.CommandPalette.Input, cmd = m.CommandPalette.Input.Update(tea.PasteMsg{
			Content: pasted,
		})
		if cleaned := CleanSGRLeakedText(m.CommandPalette.Input.Value()); cleaned != m.CommandPalette.Input.Value() {
			m.CommandPalette.Input.SetValue(cleaned)
		}
		m.CommandPalette.updateSuggestions(m)
		return m, cmd, true
	}

	return m, nil, false
}
