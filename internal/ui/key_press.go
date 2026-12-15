package ui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/types"
)

func (m Model) handleKeyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	keyStr := msg.String()
	if keyStr != "ctrl+c" {
		m.Chat.CtrlCPressed = false
	}

	if m.ActiveOverlay == overlayNone && (m.Chat.Selection.Active || m.Chat.TextArea.HasSelection()) && keyStr == "esc" {
		m.Chat.Selection.Active = false
		m.Chat.Selection.Dragging = false
		m.Chat.TextArea.ClearSelection()
		return m, nil, true
	}

	if m.ActiveOverlay != overlayNone {
		if newModel, cmd, handled := m.handleOverlayShortcut(msg); handled {
			return newModel, cmd, true
		}
		switch m.ActiveOverlay {
		case overlayQuickView:
			return m.handleKeyPressQuickView(msg)
		case overlayContextPreview:
			return m.handleKeyPressContextPreview(msg)
		case overlaySelector:
			return m.handleKeyPressSelector(msg)
		case overlayConfirm:
			return m.handleKeyPressConfirm(msg)
		case overlayBtw:
			return m.handleKeyPressBtw(msg)
		case overlayCommandPalette:
			return m.handleKeyPressCommandPalette(msg)
		}
	}

	km := m.Keymap()

	// Handle global keybindings first
	if km.Palette != "" && keyStr == km.Palette {
		newModel, cmd := m.openCommandPalette()
		return newModel, cmd, true
	}
	switch keyStr {
	case km.ContextList:
		if !m.Session.Capabilities().Has(engine.CapContextFiles) {
			return m, nil, false
		}
		newModel, cmd := m.showQuickView("/list")
		return newModel, cmd, true
	case km.Suspend:
		ClearKittyGraphics()
		return m, tea.Suspend, true
	case km.ScrollUp:
		m.Chat.AutoScroll = false
		m.Chat.Viewport.LineUp(max(1, m.Chat.Viewport.Height/3))
		if m.Chat.Selection.Active {
			(&m).ensureVisibleSelectionMetas()
		}
		return m, m.renderUncachedVisibleCmd(), true
	case km.ScrollDown:
		flushCmd := m.flushDirtyViewportIfNearBottom(max(1, m.Chat.Viewport.Height/2))
		m.Chat.Viewport.HalfPageDown()
		if m.Chat.Viewport.AtBottom() {
			m.Chat.AutoScroll = true
		}
		if m.Chat.Selection.Active {
			(&m).ensureVisibleSelectionMetas()
		}
		return m, tea.Batch(flushCmd, m.renderUncachedVisibleCmd()), true
	}

	if keyStr == "ctrl+t" && m.Session.Capabilities().Has(engine.CapToolToggle) {
		m.toggleToolViewMode()
		return m, m.renderUncachedCmd(), true
	}

	switch m.State {
	case stateAsking, stateThinking, stateGenerating:
		return m.handleKeyPressGenerating(msg)
	case stateIdle:
		return m.handleKeyPressIdle(msg)
	}
	return m, nil, false
}

func (m Model) handleOverlayShortcut(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	km := m.Keymap()
	keyStr := msg.String()

	if km.Palette != "" && keyStr == km.Palette {
		if m.ActiveOverlay == overlayCommandPalette {
			newModel, cmd := m.closeCommandPalette()
			return newModel, cmd, true
		}
		newModel, cmd := m.openCommandPalette()
		return newModel, cmd, true
	}

	if keyStr == km.Suspend {
		ClearKittyGraphics()
		return m, tea.Suspend, true
	}

	switch m.ActiveOverlay {
	case overlayQuickView, overlayBtw, overlayContextPreview:
		if keyStr == km.Branch || keyStr == km.Finder {
			return m, nil, false
		}
	}

	switch keyStr {
	case km.ContextList:
		if !m.Session.Capabilities().Has(engine.CapContextFiles) {
			return m, nil, false
		}
		if m.ActiveOverlay == overlayQuickView && m.QuickView != nil && m.QuickView.Tag == "list" {
			return m.closeQuickView()
		}
		newModel, cmd := m.showQuickView("/list")
		return newModel, cmd, true
	case km.History:
		if m.ActiveOverlay == overlaySelector && m.Selector.Tag == "history" {
			return m.cancelSelector()
		}
		newModel, cmd := m.openHistorySelector(0)
		return newModel, cmd, true
	case km.AddFile:
		if m.State != stateIdle || !m.Session.Capabilities().Has(engine.CapContextFiles) {
			return m, nil, false
		}
		if m.ActiveOverlay == overlaySelector && m.Selector.Tag == "addfile" {
			return m.cancelSelector()
		}
		newModel, cmd := m.openAddFileSelector()
		return newModel, cmd, true
	case km.Finder:
		if m.State != stateIdle || !m.Session.Capabilities().Has(engine.CapContextFiles) {
			return m, nil, false
		}
		if m.ActiveOverlay == overlaySelector && m.Selector.Tag == "finder" {
			return m.cancelSelector()
		}
		newModel, cmd, handled := m.openFinderSelector()
		return newModel, cmd, handled
	case km.Branch:
		if !m.Session.Capabilities().Has(engine.CapBranch) {
			return m, nil, false
		}
		if m.ActiveOverlay == overlaySelector && m.Selector.Tag == "atomic" {
			return m.cancelSelector()
		}
		newModel, cmd := m.openAtomicMsgMode()
		return newModel, cmd, true
	}

	if keyStr == "ctrl+t" && m.Session.Capabilities().Has(engine.CapToolToggle) {
		m.toggleToolViewMode()
		return m, m.renderUncachedCmd(), true
	}

	return m, nil, false
}

