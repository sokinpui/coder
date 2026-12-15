package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/agent/skills"
	"github.com/sokinpui/coder/internal/engine/commands"
	"github.com/sokinpui/coder/internal/engine/source"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/templates"
	"github.com/sokinpui/coder/internal/types"
)

type SelectorConfig struct {
	Tag                string
	Title              string
	Placeholder        string
	Items              []SelectorItem
	ShowSearch         bool
	IsSearching        bool
	MultiSelect        bool
	Tabs               []string
	ActiveTab          int
	InitialCursor      int
	CustomWidth        int
	CustomHeight       int
	ShowPreview        bool
	PreviewTitle       string
	PreviewDescription string
	PreviewContent     string
	OnConfirm          func(m Model, selected []SelectorItem, primary *SelectorItem) (tea.Model, tea.Cmd)
	OnCancel           func(m Model) (tea.Model, tea.Cmd)
	OnTabChange        func(m Model, newTab int) (tea.Model, tea.Cmd)
	OnCursorChange     func(m Model, current *SelectorItem) Model
	KeyHandler         func(m Model, key tea.KeyPressMsg) (tea.Model, tea.Cmd, bool)
}

func (m Model) openGenericSelector(cfg SelectorConfig) (Model, tea.Cmd) {
	m.ActiveOverlay = overlaySelector
	m.Chat.TextArea.Blur()

	m.Selector = NewSelector()
	m.Selector.Tag = cfg.Tag
	m.Selector.Title = cfg.Title
	m.Selector.MultiSelect = cfg.MultiSelect
	m.Selector.ShowSearch = cfg.ShowSearch
	m.Selector.IsSearching = cfg.IsSearching
	m.Selector.Tabs = cfg.Tabs
	m.Selector.ActiveTab = cfg.ActiveTab
	m.Selector.OnTabChange = cfg.OnTabChange
	m.Selector.CustomWidth = cfg.CustomWidth
	m.Selector.CustomHeight = cfg.CustomHeight
	m.Selector.ShowPreview = cfg.ShowPreview
	m.Selector.PreviewTitle = cfg.PreviewTitle
	m.Selector.PreviewDescription = cfg.PreviewDescription
	m.Selector.PreviewContent = cfg.PreviewContent
	m.Selector.PreviewOffset = 0
	m.Selector.Offset = 0
	m.Selector.OnCursorChange = cfg.OnCursorChange
	m.Selector.KeyHandler = cfg.KeyHandler
	m.Selector.OnConfirm = cfg.OnConfirm

	onCancel := cfg.OnCancel
	if onCancel == nil {
		onCancel = func(mod Model) (tea.Model, tea.Cmd) {
			mod.ActiveOverlay = overlayNone
			if mod.shouldFocusTextArea() {
				return mod, mod.Chat.TextArea.Focus()
			}
			return mod, nil
		}
	}
	m.Selector.OnCancel = onCancel

	if cfg.Placeholder != "" {
		m.Selector.SearchInput.Placeholder = cfg.Placeholder
	}
	if cfg.ShowSearch {
		m.Selector.SearchInput.Focus()
	}

	m.Selector.SetItems(cfg.Items)

	if cfg.InitialCursor >= 0 && cfg.InitialCursor < len(m.Selector.FilteredItems) {
		m.Selector.Cursor = cfg.InitialCursor
		m.Selector.Anchor = cfg.InitialCursor
	}

	if cfg.IsSearching {
		return m, textinput.Blink
	}
	return m, nil
}

