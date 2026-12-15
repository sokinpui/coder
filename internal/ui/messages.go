package ui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/types"
	"github.com/sokinpui/coder/internal/ui/markdown"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
)

func (m Model) handleMessage(msg tea.Msg) (tea.Model, tea.Cmd, bool) {
	if newModel, cmd, handled := m.handleRenderMessage(msg); handled {
		return newModel, cmd, true
	}
	if newModel, cmd, handled := m.handleProcessMessage(msg); handled {
		return newModel, cmd, true
	}
	if newModel, cmd, handled := m.handleStreamMessage(msg); handled {
		return newModel, cmd, true
	}
	if newModel, cmd, handled := m.handleSessionMessage(msg); handled {
		return newModel, cmd, true
	}
	if newModel, cmd, handled := m.handleOverlayMessage(msg); handled {
		return newModel, cmd, true
	}

	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		m.TerminalIsDark = msg.IsDark()
		if m.configuredThemeMode() != config.ThemeAuto {
			return m, nil, true
		}
		if cmd := m.applyActiveTheme(); cmd != nil {
			return m, cmd, true
		}
		return m, nil, true

	case modelsFetchedMsg:
		m.Chat.IsFetchingModels = false
		if msg.err != nil {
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

	case addFilesListResultMsg:
		var items []SelectorItem
		for _, p := range msg.items {
			items = append(items, SelectorItem{
				ID:    p,
				Title: p,
			})
		}
		if m.ActiveOverlay == overlaySelector && m.Selector.IsLoading {
			m.Selector.IsLoading = false
			if len(items) == 0 {
				blinkCmd := m.popOverlay()
				m.StatusBarMessage = "No files or directories found."
				return m, tea.Batch(clearStatusBarCmd(), blinkCmd), true
			}
			m.Selector.SetItems(items)
			return m, nil, true
		}
		for i := range m.OverlayStack {
			frame := &m.OverlayStack[i]
			if frame.mode == overlaySelector && frame.selector != nil && frame.selector.IsLoading {
				frame.selector.IsLoading = false
				frame.selector.SetItems(items)
				break
			}
		}
		return m, nil, true

	case titleGeneratedMsg:
		if msg.sessID != "" && (m.Session == nil || m.Session.GetID() != msg.sessID) {
			return m, nil, true
		}
		m.Chat.AnimatingTitle = true
		m.Chat.FullGeneratedTitle = msg.title
		m.Chat.DisplayedTitle = ""
		return m, animateTitleTick(), true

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
			m.Chat.TextArea.InsertString(CleanSGRLeakedText(msg.Content))
		}
		return m, nil, false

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
