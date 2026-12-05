package ui

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/commands"
	"github.com/sokinpui/coder/internal/engine/pdf"
	"github.com/sokinpui/coder/internal/engine/source"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/types"
	"github.com/sokinpui/coder/internal/ui/markdown"
	"github.com/sokinpui/coder/pkg/pti"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
)

func (m Model) handleMessage(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	if newModel, cmd, handled := m.handleRenderMessage(msg); handled {
		return newModel, cmd, true
	}
	if newModel, cmd, handled := m.handleProcessMessage(msg); handled {
		return newModel, cmd, true
	}

	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		isDark := msg.IsDark()
		setDarkTheme(isDark)
		if markdown.SetDarkBackground(isDark) && !m.IsHibernated {
			m.ClearCache()
			if renderer, err := markdown.NewRenderer(m.Chat.Viewport.Width); err == nil {
				m.GlamourRenderer = renderer
			}
			m.syncViewport(0)
			return m, m.renderUncachedCmd(), true
		}
		return m, nil, true

	case modelsFetchedMsg:
		m.Chat.IsFetchingModels = false
		if msg.err != nil {
			if m.IsHibernated {
				m, _ = m.wakeFromHibernation()
			}
			m.Session.AddMessages(types.Message{
				Type:    types.CommandErrorResultMessage,
				Content: fmt.Sprintf("Failed to fetch models: %v", msg.err),
			})
			if m.ActiveOverlay == overlayNone {
				m.syncViewportFromDirty(max(0, len(m.Session.GetMessages())-1))
				m.Chat.Viewport.GotoBottom()
			}
			return m, nil, true
		}

		cfg := m.Session.GetConfig()
		cfg.AvailableModels = msg.models

		if len(msg.models) == 0 {
			if m.IsHibernated {
				m, _ = m.wakeFromHibernation()
			}
			m.Session.AddMessages(types.Message{
				Type:    types.CommandErrorResultMessage,
				Content: "Warning: Server returned no available models.",
			})
			if m.ActiveOverlay == overlayNone {
				m.syncViewportFromDirty(max(0, len(m.Session.GetMessages())-1))
				m.Chat.Viewport.GotoBottom()
			}
			return m, nil, true
		}

		// Validation
		hasError := false
		var errorStrings []string
		targetModel := cfg.Coder.ModelCode
		modelTypeLabel := m.Session.GetMode()
		if m.Session.Capabilities().Has(engine.CapToolLoop) {
			targetModel = cfg.Agent.ModelCode
		}
		if !slices.Contains(msg.models, targetModel) {
			errorStrings = append(errorStrings, fmt.Sprintf("Configured %s model '%s' is not in the available list.", modelTypeLabel, targetModel))
			hasError = true
		}
		if !slices.Contains(msg.models, cfg.Title.ModelCode) {
			errorStrings = append(errorStrings, fmt.Sprintf("Configured title model '%s' is not in the available list.", cfg.Title.ModelCode))
			hasError = true
		}

		if hasError {
			if m.IsHibernated {
				m, _ = m.wakeFromHibernation()
			}
			errorStrings = append(errorStrings, fmt.Sprintf("Available models: %v", msg.models))
			m.Session.AddMessages(types.Message{
				Type:    types.CommandErrorResultMessage,
				Content: strings.Join(errorStrings, "\n"),
			})
			if m.ActiveOverlay == overlayNone {
				m.syncViewportFromDirty(max(0, len(m.Session.GetMessages())-1))
				m.Chat.Viewport.GotoBottom()
			}
		}
		return m, nil, true

	case spinner.TickMsg:
		if !m.needsSpinner() {
			return m, nil, true
		}

		var spinnerCmd tea.Cmd
		m.Chat.Spinner, spinnerCmd = m.Chat.Spinner.Update(msg)
		if spinnerCmd == nil {
			return m, nil, true
		}
		switch m.State {
		case stateAsking, stateThinking:
			if !m.updateThinkingSpinnerLine() {
				tailIdx := len(m.Session.GetMessages())
				if m.isTailOffScreen(tailIdx) {
					m.markViewportDirty(tailIdx)
					return m, spinnerCmd, true
				}
				m.syncViewport(tailIdx)
			}
			if m.Chat.AutoScroll {
				m.Chat.Viewport.GotoBottom()
			}
		}
		return m, spinnerCmd, true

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
					m.Chat.TextArea.Reset()
				}
				if m.shouldFocusTextArea() {
					m.Chat.TextArea.Focus()
				}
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
			m.Chat.TextArea.Reset()
		}
		m.StatusText = ""
		m = m.updateLayout()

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

	case addFilesListResultMsg:
		if m.ActiveOverlay != overlaySelector || !m.Selector.IsLoading {
			return m, nil, true
		}

		m.Selector.IsLoading = false
		if len(msg.items) == 0 {
			m.ActiveOverlay = overlayNone
			m.StatusBarMessage = "No files or directories found."
			if m.State == stateIdle {
				m.Chat.TextArea.Focus()
			}
			return m, tea.Batch(clearStatusBarCmd(), textarea.Blink), true
		}

		var items []SelectorItem
		for _, p := range msg.items {
			items = append(items, SelectorItem{
				ID:    p,
				Title: p,
			})
		}
		return m, nil, true

	case conversationCompactedMsg:
		targetSess := m.getSessionByID(msg.sessID)
		if targetSess == nil {
			return m, nil, true
		}
		isActive := m.Session != nil && targetSess.GetID() == m.Session.GetID()
		if isActive {
			m.State = stateIdle
			m.StatusText = ""
			if msg.err != nil {
				m.Session.AddMessages(
					types.Message{Type: types.CommandErrorResultMessage, Content: fmt.Sprintf("Compaction failed: %v", msg.err)},
				)
				m.syncViewport(0)
				m.Chat.Viewport.GotoBottom()
				m.Chat.TextArea.Focus()
				m = m.updateLayout()
				return m, tea.Batch(m.updateTokenCountCmd(), m.renderUncachedCmd(), textarea.Blink), true
			}

			oldSess := m.Session
			var oldQueue []string
			if oldSess != nil {
				oldQueue = oldSess.GetQueuedPrompts()
				oldSess.SetQueuedPrompts(nil)
			}
			m.Session = msg.newSess
			m.IsHibernated = false
			m.Chat.EventSub = nil
			m.ClearCache()
			m.setQueuedPrompts(oldQueue)
			m.addActiveSession(msg.newSess)
			m.AvailableCommands = msg.newSess.GetSupportedCommands()
			m.CommandDescriptions = msg.newSess.GetCommandDescriptions()
			sort.Strings(m.AvailableCommands)
			m.StatusBarMessage = "Branched to compacted session."
			m.syncViewport(0)
			m.Chat.Viewport.GotoBottom()
			m.Chat.TextArea.Focus()
			m = m.updateLayout()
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

		oldSess := m.Session

		m.ActiveOverlay = overlayNone
		m.Session = msg.sess
		m.IsHibernated = false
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
		m.Chat.TextArea.Reset()
		m.Chat.TextArea.SetHeight(1)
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
		oldSess := m.Session
		m.ActiveOverlay = overlayNone
		m.Session = msg.sess
		m.IsHibernated = false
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
		m.Chat.TextArea.Reset()
		m.Chat.TextArea.SetHeight(1)
		m = m.updateLayout()
		m.syncViewport(0)
		m.Chat.Viewport.GotoBottom()
		var cmds []tea.Cmd
		cmds = append(cmds, textarea.Blink, m.updateTokenCountCmd(), m.renderUncachedCmd())
		if oldSess != nil && oldSess.GetID() != msg.sess.GetID() {
			cmds = append(cmds, m.retireSessionCmd(oldSess))
		}
		return m, tea.Batch(cmds...), true

	case titleGeneratedMsg:
		if msg.sessID != "" && (m.Session == nil || m.Session.GetID() != msg.sessID) {
			return m, nil, true
		}
		m.Chat.AnimatingTitle = true
		m.Chat.FullGeneratedTitle = msg.title
		m.Chat.DisplayedTitle = ""
		return m, animateTitleTick(), true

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

	case idleCheckTickMsg:
		if m.shouldHibernateForeground() {
			if m.Session.HasChatHistory() || m.Session.GetHistoryFilename() != "" {
				if err := m.Session.SaveConversation(); err == nil && m.Session.GetHistoryFilename() != "" {
					m = m.hibernateForegroundSession()
					return m, tea.Batch(idleCheckTickCmd(), releaseOSMemoryCmd()), true
				}
			} else {
				m.Session.ReleaseMemory()
				m.ClearCache()
				releaseGlobalCaches()
				return m, tea.Batch(idleCheckTickCmd(), releaseOSMemoryCmd()), true
			}
		}
		return m, idleCheckTickCmd(), true

	case osMemoryReleasedMsg:
		return m, nil, true

	case PasteResultMsg:
		m.Chat.IsPastingImage = false
		if msg.Err != nil {
			m.StatusBarMessage = fmt.Sprintf("Paste error: %v", msg.Err)
			return m, clearStatusBarCmd(), true
		}

		if msg.IsImage {
			if m.Chat.IsStreaming {
				m.StatusBarMessage = "Cannot attach image while agent is running."
				return m, clearStatusBarCmd(), true
			}
			m.Session.AddMessages(types.Message{
				Type:    types.ImageMessage,
				Content: msg.Content,
				Data:    msg.Data,
			})
			m.syncViewportFromDirty(max(0, len(m.Session.GetMessages())-1))
			m.Chat.Viewport.GotoBottom()
			return m, m.updateTokenCountCmd(), true
		} else {
			m.Chat.TextArea.InsertString(msg.Content)
		}
		return m, nil, false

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
		m.Btw.Input.InsertString(msg.content)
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

	case animateTitleTickMsg:
		if !m.Chat.AnimatingTitle {
			return m, nil, true
		}

		if len(m.Chat.DisplayedTitle) < len(m.Chat.FullGeneratedTitle) {
			// Use rune-safe slicing to handle multi-byte characters
			m.Chat.DisplayedTitle = string([]rune(m.Chat.FullGeneratedTitle)[:len([]rune(m.Chat.DisplayedTitle))+1])
			return m, animateTitleTick(), true
		}

		m.Chat.AnimatingTitle = false
		return m, nil, true

	case clearStatusBarMsg:
		m.StatusBarMessage = ""
		return m, nil, true

	case ctrlCTimeoutMsg:
		m.Chat.CtrlCPressed = false
		return m, nil, true

	case initialContextLoadedMsg:
		if msg.err != nil {
			errorContent := fmt.Sprintf("\n**Error loading initial context:**\n```\n%v\n```\n", msg.err)
			m.Session.AddMessages(types.Message{Type: types.CommandErrorResultMessage, Content: errorContent})
			if m.ActiveOverlay == overlayNone {
				m.syncViewport(0)
				m.Chat.Viewport.GotoBottom()
			}
			return m, nil, true
		}

		if m.Chat.AutoSubmitPending && m.Chat.TextArea.Value() != "" {
			m.Chat.AutoSubmitPending = false
			model, cmd := m.handleSubmit()
			return model, cmd, true
		}

		return m, tea.Batch(m.updateTokenCountCmd(), m.renderUncachedCmd()), true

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
				m.Chat.TextArea.Reset()
			}
			if m.shouldFocusTextArea() {
				m.Chat.TextArea.Focus()
			}
		}
		return m, saveConversationCmd(targetSess), true

	case tokenCountResultMsg:
		if m.Session != nil && m.Session.GetID() == msg.sessID {
			m.TokenCount = msg.count
		}
		return m, nil, true

	case tea.WindowSizeMsg:
		widthChanged := m.Width != msg.Width
		m.Height = msg.Height
		m.Width = msg.Width
		m.Chat.TextArea.SetWidth(max(1, msg.Width-TextAreaContainerStyle.GetHorizontalFrameSize()))
		m.Chat.Viewport.Width = max(1, msg.Width)
		m = m.updateLayout()
		m.Chat.TextArea.CursorEnd()

		m.Chat.CtrlCPressed = false

		if m.Btw.Active {
			if widthChanged {
				m.Btw.RenderCache = make(map[int]markdown.CachedRender)
			}
			m.Btw.layout(m.Width, m.Height)
		}

		if widthChanged {
			m.ClearCache()
			renderer, err := markdown.NewRenderer(m.Chat.Viewport.Width)
			if err == nil {
				m.GlamourRenderer = renderer
			}
			if m.IsHibernated {
				var wakeCmd tea.Cmd
				m, wakeCmd = m.wakeFromHibernation()
				m.LastActivityAt = time.Now()
				return m, wakeCmd, false
			}
			m.syncViewport(0)
			if m.Chat.AutoScroll || m.Chat.Viewport.PastBottom() {
				m.Chat.Viewport.GotoBottom()
			}
			return m, m.renderUncachedCmd(), false
		}
		if m.Chat.AutoScroll || m.Chat.Viewport.PastBottom() {
			m.Chat.Viewport.GotoBottom()
		}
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