func (m Model) openModelSelector(initialQuery string) (Model, tea.Cmd) {
	cfg := m.Session.GetConfig()
	var items []SelectorItem
	for _, modelName := range cfg.AvailableModels {
		items = append(items, SelectorItem{
			ID:    modelName,
			Title: modelName,
		})
	}

	newModel, cmd := m.openGenericSelector(SelectorConfig{
		Title:       "Switch Model [Esc/Ctrl+C: cancel | Enter: select]",
		Placeholder: "Filter models...",
		Items:       items,
		ShowSearch:  true,
		IsSearching: true,
		MultiSelect: false,
		OnConfirm: func(mod Model, selected []SelectorItem, primary *SelectorItem) (tea.Model, tea.Cmd) {
			if primary == nil {
				mod.ActiveOverlay = overlayNone
				var blinkCmd tea.Cmd
				if mod.shouldFocusTextArea() {
					blinkCmd = mod.Chat.TextArea.Focus()
				}
				return mod, blinkCmd
			}

			modelName := primary.ID
			mod.Session.SetModel(modelName)
			mod.Session.AddMessages(
				types.Message{Type: types.CommandMessage, Content: "/model " + modelName},
				types.Message{Type: types.CommandResultMessage, Content: fmt.Sprintf("Switched model to: %s", modelName)},
			)
			mod.ActiveOverlay = overlayNone
			mod.syncViewportFromDirty(max(0, len(mod.Session.GetMessages())-2))
			mod.Chat.Viewport.GotoBottom()
			var blinkCmd tea.Cmd
			if mod.shouldFocusTextArea() {
				blinkCmd = mod.Chat.TextArea.Focus()
			}
			return mod, blinkCmd
		},
	})

	if initialQuery != "" {
		newModel.Selector.SearchInput.SetValue(initialQuery)
		newModel.Selector.UpdateFilter()
	}
	return newModel, cmd
}

func (m Model) openReasoningSelector() (Model, tea.Cmd) {
	levels := []string{"none", "minimal", "low", "medium", "high", "xhigh", "max"}
	var items []SelectorItem
	currentEffort := m.Session.GetReasoningEffort()
	initialCursor := 0
	for i, lvl := range levels {
		badge := " "
		if strings.EqualFold(lvl, currentEffort) {
			badge = "*"
			initialCursor = i
		}
		items = append(items, SelectorItem{
			ID:    lvl,
			Title: lvl,
			Badge: badge,
		})
	}

	return m.openGenericSelector(SelectorConfig{
		Title:         "Switch Reasoning Effort [Esc/Ctrl+C: cancel | Enter: select]",
		Items:         items,
		ShowSearch:    false,
		IsSearching:   false,
		MultiSelect:   false,
		InitialCursor: initialCursor,
		OnConfirm: func(mod Model, selected []SelectorItem, primary *SelectorItem) (tea.Model, tea.Cmd) {
			if primary == nil {
				mod.ActiveOverlay = overlayNone
				var blinkCmd tea.Cmd
				if mod.shouldFocusTextArea() {
					blinkCmd = mod.Chat.TextArea.Focus()
				}
				return mod, blinkCmd
			}

			effort := primary.ID
			mod.Session.SetReasoningEffort(effort)
			mod.Session.AddMessages(
				types.Message{Type: types.CommandMessage, Content: "/reasoning " + effort},
				types.Message{Type: types.CommandResultMessage, Content: fmt.Sprintf("Switched reasoning effort to: %s", effort)},
			)
			mod.ActiveOverlay = overlayNone
			mod.syncViewportFromDirty(max(0, len(mod.Session.GetMessages())-2))
			mod.Chat.Viewport.GotoBottom()
			var blinkCmd tea.Cmd
			if mod.shouldFocusTextArea() {
				blinkCmd = mod.Chat.TextArea.Focus()
			}
			return mod, blinkCmd
		},
	})
}

func (m Model) openModeSelector() (Model, tea.Cmd) {
	currentMode := m.Session.GetMode()
	modes := []struct {
		id   string
		name string
		desc string
	}{
		{id: engine.ModeAgent, name: "[agent]", desc: "Autonomous agent with tools"},
		{id: engine.ModeCoder, name: "[coder]", desc: "Code editor with context"},
	}

	var items []SelectorItem
	initialCursor := 0
	for i, md := range modes {
		badge := " "
		if md.id == currentMode {
			badge = "*"
			initialCursor = i
		}
		items = append(items, SelectorItem{
			ID:          md.id,
			Title:       md.name,
			Description: md.desc,
			Badge:       badge,
		})
	}

	return m.openGenericSelector(SelectorConfig{
		Title:         "Switch Mode [Esc/Ctrl+C: cancel | Enter: select]",
		Items:         items,
		ShowSearch:    false,
		IsSearching:   false,
		MultiSelect:   false,
		InitialCursor: initialCursor,
		OnConfirm: func(mod Model, selected []SelectorItem, primary *SelectorItem) (tea.Model, tea.Cmd) {
			if primary == nil || primary.ID == mod.Session.GetMode() {
				mod.ActiveOverlay = overlayNone
				var blinkCmd tea.Cmd
				if mod.shouldFocusTextArea() {
					blinkCmd = mod.Chat.TextArea.Focus()
				}
				return mod, blinkCmd
			}

			mod.ActiveOverlay = overlayNone
			newModel, cmd := mod.newSession(primary.ID)
			return newModel, cmd
		},
	})
}

