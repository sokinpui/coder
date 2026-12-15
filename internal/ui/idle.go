package ui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/commands"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/types"
)

func (m Model) handleEvent(event types.Event) (tea.Model, tea.Cmd) {
	switch event.Type {
	case types.NoOp:
		return m, nil

	case types.MessagesUpdated:
		m.syncViewport(0)
		m.Chat.Viewport.GotoBottom()
		m = m.updateLayout()
		return m, tea.Batch(m.updateTokenCountCmd(), m.renderUncachedCmd())

	case types.NewSessionStarted:
		return m.newSession(event.Mode)

	case types.GenerationStarted:
		return m, nil

	case types.ShellExecutionStarted:
		cmdStr, _ := event.Data.(string)
		m.clearOverlays()
		m.Chat.TextArea.Blur()
		return m, execShellCmd(cmdStr)

	case types.Quit:
		m.Quitting = true
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) newSession(mode string) (Model, tea.Cmd) {
	m.syncSessionDraft()
	oldSess := m.Session

	newSess, err := m.Session.CreateNew(mode)
	if err != nil {
		return m, nil
	}

	m.clearOverlays()
	m.Session = newSess
	m.ClearCache()
	m.addActiveSession(newSess)
	m.AvailableCommands = newSess.GetSupportedCommands()
	m.CommandDescriptions = newSess.GetCommandDescriptions()
	sort.Strings(m.AvailableCommands)
	m.Session.AddMessages(types.Message{Type: types.InitMessage, Content: welcomeMessage})
	if dirMsg := project.DirInfo(); dirMsg != "" {
		m.Session.AddMessages(types.Message{Type: types.DirectoryMessage, Content: dirMsg})
	}

	m.State = stateIdle
	m.Chat.IsStreaming = false
	m.Chat.IsAIRendering = false
	m.Chat.PendingAIRender = false
	m.Chat.EventSub = nil
	m.Chat.LastInteractionFailed = false
	m.syncActiveQueue()
	m.Chat.IsPastingImage = false
	m = m.restoreSessionDraft()
	blinkCmd := m.Chat.TextArea.Focus()
	m = m.updateLayout()
	m.syncViewport(0)
	m.Chat.Viewport.GotoTop()

	return m, tea.Batch(blinkCmd, m.retireSessionCmd(oldSess), m.updateTokenCountCmd(), m.renderUncachedCmd())
}

func (m Model) handleSubmit() (tea.Model, tea.Cmd) {
	input := m.Chat.TextArea.Value()
	return m.submitInput(input, true)
}

func (m Model) submitInput(input string, resetTextArea bool) (tea.Model, tea.Cmd) {
	// don't send if the input is empty
	if strings.TrimSpace(input) == "" {
		return m, nil
	}

	if !commands.IsCommand(input) {
		if resetTextArea {
			m.resetInput()
		}
		return m.submitPrompt(input)
	}

	input = completeCommandInput(input, m.AvailableCommands)
	m.Chat.ShowPalette = false

	if model, cmd, handled := m.handleUICommand(input, resetTextArea); handled {
		return model, cmd
	}

	cmdOut, _ := m.Session.ExecuteCommand(input)

	shouldPreserve := m.Chat.PreserveInputOnSubmit
	m.Chat.PreserveInputOnSubmit = false

	switch cmdOut.Type {
	case types.Quit:
		if resetTextArea {
			m.resetInput()
		}
		m.Quitting = true
		return m, tea.Quit
	case types.NewSessionStarted:
		if resetTextArea {
			m.resetInput()
		}
		return m.newSession(cmdOut.Mode)
	case types.ShellExecutionStarted:
		m.clearOverlays()
		m.Chat.TextArea.Blur()
		if resetTextArea {
			m.resetInput()
		}
		return m, execShellCmd(cmdOut.Payload)
	case types.NoOp:
		return m, nil
	}

	var themeCmd tea.Cmd
	if cmdName, args, isCmd := commands.ParseCommand(input); isCmd && cmdName == "config" && strings.TrimSpace(args) == "reload" {
		themeCmd = m.applyActiveTheme()
	}

	m.syncViewport(0)
	m.Chat.Viewport.GotoBottom()
	m = m.updateLayout()
	if resetTextArea && !shouldPreserve {
		m.resetInput()
	}

	if cmdOut.SubmitPrompt != "" {
		m.clearOverlays()
		return m.submitPrompt(cmdOut.SubmitPrompt)
	}

	return m, tea.Batch(m.updateTokenCountCmd(), m.renderUncachedCmd(), themeCmd)
}

func completeCommandInput(input string, available []string) string {
	if len(available) == 0 || !strings.HasPrefix(input, "/") {
		return input
	}

	cmdName, args, isCmd := commands.ParseCommand(input)
	if !isCmd || cmdName == "@" || cmdName == "!" {
		return input
	}

	if cmdName != "" && isExactCommandName(available, cmdName) {
		return input
	}

	sorted := append([]string(nil), available...)
	sort.Strings(sorted)

	var match string
	if cmdName == "" {
		match = sorted[0]
	} else {
		for _, candidate := range sorted {
			if hasPrefixFold(candidate, cmdName) {
				match = candidate
				break
			}
		}
	}

	if match == "" {
		return input
	}
	if args == "" {
		return "/" + match
	}
	return "/" + match + " " + args
}

func (m Model) submitPrompt(prompt string) (tea.Model, tea.Cmd) {
	m.Chat.ShowPalette = false
	m.Chat.TextArea.ClearSelection()

	var cmds []tea.Cmd
	if !m.Session.IsTitleGenerated() {
		cmds = append(cmds, generateTitleCmd(m.Session, prompt))
	}
	cmds = append(cmds, m.updateTokenCountCmd())

	eventChan, err := m.Session.Submit(context.Background(), prompt)
	if err != nil {
		m.Session.AddMessages(types.Message{
			Type:    types.CommandErrorResultMessage,
			Content: err.Error(),
		})
		return m, tea.Batch(cmds...)
	}

	newModel, genCmd := m.startGenerationEvents(eventChan)
	cmds = append(cmds, genCmd)
	return newModel, tea.Batch(cmds...)
}

func (m Model) previewAndApplyContextCommand(input string, resetInput bool) (tea.Model, tea.Cmd, bool) {
	if !m.Session.Capabilities().Has(engine.CapContextFiles) {
		return m, nil, false
	}

	ctrl, ok := m.Session.(commands.SessionController)
	if !ok {
		return m, nil, false
	}

	cmdName, args, isCmd := commands.ParseCommand(input)
	if !isCmd || strings.TrimSpace(args) == "" {
		return m, nil, false
	}

	var (
		preview commands.ContextPreview
		valid   bool
	)
	switch cmdName {
	case "file", "@":
		preview, valid = commands.PreviewAdd(args, ctrl)
	case "exclude":
		preview, valid = commands.PreviewExclude(args, ctrl)
	default:
		return m, nil, false
	}

	if !valid || !preview.HasChanges() {
		_, _ = m.Session.ExecuteCommand(input)
		m.syncViewport(0)
		m.Chat.Viewport.GotoBottom()
		m = m.updateLayout()
		if resetInput {
			m.resetInput()
		}
		return m, tea.Batch(m.updateTokenCountCmd(), m.renderUncachedCmd()), true
	}

	newModel, cmd := m.openContextPreview(preview, input, resetInput)
	return newModel, cmd, true
}

func (m Model) handleUICommand(input string, resetInput bool) (tea.Model, tea.Cmd, bool) {
	cmdName, args, isCmd := commands.ParseCommand(input)
	if !isCmd || cmdName == "" {
		return m, nil, false
	}

	switch cmdName {
	case "msg", "cards":
		if resetInput {
			m.resetInput()
		}
		newModel, cmd := m.openAtomicMsgMode()
		return newModel, cmd, true

	case "branch":
		if resetInput {
			m.resetInput()
		}
		newModel, cmd := m.openAtomicMsgModeWithAction(atomicActionBranch)
		return newModel, cmd, true

	case "edit":
		if resetInput {
			m.resetInput()
		}
		newModel, cmd := m.openAtomicMsgModeWithAction(atomicActionEdit)
		return newModel, cmd, true

	case "gen":
		if resetInput {
			m.resetInput()
		}
		newModel, cmd := m.openAtomicMsgModeWithAction(atomicActionRegenerate)
		return newModel, cmd, true

	case "history":
		if resetInput {
			m.resetInput()
		}
		newModel, cmd := m.openHistorySelector(0)
		return newModel, cmd, true

	case "active":
		if resetInput {
			m.resetInput()
		}
		newModel, cmd := m.openHistorySelector(1)
		return newModel, cmd, true

	case "skills":
		if resetInput {
			m.resetInput()
		}
		newModel, cmd := m.openSkillsSelector()
		return newModel, cmd, true

	case "template":
		if strings.TrimSpace(args) == "" {
			if resetInput {
				m.resetInput()
			}
			newModel, cmd := m.openTemplateSelector()
			return newModel, cmd, true
		}
		return m, nil, false

	case "mode":
		if strings.TrimSpace(args) == "" {
			if m.Session.HasChatHistory() {
				m.StatusBarMessage = "Cannot switch mode in a non-empty session. Use /new [mode]."
				return m, clearStatusBarCmd(), true
			}
			if resetInput {
				m.resetInput()
			}
			newModel, cmd := m.openModeSelector()
			return newModel, cmd, true
		}
		return m, nil, false

	case "model":
		if strings.TrimSpace(args) == "" {
			if resetInput {
				m.resetInput()
			}
			newModel, cmd := m.openModelSelector("")
			return newModel, cmd, true
		}
		return m, nil, false

	case "reasoning", "thinking":
		if !m.Session.Capabilities().Has(engine.CapReasoningSwitch) {
			return m, nil, false
		}
		if strings.TrimSpace(args) == "" {
			if resetInput {
				m.resetInput()
			}
			newModel, cmd := m.openReasoningSelector()
			return newModel, cmd, true
		}
		return m, nil, false

	case "file", "@":
		if !m.Session.Capabilities().Has(engine.CapContextFiles) || strings.TrimSpace(args) == "" {
			return m, nil, false
		}
		return m.previewAndApplyContextCommand(input, resetInput)

	case "exclude":
		if !m.Session.Capabilities().Has(engine.CapContextFiles) {
			return m, nil, false
		}
		ctxCtrl, ok := m.Session.(engine.ContextController)
		if !ok {
			return m, nil, false
		}
		if strings.TrimSpace(args) == "" {
			if resetInput {
				m.resetInput()
			}
			files := ctxCtrl.GetContextFiles()
			if len(files) == 0 {
				m.StatusBarMessage = "No project source files in context."
				return m, clearStatusBarCmd(), true
			}
			newModel, cmd := m.openFileListSelector("exclude", "Exclude Files", "Filter files to exclude...", files, func(mod Model, selected []string) (tea.Model, tea.Cmd) {
				cmdStr := "/exclude " + commands.FormatArgs(selected)
				nextMod, cmd, _ := mod.previewAndApplyContextCommand(cmdStr, false)
				return nextMod, cmd
			})
			return newModel, cmd, true
		}
		return m.previewAndApplyContextCommand(input, resetInput)

	case "list":
		if !m.Session.Capabilities().Has(engine.CapContextFiles) {
			return m, nil, false
		}
		if resetInput {
			m.resetInput()
		}
		newModel, cmd := m.showQuickView("/list")
		return newModel, cmd, true

	case "help":
		if resetInput {
			m.resetInput()
		}
		newModel, cmd := m.showQuickView("/" + cmdName)
		return newModel, cmd, true

	case "config":
		if strings.TrimSpace(args) != "reload" {
			if resetInput {
				m.resetInput()
			}
			newModel, cmd := m.showQuickView("/config")
			return newModel, cmd, true
		}
		return m, nil, false

	case "image":
		if resetInput {
			m.resetInput()
		}
		newModel := m.toggleKittyImage(args)
		return newModel, clearStatusBarCmd(), true

	case "theme":
		if resetInput {
			m.resetInput()
		}
		if strings.TrimSpace(args) == "" {
			newModel, cmd := m.openThemeSelector()
			return newModel, cmd, true
		}
		newModel, renderCmd := m.setTheme(args)
		return newModel, tea.Batch(clearStatusBarCmd(), renderCmd), true

	case "btw":
		if resetInput {
			m.resetInput()
		}
		newModel, cmd, _ := m.openBtwOverlay(args)
		return newModel, cmd, true

	case "queue":
		if !m.Session.Capabilities().Has(engine.CapToolLoop) {
			return m, nil, false
		}
		if resetInput {
			m.resetInput()
		}
		newModel, cmd := m.openQueueSelector()
		return newModel, cmd, true

	case "compact":
		if !m.Session.Capabilities().Has(engine.CapCompact) {
			return m, nil, false
		}
		if resetInput {
			m.resetInput()
		}
		if m.Chat.CompactCancel != nil {
			m.Chat.CompactCancel()
		}
		m.clearOverlays()
		ctx, cancel := context.WithCancel(context.Background())
		m.Chat.CompactCancel = cancel
		m.State = stateThinking
		m.StatusText = "Compacting conversation"
		m.Chat.StateStartTime = time.Now()
		if !m.shouldFocusTextArea() {
			m.Chat.TextArea.Blur()
		}
		return m, tea.Batch(compactConversationCmd(ctx, m.Session, args), m.Chat.Spinner.Tick), true
	}

	return m, nil, false
}

func (m Model) toggleKittyImage(args string) Model {
	trimmed := strings.ToLower(strings.TrimSpace(args))
	switch trimmed {
	case "on", "enable", "true", "1":
		m.KittyImage = true
	case "off", "disable", "false", "0":
		m.KittyImage = false
	default:
		m.KittyImage = !m.KittyImage
	}

	cfg := m.Session.GetConfig()
	if cfg != nil {
		cfg.KittyImage = m.KittyImage
	}

	state := "disabled"
	if m.KittyImage {
		state = "enabled"
	}
	if !m.KittyImage {
		ClearKittyGraphics()
	}
	m.StatusBarMessage = fmt.Sprintf("Kitty image display %s.", state)
	m.ClearCache()
	m.syncViewport(0)
	return m
}

func (m Model) setTheme(mode string) (Model, tea.Cmd) {
	trimmed := strings.ToLower(strings.TrimSpace(mode))
	switch trimmed {
	case config.ThemeAuto, config.ThemeDark, config.ThemeDarkClassic, config.ThemeLight, config.ThemeAlabaster:
	default:
		m.StatusBarMessage = fmt.Sprintf("Unknown theme '%s'. Valid themes: auto, dark, dark-classic, light, alabaster", strings.TrimSpace(mode))
		return m, nil
	}

	if cfg := m.Session.GetConfig(); cfg != nil {
		cfg.Theme = trimmed
	}

	renderCmd := m.applyActiveTheme()
	m.StatusBarMessage = fmt.Sprintf("Theme set to %s.", trimmed)
	return m, renderCmd
}

func (m Model) handleKeyPressIdle(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	keyStr := msg.String()
	km := m.Keymap()

	switch keyStr {
	case "up", "down":
		numCommands := len(m.Chat.PaletteFilteredCommands)
		numArgs := len(m.Chat.PaletteFilteredArguments)
		totalItems := numCommands + numArgs
		isPaletteActive := m.Chat.ShowPalette && totalItems > 0

		if isPaletteActive {
			if keyStr == "up" {
				m.Chat.PaletteCursor = (m.Chat.PaletteCursor - 1 + totalItems) % totalItems
			} else {
				m.Chat.PaletteCursor = (m.Chat.PaletteCursor + 1) % totalItems
			}
			m.Chat.IsCyclingCompletions = true
			m = m.applyPaletteSelection()
			return m, nil, true
		}

		if keyStr == "down" {
			// If on the last line of the text area, move cursor to the end.
			if m.Chat.TextArea.Line() == m.Chat.TextArea.LineCount()-1 {
				m.Chat.TextArea.CursorEnd()
				return m, nil, true
			}
		}

	case "ctrl+c":
		if m.Chat.CtrlCPressed {
			m.Quitting = true
			return m, tea.Quit, true
		}
		m.Chat.CtrlCPressed = true
		return m, ctrlCTimeout(), true

	case "tab", "shift+tab":
		numCommands := len(m.Chat.PaletteFilteredCommands)
		numArgs := len(m.Chat.PaletteFilteredArguments)
		totalItems := numCommands + numArgs
		isPaletteActive := m.Chat.ShowPalette && totalItems > 0

		switch {
		case isPaletteActive:
			if !m.Chat.IsCyclingCompletions {
				if keyStr == "shift+tab" {
					m.Chat.PaletteCursor = totalItems - 1
				}
			} else {
				if keyStr == "tab" {
					m.Chat.PaletteCursor = (m.Chat.PaletteCursor + 1) % totalItems
				} else {
					m.Chat.PaletteCursor = (m.Chat.PaletteCursor - 1 + totalItems) % totalItems
				}
			}
			m.Chat.IsCyclingCompletions = true
			m = m.applyPaletteSelection()
			return m, nil, true

		case keyStr == "tab":
			m.Chat.TextArea.InsertString("  ")
			m = m.updateLayout()
			return m, nil, true
		}
		return m, nil, true

	case "enter":
		// Smart enter: submit if it's a command.
		if commands.IsCommand(m.Chat.TextArea.Value()) {
			m.Chat.ShowPalette = false
			model, cmd := m.handleSubmit()
			return model, cmd, true
		}
		// Otherwise, fall through to let the textarea handle the newline.
		return m, nil, false

	}

	switch keyStr {
	case km.Msg, "esc":
		if commands.IsCommand(m.Chat.TextArea.Value()) {
			m.resetInput()
			m.Chat.CtrlCPressed = false
			return m, nil, false
		}
		model, cmd := m.openAtomicMsgMode()
		return model, cmd, true

	case km.History:
		newModel, cmd := m.openHistorySelector(0)
		return newModel, cmd, true

	case km.Editor:
		if m.Chat.TextArea.Focused() {
			return m, editInEditorCmd(m.Chat.TextArea.Value()), true
		}

	case km.Submit:
		model, cmd := m.handleSubmit()
		return model, cmd, true

	case km.New:
		model, cmd := m.newSession("")
		return model, cmd, true

	case km.Branch:
		newModel, cmd := m.openAtomicMsgMode()
		return newModel, cmd, true

	case km.Finder:
		newModel, cmd, handled := m.openFinderSelector()
		return newModel, cmd, handled

	case km.AddFile:
		if !m.Session.Capabilities().Has(engine.CapContextFiles) {
			return m, nil, false
		}
		newModel, cmd := m.openAddFileSelector()
		return newModel, cmd, true

	case km.ApplyITF:
		if !m.Session.Capabilities().Has(engine.CapITF) {
			return m, nil, false
		}
		cmdOut, _ := m.Session.ExecuteCommand("/itf")
		model, cmd := m.handleEvent(types.Event{Type: cmdOut.Type, Data: cmdOut.Payload})
		return model, cmd, true

	case km.Paste:
		m.Chat.IsPastingImage = true
		return m, tea.Batch(
			HandlePasteCmd(m.Session.GetConfig(), m.KittyImage, m.Chat.Viewport.Width),
			m.Chat.Spinner.Tick,
		), true
	}
	return m, nil, false
}

func (m Model) openFinderSelector() (Model, tea.Cmd, bool) {
	if !m.Session.Capabilities().Has(engine.CapContextFiles) {
		return m, nil, false
	}
	ctxCtrl, ok := m.Session.(engine.ContextController)
	if !ok {
		return m, nil, false
	}
	files := ctxCtrl.GetContextFiles()
	if len(files) == 0 {
		m.StatusBarMessage = "No project source files in context."
		return m, clearStatusBarCmd(), true
	}
	newModel, cmd := m.openFileListSelector("finder", "Search Context Files", "Search context files...", files, func(mod Model, selected []string) (tea.Model, tea.Cmd) {
		return mod, openFilesInEditorCmd(selected)
	})
	return newModel, cmd, true
}

func (m Model) openAddFileSelector() (Model, tea.Cmd) {
	cfg := m.Session.GetConfig()
	newModel, cmd := m.openFileListSelector("addfile", "Add Files to Context", "Search files/directories to add...", nil, func(mod Model, selected []string) (tea.Model, tea.Cmd) {
		cmdStr := "/file " + commands.FormatArgs(selected)
		nextMod, cmd, _ := mod.previewAndApplyContextCommand(cmdStr, false)
		return nextMod, cmd
	})
	newModel.Selector.IsLoading = true
	return newModel, tea.Batch(cmd, scanAddFilesCmd(cfg.Coder.Context.Exclusions), m.Chat.Spinner.Tick)
}

func (m Model) showQuickView(cmdName string) (tea.Model, tea.Cmd) {
	ctrl, ok := m.Session.(commands.SessionController)
	if !ok {
		return m, nil
	}

	res, _, _ := commands.ProcessCommand(cmdName, ctrl)
	tag := strings.TrimPrefix(cmdName, "/")
	m.removeTaggedOverlayFromStack(overlayQuickView, tag)
	if m.ActiveOverlay != overlayQuickView || m.QuickView == nil || m.QuickView.Tag != tag {
		m.pushOverlay(overlayQuickView)
	}
	if m.QuickView == nil {
		m.QuickView = NewQuickView()
	}
	rect := m.quickViewBounds()
	m.QuickView.Tag = tag
	m.QuickView.GlamourRenderer = m.GlamourRenderer
	m.QuickView.Selection = TextSelection{}
	m.QuickView.SetMessages([]types.Message{
		{Type: types.CommandResultMessage, Content: res.Payload},
	})
	m.QuickView.EnsureRendered(rect.modalW, rect.vpW, rect.vpH)
	m.QuickView.Viewport.GotoTop()
	return m, nil
}

func (m Model) applyPaletteSelection() Model {
	numCommands := len(m.Chat.PaletteFilteredCommands)

	maxPaletteItems := max(5, m.Height/4)
	if m.Chat.PaletteCursor < m.Chat.PaletteOffset {
		m.Chat.PaletteOffset = m.Chat.PaletteCursor
	} else if m.Chat.PaletteCursor >= m.Chat.PaletteOffset+maxPaletteItems {
		m.Chat.PaletteOffset = m.Chat.PaletteCursor - maxPaletteItems + 1
	}

	var selectedItem string
	isArgument := false
	if m.Chat.PaletteCursor < numCommands {
		selectedItem = m.Chat.PaletteFilteredCommands[m.Chat.PaletteCursor]
	} else {
		selectedItem = m.Chat.PaletteFilteredArguments[m.Chat.PaletteCursor-numCommands]
		isArgument = true
	}

	m.Chat.TextArea.SetValue(insertPaletteItem(m.Chat.TextArea.Value(), selectedItem, isArgument))
	m = m.updateLayout()
	m.Chat.TextArea.CursorEnd()
	return m
}

func insertPaletteItem(val string, selectedItem string, isArgument bool) string {
	itemToInsert := strings.TrimSuffix(selectedItem, "/")
	if !isArgument {
		return itemToInsert
	}
	if _, _, replacePrefix, ok := commands.ActiveCommandArg(val); ok {
		return replacePrefix + commands.FormatArg(itemToInsert)
	}
	return commands.FormatArg(itemToInsert)
}
