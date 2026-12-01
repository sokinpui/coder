package ui

import (
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
)

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{
		textarea.Blink,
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
		if mouseMsg.Action != tea.MouseActionMotion {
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
	key, isKey := msg.(tea.KeyMsg)
	if isKey {
		m.LastActivityAt = time.Now()
		if m.IsHibernated {
			m, wakeCmd = m.wakeFromHibernation()
		}
		if key.Type != tea.KeyTab && key.Type != tea.KeyShiftTab {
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
			k.Type == tea.KeyPgUp ||
			k.Type == tea.KeyPgDown {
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