func (m *Model) toggleToolViewMode() {
	wasAtBottom := m.Chat.Viewport.AtBottom() || m.Chat.AutoScroll
	oldY := m.Chat.Viewport.YOffset
	messages := m.Session.GetMessages()
	anchorMsgIdx := -1
	offsetInMsg := 0
	for i := len(messages) - 1; i >= 0; i-- {
		if offset, ok := m.Chat.MessageLineOffsets[i]; ok && offset <= oldY {
			anchorMsgIdx = i
			offsetInMsg = oldY - offset
			break
		}
	}

	switch m.ToolMode {
	case ToolViewCompact:
		m.ToolMode = ToolViewFull
	default:
		m.ToolMode = ToolViewCompact
	}
	m.Chat.ToolRenderCache = make(map[ToolCacheKey]string)
	m.syncViewport(0)

	totalLines := len(m.Chat.RenderedLines)
	maxOffset := max(0, totalLines-m.Chat.Viewport.Height)
	if wasAtBottom {
		m.Chat.Viewport.GotoBottom()
		m.Chat.AutoScroll = true
		return
	}

	targetY := min(oldY, maxOffset)
	if anchorMsgIdx != -1 && m.Chat.MessageLineOffsets[anchorMsgIdx] >= 0 {
		targetY = min(m.Chat.MessageLineOffsets[anchorMsgIdx]+offsetInMsg, maxOffset)
	}
	m.Chat.Viewport.SetYOffset(max(0, targetY))
}

func (m Model) handleKeyPressQuickView(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	switch msg.String() {
	case "esc":
		if m.QuickView != nil && m.QuickView.Selection.Active {
			m.QuickView.Selection = TextSelection{}
			return m, nil, true
		}
		return m.closeQuickView()
	case "ctrl+c", "enter", "q":
		return m.closeQuickView()
	case "ctrl+u":
		if m.QuickView != nil {
			m.QuickView.Viewport.HalfPageUp()
		}
		return m, nil, true
	case "ctrl+d":
		if m.QuickView != nil {
			m.QuickView.Viewport.HalfPageDown()
		}
		return m, nil, true
	case "ctrl+f":
		if m.QuickView != nil {
			m.QuickView.Viewport.PageDown()
		}
		return m, nil, true
	case "ctrl+b":
		if m.QuickView != nil {
			m.QuickView.Viewport.PageUp()
		}
		return m, nil, true
	case "g":
		if m.QuickView != nil {
			m.QuickView.Viewport.GotoTop()
		}
		return m, nil, true
	case "G":
		if m.QuickView != nil {
			m.QuickView.Viewport.GotoBottom()
		}
		return m, nil, true
	}

	cmd := m.QuickView.Update(msg)
	return m, cmd, true
}

func (m Model) closeQuickView() (tea.Model, tea.Cmd, bool) {
	cmd := m.popOverlay()
	return m, cmd, true
}

