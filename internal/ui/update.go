package ui

import (
	"time"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
)

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{
		textarea.Blink,
		tea.RequestBackgroundColor,
		fetchModelsCmd(m.Session.GetConfig()),
		m.Chat.Spinner.Tick,
		m.updateTokenCountCmd(),
		m.renderUncachedCmd(),
		idleCheckTickCmd(),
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

	if wheelMsg, ok := msg.(MouseWheelScrollMsg); ok {
		m.LastActivityAt = time.Now()
		var wakeCmd tea.Cmd
		if m.IsHibernated {
			m, wakeCmd = m.wakeFromHibernation()
		}
		nextModel, scrollCmd := m.handleWheelScroll(wheelMsg.Lines)
		return nextModel, tea.Batch(wakeCmd, scrollCmd)
	}

	if mouseMsg, ok := msg.(tea.MouseMsg); ok {
		var wakeCmd tea.Cmd
		if _, isMotion := mouseMsg.(tea.MouseMotionMsg); !isMotion {
			m.LastActivityAt = time.Now()
			if m.IsHibernated {
				m, wakeCmd = m.wakeFromHibernation()
			}
		}
		nextModel, mouseCmd := m.handleMouseMsg(mouseMsg)
		return nextModel, tea.Batch(wakeCmd, mouseCmd)
	}

	// Reset cycling flag on any key press that is not Tab.
	var wakeCmd tea.Cmd
	if pasteMsg, ok := msg.(tea.PasteMsg); ok {
		m.LastActivityAt = time.Now()
		if m.IsHibernated {
			m, wakeCmd = m.wakeFromHibernation()
		}
		switch m.ActiveOverlay {
		case overlayBtw:
			m.Btw.Input, cmd = m.Btw.Input.Update(pasteMsg)
			if cleaned := CleanSGRLeakedText(m.Btw.Input.Value()); cleaned != m.Btw.Input.Value() {
				m.Btw.Input.SetValue(cleaned)
			}
			m.Btw.layout(m.Width, m.Height)
			return m, tea.Batch(wakeCmd, cmd)
		case overlayCommandPalette:
			prevVal := m.CommandPalette.Input.Value()
			m.CommandPalette.Input, cmd = m.CommandPalette.Input.Update(pasteMsg)
			if cleaned := CleanSGRLeakedText(m.CommandPalette.Input.Value()); cleaned != m.CommandPalette.Input.Value() {
				m.CommandPalette.Input.SetValue(cleaned)
			}
			if m.CommandPalette.Input.Value() != prevVal {
				m.CommandPalette.updateSuggestions(m)
			}
			return m, tea.Batch(wakeCmd, cmd)
		case overlaySelector:
			if m.Selector.IsSearching {
				m.Selector.SearchInput, cmd = m.Selector.SearchInput.Update(pasteMsg)
				m.Selector.UpdateFilter()
				return m, tea.Batch(wakeCmd, cmd)
			}
			return m, wakeCmd
		}
	}

	key, isKey := msg.(tea.KeyPressMsg)
	if isKey {
		m.LastActivityAt = time.Now()
		if m.IsHibernated {
			m, wakeCmd = m.wakeFromHibernation()
		}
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
			return newModel, tea.Batch(wakeCmd, cmd)
		}
		m = newModel.(Model)
	} else {
		newModel, cmd, handled = m.handleMessage(msg)
		if handled {
			return newModel, cmd
		}
		m = newModel.(Model)
	}

	if wakeCmd != nil {
		cmds = append(cmds, wakeCmd)
	}
	if cmd != nil {
		cmds = append(cmds, cmd)
	}

	// Update sub-components like textarea and viewport.
	m, cmd = m.updateComponents(msg)
	cmds = append(cmds, cmd)

	if !isScrollOnly {
		m = m.updatePalette()
		m = m.updateLayout()
	}

	return m, tea.Batch(cmds...)
}
