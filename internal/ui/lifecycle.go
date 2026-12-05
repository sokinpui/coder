package ui

import (
	"strings"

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

		if cleaned := CleanSGRLeakedText(m.Chat.TextArea.Value()); cleaned != m.Chat.TextArea.Value() {
			m.Chat.TextArea.SetValue(cleaned)
		}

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

	val := m.Chat.TextArea.Value()
	m.Chat.PaletteFilteredCommands = []string{}
	m.Chat.PaletteFilteredArguments = []string{}

	if m.State == stateIdle && (commands.IsCommand(val) || strings.HasPrefix(val, "@") || strings.HasPrefix(val, "/@") || strings.HasPrefix(val, "!") || strings.HasPrefix(val, "/!") || strings.HasPrefix(val, "/")) {
		if cmdName, argPrefix, _, isArg := commands.ActiveCommandArg(val); isArg {
			suggestions := m.Session.GetCommandSuggestions(cmdName, argPrefix)
			for _, s := range suggestions {
				if strings.HasPrefix(strings.ToLower(s), strings.ToLower(argPrefix)) {
					m.Chat.PaletteFilteredArguments = append(m.Chat.PaletteFilteredArguments, s)
				}
			}
		} else if strings.HasPrefix(val, "/") {
			prefix := strings.TrimPrefix(strings.TrimSpace(val), "/")
			for _, c := range m.AvailableCommands {
				if strings.HasPrefix(strings.ToLower(c), strings.ToLower(prefix)) {
					m.Chat.PaletteFilteredCommands = append(m.Chat.PaletteFilteredCommands, "/"+c)
				}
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

func (m Model) updateLayout() Model {
	oldHeight := m.Chat.TextArea.Height()
	wasAtBottom := m.Chat.Viewport.AtBottom() || m.Chat.AutoScroll

	maxHeight := max(1, m.Height/4)
	visibleLines := getVisibleLines(m.Chat.TextArea, m.Chat.TextArea.Width(), maxHeight+1)
	inputHeight := min(visibleLines+1, maxHeight)
	newHeight := max(1, inputHeight)
	m.Chat.TextArea.SetHeight(newHeight)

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