func (m Model) shouldHibernateForeground() bool {
	if m.IsHibernated || m.Quitting || m.State != stateIdle || m.ActiveOverlay != overlayNone || m.needsSpinner() {
		return false
	}
	if m.Session == nil || m.Session.IsStreaming() || len(m.Session.GetQueuedPrompts()) > 0 {
		return false
	}
	return !m.LastActivityAt.IsZero() && time.Since(m.LastActivityAt) >= foregroundIdleTimeout
}

func (m Model) hibernateForegroundSession() Model {
	m.Session.Hibernate()
	m.IsHibernated = true
	m.ClearCache()
	ClearKittyImageCache()
	releaseGlobalCaches()
	m.Chat.RenderedLines = nil
	m.Chat.MsgLineSlices = nil
	m.Chat.MessageSpans = nil
	m.Chat.MsgLineMetas = nil
	m.Chat.MediaSpans = nil
	m.Chat.MessageLineOffsets = nil
	m.Chat.LastRenderedWidth = 0
	m.Chat.LastStreamingTailStart = -1
	m.Chat.ViewportDirty = false
	m.Chat.DirtyFromMsg = 0
	m.Chat.Selection = TextSelection{}
	m.Chat.Viewport.SetLines(nil)
	return m
}

func releaseGlobalCaches() {
	pdf.ClearPageCache()
	source.ClearCache()
	_ = pti.ClosePool()
}