func (m Model) handleKeyPressSelector(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	if m.Selector.KeyHandler != nil {
		if newMod, cmd, handled := m.Selector.KeyHandler(m, msg); handled {
			return newMod, cmd, true
		}
	}

	prevGGPressed := m.Selector.GGPressed
	m.Selector.GGPressed = false

	keyStr := msg.String()
	if m.Selector.IsSearching {
		switch keyStr {
		case "up", "ctrl+k", "ctrl+p":
			prevY := m.Chat.Viewport.YOffset
			m.moveSelectorCursor(-1)
			return m, m.selectorScrollCmd(prevY), true
		case "down", "ctrl+j", "ctrl+n":
			prevY := m.Chat.Viewport.YOffset
			m.moveSelectorCursor(1)
			return m, m.selectorScrollCmd(prevY), true
		case "ctrl+d":
			if m.Selector.ShowPreview {
				m.scrollPreview(4)
				return m, nil, true
			}
		case "ctrl+u":
			if m.Selector.ShowPreview {
				m.Selector.PreviewOffset = max(0, m.Selector.PreviewOffset-4)
				return m, nil, true
			}
		case "enter":
			if m.Selector.IsLoading {
				return m, nil, true
			}
			if len(m.Selector.Tabs) > 0 {
				m.Selector.IsSearching = false
				m.Selector.SearchInput.Blur()
				return m, nil, true
			}
			return m.confirmSelector()
		case "esc", "ctrl+c":
			if len(m.Selector.Tabs) > 0 {
				m.Selector.IsSearching = false
				m.Selector.SearchInput.Blur()
				m.Selector.SearchInput.Reset()
				m.Selector.UpdateFilter()
				return m, nil, true
			}
			return m.cancelSelector()
		case "tab":
			if m.Selector.IsLoading || !m.Selector.MultiSelect {
				return m, nil, true
			}
			return m.toggleSelectorItem(1)
		case "shift+tab":
			if m.Selector.IsLoading || !m.Selector.MultiSelect {
				return m, nil, true
			}
			return m.toggleSelectorItem(-1)
		}

		var cmd tea.Cmd
		m.Selector.SearchInput, cmd = m.Selector.SearchInput.Update(msg)
		m.Selector.UpdateFilter()
		return m, cmd, true
	}

	switch keyStr {
	case "tab", "shift+tab":
		if m.Selector.IsLoading {
			return m, nil, true
		}
		if len(m.Selector.Tabs) > 0 {
			dir := 1
			if keyStr == "shift+tab" {
				dir = len(m.Selector.Tabs) - 1
			}
			nextTab := (m.Selector.ActiveTab + dir) % len(m.Selector.Tabs)
			if m.Selector.OnTabChange != nil {
				newMod, cmd := m.Selector.OnTabChange(m, nextTab)
				return newMod, cmd, true
			}
			m.Selector.ActiveTab = nextTab
			return m, nil, true
		}
		if !m.Selector.MultiSelect {
			return m, nil, true
		}
		dir := 1
		if keyStr == "shift+tab" {
			dir = -1
		}
		return m.toggleSelectorItem(dir)

	case "up", "ctrl+k", "k":
		prevY := m.Chat.Viewport.YOffset
		m.moveSelectorCursor(-1)
		return m, m.selectorScrollCmd(prevY), true

	case "down", "ctrl+j", "j":
		prevY := m.Chat.Viewport.YOffset
		m.moveSelectorCursor(1)
		return m, m.selectorScrollCmd(prevY), true

	case "ctrl+d":
		if m.Selector.ShowPreview {
			m.scrollPreview(4)
			return m, nil, true
		}

	case "ctrl+u":
		if m.Selector.ShowPreview {
			m.Selector.PreviewOffset = max(0, m.Selector.PreviewOffset-4)
			return m, nil, true
		}

	case "esc", "ctrl+c", "q":
		return m.cancelSelector()

	case "enter":
		if m.Selector.IsLoading {
			return m, nil, true
		}
		return m.confirmSelector()

	case "h":
		if len(m.Selector.Tabs) > 0 && m.Selector.ActiveTab != 0 {
			if m.Selector.OnTabChange != nil {
				newMod, cmd := m.Selector.OnTabChange(m, 0)
				return newMod, cmd, true
			}
			m.Selector.ActiveTab = 0
			return m, nil, true
		}
	case "l":
		if len(m.Selector.Tabs) > 0 && m.Selector.ActiveTab != 1 {
			if m.Selector.OnTabChange != nil {
				newMod, cmd := m.Selector.OnTabChange(m, 1)
				return newMod, cmd, true
			}
			m.Selector.ActiveTab = 1
			return m, nil, true
		}
	case "/":
		if m.Selector.ShowSearch {
			m.Selector.IsSearching = true
			m.Selector.SearchInput.Focus()
			m.Selector.SearchInput.Reset()
			m.Selector.UpdateFilter()
			return m, nil, true
		}
	case "g":
		prevY := m.Chat.Viewport.YOffset
		if prevGGPressed {
			m.Selector.Cursor = 0
			m = m.notifySelectorCursorChange()
		} else {
			m.Selector.GGPressed = true
		}
		return m, m.selectorScrollCmd(prevY), true
	case "G":
		prevY := m.Chat.Viewport.YOffset
		if len(m.Selector.FilteredItems) > 0 {
			m.Selector.Cursor = len(m.Selector.FilteredItems) - 1
			m = m.notifySelectorCursorChange()
		}
		return m, m.selectorScrollCmd(prevY), true
	case "u":
		prevY := m.Chat.Viewport.YOffset
		m.scrollSelectorHalfPage(false)
		return m, m.selectorScrollCmd(prevY), true
	case "d":
		prevY := m.Chat.Viewport.YOffset
		m.scrollSelectorHalfPage(true)
		return m, m.selectorScrollCmd(prevY), true
	}

	return m, nil, true
}