func (m Model) openThemeSelector() (Model, tea.Cmd) {
	currentTheme := m.configuredThemeMode()
	themes := []struct {
		id   string
		desc string
	}{
		{id: config.ThemeAuto, desc: "Follow terminal background"},
		{id: config.ThemeDark, desc: "Dark color palette"},
		{id: config.ThemeDarkClassic, desc: "Original dark color palette"},
		{id: config.ThemeLight, desc: "Light color palette"},
		{id: config.ThemeAlabaster, desc: "Alabaster minimalist light palette"},
	}

	var items []SelectorItem
	initialCursor := 0
	for i, th := range themes {
		badge := " "
		if th.id == currentTheme {
			badge = "*"
			initialCursor = i
		}
		items = append(items, SelectorItem{
			ID:          th.id,
			Title:       th.id,
			Description: th.desc,
			Badge:       badge,
		})
	}

	return m.openGenericSelector(SelectorConfig{
		Title:         "Switch Theme [Esc/Ctrl+C: cancel | Enter: select]",
		Items:         items,
		ShowSearch:    false,
		IsSearching:   false,
		MultiSelect:   false,
		InitialCursor: initialCursor,
		OnConfirm: func(mod Model, selected []SelectorItem, primary *SelectorItem) (tea.Model, tea.Cmd) {
			mod.ActiveOverlay = overlayNone
			var blinkCmd tea.Cmd
			if mod.shouldFocusTextArea() {
				blinkCmd = mod.Chat.TextArea.Focus()
			}
			if primary == nil {
				return mod, blinkCmd
			}
			updated, renderCmd := mod.setTheme(primary.ID)
			return updated, tea.Batch(clearStatusBarCmd(), renderCmd, blinkCmd)
		},
	})
}

func (m Model) openFileListSelector(title, placeholder string, paths []string, onApply func(mod Model, selectedPaths []string) (tea.Model, tea.Cmd)) (Model, tea.Cmd) {
	var items []SelectorItem
	for _, p := range paths {
		items = append(items, SelectorItem{
			ID:    p,
			Title: p,
		})
	}

	titleWithHelp := fmt.Sprintf("%s [Esc/Ctrl+C: cancel | Tab: toggle select | Enter: apply]", strings.Trim(title, "─ "))
	return m.openGenericSelector(SelectorConfig{
		Title:       titleWithHelp,
		Placeholder: placeholder,
		Items:       items,
		ShowSearch:  true,
		IsSearching: true,
		MultiSelect: true,
		OnConfirm: func(mod Model, selected []SelectorItem, primary *SelectorItem) (tea.Model, tea.Cmd) {
			var picked []string
			for _, item := range selected {
				picked = append(picked, item.ID)
			}
			mod.ActiveOverlay = overlayNone
			if len(picked) == 0 {
				var blinkCmd tea.Cmd
				if mod.shouldFocusTextArea() {
					blinkCmd = mod.Chat.TextArea.Focus()
				}
				return mod, blinkCmd
			}
			return onApply(mod, picked)
		},
	})
}