func (m Model) wakeFromHibernation() (Model, tea.Cmd) {
	if !m.IsHibernated {
		return m, nil
	}
	wasAtBottom := m.Chat.AutoScroll || m.Chat.Viewport.AtBottom()
	oldY := m.Chat.Viewport.YOffset

	m.IsHibernated = false
	if m.Session == nil {
		return m, nil
	}
	filename := m.Session.GetHistoryFilename()
	if filename == "" {
		return m, nil
	}
	if err := m.Session.LoadConversation(filename); err != nil {
		m.StatusBarMessage = fmt.Sprintf("Failed to restore hibernated session: %v", err)
		return m, clearStatusBarCmd()
	}
	welcome := types.Message{Type: types.InitMessage, Content: welcomeMessage}
	dirInfo := types.Message{Type: types.DirectoryMessage, Content: project.DirInfo()}
	m.Session.PrependMessages(welcome, dirInfo)
	m.syncActiveQueue()
	m = m.updateLayout()
	m.syncViewport(0)
	if wasAtBottom {
		m.Chat.Viewport.GotoBottom()
		m.Chat.AutoScroll = true
	} else {
		maxOffset := max(0, len(m.Chat.RenderedLines)-m.Chat.Viewport.Height)
		m.Chat.Viewport.SetYOffset(clamp(oldY, 0, maxOffset))
	}
	return m, tea.Batch(m.renderUncachedCmd(), m.updateTokenCountCmd())
}