func (m Model) confirmSelector() (tea.Model, tea.Cmd, bool) {
	if m.Selector.OnConfirm != nil {
		selected := m.Selector.GetSelectedItems()
		primary := m.Selector.GetPrimaryItem()
		newModel, cmd := m.Selector.OnConfirm(m, selected, primary)
		return newModel, cmd, true
	}
	cmd := m.popOverlay()
	return m, cmd, true
}

func (m Model) cancelSelector() (tea.Model, tea.Cmd, bool) {
	if m.Selector.OnCancel != nil {
		newModel, cmd := m.Selector.OnCancel(m)
		return newModel, cmd, true
	}
	cmd := m.popOverlay()
	return m, cmd, true
}

func (m *Model) moveSelectorCursor(delta int) {
	total := len(m.Selector.FilteredItems)
	if total == 0 {
		return
	}
	newCursor := m.Selector.Cursor + delta
	if newCursor < 0 {
		newCursor = 0
	} else if newCursor >= total {
		newCursor = total - 1
	}
	m.Selector.Cursor = newCursor
	*m = m.notifySelectorCursorChange()
}

func (m *Model) scrollSelectorHalfPage(down bool) {
	total := len(m.Selector.FilteredItems)
	if total == 0 {
		return
	}
	scrollAmount := max(1, m.Selector.Height/2)
	if down {
		m.Selector.Cursor = min(total-1, m.Selector.Cursor+scrollAmount)
	} else {
		m.Selector.Cursor = max(0, m.Selector.Cursor-scrollAmount)
	}
	*m = m.notifySelectorCursorChange()
}

func (m Model) notifySelectorCursorChange() Model {
	if m.Selector.OnCursorChange != nil {
		primary := m.Selector.GetPrimaryItem()
		return m.Selector.OnCursorChange(m, primary)
	}
	return m
}

func (m Model) selectorScrollCmd(prevY int) tea.Cmd {
	if m.Chat.Viewport.YOffset == prevY {
		return nil
	}
	return m.renderUncachedVisibleCmd()
}

func (m *Model) scrollPreview(delta int) {
	newOffset := m.Selector.PreviewOffset + delta
	m.Selector.PreviewOffset = max(0, newOffset)
}

func (m Model) toggleSelectorItem(dir int) (tea.Model, tea.Cmd, bool) {
	if !m.Selector.MultiSelect {
		return m, nil, true
	}
	if len(m.Selector.FilteredItems) == 0 || m.Selector.Cursor >= len(m.Selector.FilteredItems) {
		return m, nil, true
	}
	item := m.Selector.FilteredItems[m.Selector.Cursor]
	if _, exists := m.Selector.Selected[item.ID]; exists {
		delete(m.Selector.Selected, item.ID)
	} else {
		m.Selector.Selected[item.ID] = struct{}{}
	}
	m.moveSelectorCursor(dir)
	return m, nil, true
}

func (m Model) handleKeyPressConfirm(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	if m.ConfirmRequest == nil {
		cmd := m.popOverlay()
		return m, cmd, true
	}

	callID := m.ConfirmRequest.CallID
	approver, _ := m.Session.(engine.ToolApprover)
	respond := func(resp types.ToolConfirmResponse) {
		if approver != nil {
			_ = approver.RespondToolConfirmation(callID, resp)
		}
	}
	switch msg.String() {
	case "ctrl+c":
		newModel, cmd := m.cancelGeneration()
		return newModel, cmd, true
	case "esc":
		respond(types.ToolConfirmResponse{Approved: false})
		newModel, cmd := m.closeConfirmOverlay()
		return newModel, cmd, true
	case "enter":
		respond(types.ToolConfirmResponse{Approved: true})
		newModel, cmd := m.closeConfirmOverlay()
		return newModel, cmd, true
	case "y", "Y":
		respond(types.ToolConfirmResponse{Approved: true})
		newModel, cmd := m.closeConfirmOverlay()
		return newModel, cmd, true
	case "n", "N":
		respond(types.ToolConfirmResponse{Approved: false})
		newModel, cmd := m.closeConfirmOverlay()
		return newModel, cmd, true
	case "a", "A":
		respond(types.ToolConfirmResponse{Approved: true, AlwaysAllow: true})
		newModel, cmd := m.closeConfirmOverlay()
		return newModel, cmd, true
	}

	return m, nil, true
}

func (m Model) closeConfirmOverlay() (Model, tea.Cmd) {
	cmd := m.popOverlay()
	m.syncViewportFromDirty(m.streamingTailIndex(m.Session))
	return m, cmd
}
