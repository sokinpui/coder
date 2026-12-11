package ui

import (
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/sokinpui/coder/internal/engine/commands"
)

func (m Model) updateComponents(msg tea.Msg) (Model, tea.Cmd) {
	var (
		cmd  tea.Cmd
		cmds []tea.Cmd
	)

	if _, isMouse := msg.(tea.MouseMsg); isMouse {
		return m, nil
	}

	isRuneKey := false
	isViewportNavKey := false
	if key, ok := msg.(tea.KeyPressMsg); ok {
		if len(key.Text) > 0 || key.Code == tea.KeySpace {
			isRuneKey = true
		}
		switch key.Code {
		case tea.KeyUp, tea.KeyDown, tea.KeyLeft, tea.KeyRight, tea.KeyPgUp, tea.KeyPgDown, tea.KeyHome, tea.KeyEnd:
			isViewportNavKey = true
		}
	}

	if m.Chat.TextArea.Focused() {
		m.Chat.TextArea, cmd = m.Chat.TextArea.Update(msg)
		cmds = append(cmds, cmd)

		if !isRuneKey && !isViewportNavKey {
			m.Chat.Viewport, cmd = m.Chat.Viewport.Update(msg)
			cmds = append(cmds, cmd)
		}
	} else {
		oldY := m.Chat.Viewport.YOffset
		key, isKey := msg.(tea.KeyPressMsg)
		if isKey && m.Chat.ViewportDirty {
			if key.Code == tea.KeyEnd {
				if flushCmd := m.flushDirtyViewport(); flushCmd != nil {
					cmds = append(cmds, flushCmd)
				}
			} else if isViewportScrollDownKey(key) {
				if flushCmd := m.flushDirtyViewportIfNearBottom(max(1, m.Chat.Viewport.Height)); flushCmd != nil {
					cmds = append(cmds, flushCmd)
				}
			}
		}
		m.Chat.Viewport, cmd = m.Chat.Viewport.Update(msg)
		cmds = append(cmds, cmd)
		if isKey {
			if m.Chat.Viewport.YOffset < oldY {
				m.Chat.AutoScroll = false
			} else if isViewportScrollDownKey(key) && m.Chat.Viewport.AtBottom() {
				m.Chat.AutoScroll = true
			}
		}
		if m.Chat.Viewport.YOffset != oldY {
			if m.Chat.Selection.Active {
				(&m).ensureVisibleSelectionMetas()
			}
			cmds = append(cmds, m.renderUncachedVisibleCmd())
		}
	}

	return m, tea.Batch(cmds...)
}

func (m Model) updatePalette() Model {
	if m.Chat.IsCyclingCompletions {
		return m
	}

	if m.State != stateIdle || !m.Chat.TextArea.HasCommandPrefix() {
		m.Chat.PaletteFilteredCommands = nil
		m.Chat.PaletteFilteredArguments = nil
		m.Chat.ShowPalette = false
		m.Chat.PaletteCursor = 0
		m.Chat.PaletteOffset = 0
		return m
	}

	val := m.Chat.TextArea.Value()
	m.Chat.PaletteFilteredCommands = []string{}
	m.Chat.PaletteFilteredArguments = []string{}

	if cmdName, argPrefix, _, isArg := commands.ActiveCommandArg(val); isArg {
		suggestions := m.Session.GetCommandSuggestions(cmdName, argPrefix)
		for _, s := range suggestions {
			if len(s) >= len(argPrefix) && (argPrefix == "" || hasPrefixFold(s, argPrefix)) {
				m.Chat.PaletteFilteredArguments = append(m.Chat.PaletteFilteredArguments, s)
			}
		}
	} else if len(val) > 0 && val[0] == '/' {
		prefix := trimSlashSpace(val)
		for _, c := range m.AvailableCommands {
			if hasPrefixFold(c, prefix) {
				m.Chat.PaletteFilteredCommands = append(m.Chat.PaletteFilteredCommands, "/"+c)
			}
		}
	}

	totalItems := len(m.Chat.PaletteFilteredCommands) + len(m.Chat.PaletteFilteredArguments)
	m.Chat.ShowPalette = totalItems > 0

	if m.Chat.PaletteCursor >= totalItems {
		m.Chat.PaletteCursor = 0
	}

	if !m.Chat.IsCyclingCompletions {
		m.Chat.PaletteOffset = 0
	}
	return m
}

func hasPrefixFold(s, prefix string) bool {
	if len(prefix) == 0 {
		return true
	}
	if len(s) < len(prefix) {
		return false
	}
	for i := range len(prefix) {
		a := s[i]
		b := prefix[i]
		if a >= 'A' && a <= 'Z' {
			a += 'a' - 'A'
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if a != b {
			return false
		}
	}
	return true
}

func trimSlashSpace(val string) string {
	start := 1
	for start < len(val) && (val[start] == ' ' || val[start] == '\t' || val[start] == '\n' || val[start] == '\r') {
		start++
	}
	end := len(val)
	for end > start && (val[end-1] == ' ' || val[end-1] == '\t' || val[end-1] == '\n' || val[end-1] == '\r') {
		end--
	}
	return val[start:end]
}

func (m Model) updateLayout() Model {
	oldHeight := m.Chat.TextArea.Height()
	wasAtBottom := m.Chat.Viewport.AtBottom() || m.Chat.AutoScroll

	maxHeight := max(1, m.Height/4)
	visibleLines := getVisibleLines(m.Chat.TextArea, m.Chat.TextArea.Width(), maxHeight+1)
	inputHeight := min(visibleLines+1, maxHeight)
	newHeight := max(1, inputHeight)
	if newHeight != oldHeight {
		m.Chat.TextArea.SetHeight(newHeight)
	}

	m.Chat.Viewport.Height = max(0, m.Height-newHeight-lipgloss.Height(m.StatusView())-TextAreaContainerStyle.GetVerticalFrameSize())
	if oldHeight != newHeight && wasAtBottom {
		if m.Chat.ViewportDirty {
			_ = m.flushDirtyViewport()
		}
		m.Chat.Viewport.GotoBottom()
		m.Chat.AutoScroll = true
	}
	return m
}