func (m Model) openHistorySelector(initialTab int) (Model, tea.Cmd) {
	newModel, cmd := m.openGenericSelector(SelectorConfig{
		Title:       "Chat History [Esc/q: close | /: search | Tab/h/l: switch tab | Enter: load]",
		Tabs:        []string{"History", "Active"},
		ActiveTab:   initialTab,
		ShowSearch:  true,
		IsSearching: false,
		OnTabChange: func(mod Model, newTab int) (tea.Model, tea.Cmd) {
			mod.Selector.ActiveTab = newTab
			mod.Selector.Selected = make(map[string]struct{})
			mod.Selector.Cursor = 0
			mod.Selector.Offset = 0
			mod.Selector.SearchInput.Reset()
			if newTab == 0 {
				return mod, listHistoryCmd(mod.Session.GetHistoryManager(), mod.Session.GetMode())
			}
			mod = mod.refreshHistorySelectorItems()
			return mod, nil
		},
		OnConfirm: func(mod Model, selected []SelectorItem, primary *SelectorItem) (tea.Model, tea.Cmd) {
			if primary == nil {
				return mod, nil
			}

			mod.ActiveOverlay = overlayNone
			mod.Selector.IsSearching = false
			mod.Selector.SearchInput.Blur()

			if mod.Selector.ActiveTab == 1 {
				return mod, mod.switchSessionByID(primary.ID)
			}

			for _, sess := range mod.ActiveSessions {
				if sess.GetHistoryFilename() == primary.ID {
					return mod, mod.switchSessionByID(sess.GetID())
				}
			}

			return mod, loadConversationCmd(mod.Session, primary.ID)
		},
		OnCancel: func(mod Model) (tea.Model, tea.Cmd) {
			mod.ActiveOverlay = overlayNone
			mod.Selector.IsSearching = false
			mod.Selector.SearchInput.Blur()
			if mod.shouldFocusTextArea() {
				return mod, mod.Chat.TextArea.Focus()
			}
			return mod, nil
		},
	})

	if initialTab == 1 {
		newModel = newModel.refreshHistorySelectorItems()
		return newModel, cmd
	}

	return newModel, listHistoryCmd(newModel.Session.GetHistoryManager(), newModel.Session.GetMode())
}

func (m Model) refreshHistorySelectorItems() Model {
	if m.Selector.ActiveTab != 1 {
		return m
	}
	var items []SelectorItem
	for i := len(m.ActiveSessions) - 1; i >= 0; i-- {
		sess := m.ActiveSessions[i]
		marker := ""
		if sess.GetID() == m.Session.GetID() {
			marker = "*"
		} else if sess.IsStreaming() {
			marker = "[running]"
		} else if strings.TrimSpace(sess.GetDraftInput()) != "" {
			marker = "[draft]"
		}
		items = append(items, SelectorItem{
			ID:          sess.GetID(),
			Title:       sess.GetTitle(),
			Description: marker,
			Data:        sess,
		})
	}
	m.Selector.SetItems(items)
	return m
}

func (m Model) openTemplateSelector() (Model, tea.Cmd) {
	templateList := templates.Discover()
	if len(templateList) == 0 {
		m.StatusBarMessage = "No templates found in .coder/templates or ~/.config/coder/templates"
		return m, clearStatusBarCmd()
	}

	var items []SelectorItem
	for _, t := range templateList {
		items = append(items, SelectorItem{
			ID:          t.Name,
			Title:       t.Name,
			Description: t.Description,
			Data:        t,
		})
	}

	initialPreview := ""
	initialTitle := ""
	initialDesc := ""
	if len(templateList) > 0 {
		initialTitle = templateList[0].Name
		initialDesc = templateList[0].Description
		initialPreview = templateList[0].Content
	}

	return m.openGenericSelector(SelectorConfig{
		Title:              "Prompt Templates [Esc/Ctrl+C: close | /: search | Enter: apply template | C-d/C-u: scroll preview]",
		Placeholder:        "Filter templates...",
		Items:              items,
		ShowSearch:         true,
		IsSearching:        false,
		MultiSelect:        false,
		ShowPreview:        true,
		PreviewTitle:       initialTitle,
		PreviewDescription: initialDesc,
		PreviewContent:     initialPreview,
		CustomWidth:        max(60, min((m.Width*9)/10, m.Width-4)),
		CustomHeight:       max(18, min((m.Height*85)/100, m.Height-4)),
		OnCursorChange: func(mod Model, current *SelectorItem) Model {
			if current != nil {
				if t, ok := current.Data.(templates.Template); ok {
					mod.Selector.PreviewTitle = t.Name
					mod.Selector.PreviewDescription = t.Description
					mod.Selector.PreviewContent = t.Content
					mod.Selector.PreviewOffset = 0
				}
			}
			return mod
		},
		OnConfirm: func(mod Model, selected []SelectorItem, primary *SelectorItem) (tea.Model, tea.Cmd) {
			mod.ActiveOverlay = overlayNone
			if primary == nil {
				var blinkCmd tea.Cmd
				if mod.shouldFocusTextArea() {
					blinkCmd = mod.Chat.TextArea.Focus()
				}
				return mod, blinkCmd
			}
			if tmpl, ok := primary.Data.(templates.Template); ok {
				cmdOut, _ := mod.Session.ExecuteCommand("/template " + tmpl.Name)
				if cmdOut.SubmitPrompt != "" {
					return mod.submitPrompt(cmdOut.SubmitPrompt)
				}
			}
			var blinkCmd tea.Cmd
			if mod.shouldFocusTextArea() {
				blinkCmd = mod.Chat.TextArea.Focus()
			}
			return mod, blinkCmd
		},
	})
}

