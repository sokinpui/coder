package ui

import (
	tea "charm.land/bubbletea/v2"
)

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{
		m.Chat.TextArea.Focus(),
		tea.RequestBackgroundColor,
		fetchModelsCmd(m.Session.GetConfig()),
		m.Chat.Spinner.Tick,
		m.updateTokenCountCmd(),
		m.renderUncachedCmd(),
	}
	if m.Chat.AutoSubmitPending {
		cmds = append(cmds, loadInitialContextCmd(m.Session))
	}
	return tea.Batch(cmds...)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var (
		cmd  tea.Cmd
		cmds []tea.Cmd
	)

	if blinkMsg, ok := msg.(textAreaBlinkMsg); ok {
		if m.Chat.TextArea.Focused() && blinkMsg.id == m.Chat.TextArea.id {
			m.Chat.TextArea, cmd = m.Chat.TextArea.Update(blinkMsg)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		if m.Btw.Active && m.Btw.Input.Focused() && blinkMsg.id == m.Btw.Input.id {
			m.Btw.Input, cmd = m.Btw.Input.Update(blinkMsg)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		return m, tea.Batch(cmds...)
	}

	if wheelMsg, ok := msg.(MouseWheelScrollMsg); ok {
		return m.handleWheelScroll(wheelMsg.Lines)
	}

	if scrollMsg, ok := msg.(KeyScrollMsg); ok {
		m.Chat.CtrlCPressed = false
		m.Chat.IsCyclingCompletions = false
		return m.handleWheelScroll(scrollMsg.Lines)
	}

	if mouseMsg, ok := msg.(tea.MouseMsg); ok {
		return m.handleMouseMsg(mouseMsg)
	}

	// Reset cycling flag on any key press that is not Tab.
	if pasteMsg, ok := msg.(tea.PasteMsg); ok {
		switch m.ActiveOverlay {
		case overlayBtw:
			m.Btw.Input, cmd = m.Btw.Input.Update(pasteMsg)
			if cleaned := CleanSGRLeakedText(m.Btw.Input.Value()); cleaned != m.Btw.Input.Value() {
				m.Btw.Input.SetValue(cleaned)
			}
			m.Btw.layout(m.Width, m.Height)
			return m, cmd
		case overlayCommandPalette:
			prevVal := m.CommandPalette.Input.Value()
			m.CommandPalette.Input, cmd = m.CommandPalette.Input.Update(pasteMsg)
			if cleaned := CleanSGRLeakedText(m.CommandPalette.Input.Value()); cleaned != m.CommandPalette.Input.Value() {
				m.CommandPalette.Input.SetValue(cleaned)
			}
			if m.CommandPalette.Input.Value() != prevVal {
				m.CommandPalette.updateSuggestions(m)
			}
			return m, cmd
		case overlaySelector:
			if m.Selector.IsSearching {
				m.Selector.SearchInput, cmd = m.Selector.SearchInput.Update(pasteMsg)
				m.Selector.UpdateFilter()
				return m, cmd
			}
			return m, nil
		}
	}

	key, isKey := msg.(tea.KeyPressMsg)
	if isKey {
		if key.Code != tea.KeyTab {
			m.Chat.IsCyclingCompletions = false
		}
	}

	isScrollOnly := false
	if isKey {
		k := key
		keyStr := k.String()
		km := m.Keymap()
		if keyStr == km.ScrollUp ||
			keyStr == km.ScrollDown ||
			keyStr == "up" ||
			keyStr == "down" ||
			keyStr == "pgup" ||
			keyStr == "pgdown" {
			isScrollOnly = true
		}
	}
	if _, ok := msg.(tea.MouseMsg); ok {
		isScrollOnly = true
	}
	if _, ok := msg.(MouseWheelScrollMsg); ok {
		isScrollOnly = true
	}

	// Handle state-specific messages and key presses.
	var handled bool
	var newModel tea.Model
	if isKey {
		newModel, cmd, handled = m.handleKeyPress(key)
		if handled {
			return newModel, cmd
		}
		m = newModel.(Model)
	} else {
		newModel, cmd, handled = m.handleMessage(msg)
		if handled {
			return newModel, cmd
		}
		m = newModel.(Model)
	}

	if cmd != nil {
		cmds = append(cmds, cmd)
	}

	// Update sub-components like textarea and viewport.
	m, cmd = m.updateComponents(msg)
	cmds = append(cmds, cmd)

	shouldUpdateInput := false
	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg, PasteResultMsg, tea.WindowSizeMsg:
		shouldUpdateInput = true
	}

	if shouldUpdateInput && !isScrollOnly {
		m = m.updatePalette()
		m = m.updateLayout()
	}

	return m, tea.Batch(cmds...)
}