func (m Model) openSkillsSelector() (Model, tea.Cmd) {
	skillList := skills.Discover()
	if len(skillList) == 0 {
		m.StatusBarMessage = "No skills found in .coder/skills or ~/.config/coder/skills"
		return m, clearStatusBarCmd()
	}

	var items []SelectorItem
	for _, s := range skillList {
		items = append(items, SelectorItem{
			ID:          s.Name,
			Title:       s.Name,
			Description: s.Description,
			Data:        s,
		})
	}

	initialPreview := ""
	initialTitle := ""
	initialDesc := ""
	if len(skillList) > 0 {
		initialTitle = skillList[0].Name
		initialDesc = skillList[0].Description
		initialPreview = loadSkillPreview(skillList[0])
	}

	return m.openGenericSelector(SelectorConfig{
		Title:              "Skills Catalog [Esc/Ctrl+C: close | /: search | Enter: use skill | C-d/C-u: scroll preview]",
		Placeholder:        "Filter skills...",
		Items:              items,
		ShowSearch:         true,
		IsSearching:        false,
		MultiSelect:        false,
		ShowPreview:        true,
		PreviewTitle:       initialTitle,
		PreviewDescription: initialDesc,
		PreviewContent:     initialPreview,
		CustomWidth:        max(60, min((m.Width*9)/10, m.Width-4)),
		CustomHeight:       max(18, min((m.Height*85)/100, m.Height-4)),
		OnCursorChange: func(mod Model, current *SelectorItem) Model {
			if current != nil {
				if sk, ok := current.Data.(skills.Skill); ok {
					mod.Selector.PreviewTitle = sk.Name
					mod.Selector.PreviewDescription = sk.Description
					mod.Selector.PreviewContent = loadSkillPreview(sk)
					mod.Selector.PreviewOffset = 0
				}
			}
			return mod
		},
		OnConfirm: func(mod Model, selected []SelectorItem, primary *SelectorItem) (tea.Model, tea.Cmd) {
			mod.ActiveOverlay = overlayNone
			if primary == nil {
				var blinkCmd tea.Cmd
				if mod.shouldFocusTextArea() {
					blinkCmd = mod.Chat.TextArea.Focus()
				}
				return mod, blinkCmd
			}
			if sk, ok := primary.Data.(skills.Skill); ok {
				mod.Chat.TextArea.SetValue("@ " + commands.FormatArg(sk.Path) + " ")
				mod.Chat.TextArea.CursorEnd()
			}
			var blinkCmd tea.Cmd
			if mod.shouldFocusTextArea() {
				blinkCmd = mod.Chat.TextArea.Focus()
			}
			return mod, blinkCmd
		},
	})
}

func loadSkillPreview(s skills.Skill) string {
	filePath := source.ExpandHome(s.Path)
	if !filepath.IsAbs(filePath) {
		if root := project.Root(); root != "" {
			filePath = filepath.Join(root, filePath)
		}
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Sprintf("Failed to read skill file:\n%v", err)
	}
	return string(data)
}
