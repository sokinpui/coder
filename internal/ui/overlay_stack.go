package ui

import (
	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/types"
)

const maxOverlayStackDepth = 16

type overlayFrame struct {
	mode           overlayMode
	selector       *SelectorModel
	quickView      *QuickViewModel
	contextPreview *ContextPreviewModel
	commandPalette *CommandPaletteModel
	confirm        *types.ToolConfirmRequest
}

func (m *Model) pushOverlay(mode overlayMode) {
	if mode == overlayNone {
		return
	}

	m.Chat.ShowPalette = false
	m.Chat.Selection.Active = false
	m.Chat.Selection.Dragging = false
	m.Chat.TextArea.ClearSelection()
	m.Chat.TextArea.Blur()

	if m.ActiveOverlay != overlayNone {
		frame := overlayFrame{mode: m.ActiveOverlay}
		switch m.ActiveOverlay {
		case overlaySelector:
			m.Selector.SearchInput.Blur()
			selCopy := m.Selector
			frame.selector = &selCopy
		case overlayQuickView:
			frame.quickView = m.QuickView
			m.QuickView = NewQuickView()
		case overlayContextPreview:
			cpCopy := m.ContextPreview
			frame.contextPreview = &cpCopy
		case overlayCommandPalette:
			m.CommandPalette.Input.Blur()
			cpCopy := m.CommandPalette
			frame.commandPalette = &cpCopy
		case overlayConfirm:
			frame.confirm = m.ConfirmRequest
		case overlayBtw:
			m.Btw.Input.ClearSelection()
			m.Btw.Input.Blur()
		}
		startIdx := 0
		if len(m.OverlayStack) >= maxOverlayStackDepth {
			startIdx = len(m.OverlayStack) - maxOverlayStackDepth + 1
		}
		nextStack := make([]overlayFrame, 0, len(m.OverlayStack)-startIdx+1)
		nextStack = append(nextStack, m.OverlayStack[startIdx:]...)
		m.OverlayStack = append(nextStack, frame)
	}

	m.ActiveOverlay = mode
}

func (m *Model) popOverlay() tea.Cmd {
	switch m.ActiveOverlay {
	case overlayNone:
		return nil
	case overlaySelector:
		m.Selector.SearchInput.Blur()
		m.Selector.IsSelecting = false
	case overlayQuickView:
		if m.QuickView != nil {
			m.QuickView.Selection = TextSelection{}
		}
	case overlayContextPreview:
		m.ContextPreview = ContextPreviewModel{}
	case overlayCommandPalette:
		m.CommandPalette.Input.Blur()
		m.CommandPalette.Input.Reset()
	case overlayConfirm:
		m.ConfirmRequest = nil
	case overlayBtw:
		m.Btw.reset()
	}

	if len(m.OverlayStack) == 0 {
		m.ActiveOverlay = overlayNone
		if m.shouldFocusTextArea() {
			return m.Chat.TextArea.Focus()
		}
		return nil
	}

	prev := m.OverlayStack[len(m.OverlayStack)-1]
	m.OverlayStack = m.OverlayStack[:len(m.OverlayStack)-1]
	m.ActiveOverlay = prev.mode

	switch prev.mode {
	case overlaySelector:
		if prev.selector != nil {
			m.Selector = *prev.selector
		}
		if m.Selector.IsSearching {
			return m.Selector.SearchInput.Focus()
		}
		return nil
	case overlayQuickView:
		if prev.quickView != nil {
			m.QuickView = prev.quickView
		} else if m.QuickView == nil {
			m.QuickView = NewQuickView()
		}
		m.QuickView.GlamourRenderer = m.GlamourRenderer
		return nil
	case overlayContextPreview:
		if prev.contextPreview != nil {
			m.ContextPreview = *prev.contextPreview
		}
		return nil
	case overlayCommandPalette:
		if prev.commandPalette != nil {
			m.CommandPalette = *prev.commandPalette
		}
		return m.CommandPalette.Input.Focus()
	case overlayConfirm:
		m.ConfirmRequest = prev.confirm
		return nil
	case overlayBtw:
		m.Btw.Active = true
		m.Btw.layout(m.Width, m.Height)
		return m.Btw.Input.Focus()
	}

	return nil
}

func (m *Model) clearOverlays() {
	if m.Btw.Active {
		m.Btw.reset()
	}
	m.CommandPalette.Input.Blur()
	m.CommandPalette.Input.Reset()
	m.Selector.SearchInput.Blur()
	m.Selector.IsSelecting = false
	if m.QuickView != nil {
		m.QuickView.Selection = TextSelection{}
	}
	m.ContextPreview = ContextPreviewModel{}
	m.ConfirmRequest = nil
	m.OverlayStack = nil
	m.ActiveOverlay = overlayNone
}

func (m Model) hasOverlayInStack(mode overlayMode) bool {
	for _, frame := range m.OverlayStack {
		if frame.mode == mode {
			return true
		}
	}
	return false
}

func (m *Model) removeOverlayFromStack(mode overlayMode) {
	if len(m.OverlayStack) == 0 {
		return
	}
	var filtered []overlayFrame
	for _, frame := range m.OverlayStack {
		if frame.mode != mode {
			filtered = append(filtered, frame)
		}
	}
	m.OverlayStack = filtered
}

func (m *Model) removeTaggedOverlayFromStack(mode overlayMode, tag string) {
	if len(m.OverlayStack) == 0 || tag == "" {
		return
	}
	var filtered []overlayFrame
	for _, frame := range m.OverlayStack {
		if frame.mode == mode && frameOverlayTag(frame) == tag {
			continue
		}
		filtered = append(filtered, frame)
	}
	m.OverlayStack = filtered
}

func frameOverlayTag(frame overlayFrame) string {
	switch frame.mode {
	case overlaySelector:
		if frame.selector != nil {
			return frame.selector.Tag
		}
	case overlayQuickView:
		if frame.quickView != nil {
			return frame.quickView.Tag
		}
	}
	return ""
}

func (m Model) hasLoadingSelector() bool {
	if m.ActiveOverlay == overlaySelector && m.Selector.IsLoading {
		return true
	}
	for _, frame := range m.OverlayStack {
		if frame.mode == overlaySelector && frame.selector != nil && frame.selector.IsLoading {
			return true
		}
	}
	return false
}

func (m *Model) renderOverlays() string {
	if m.Quitting {
		return ""
	}
	bg := m.renderView()
	if m.ActiveOverlay == overlayNone {
		if m.Chat.ShowPalette {
			return renderPaletteModal(m, bg)
		}
		return bg
	}

	for _, frame := range m.OverlayStack {
		bg = renderOverlayFrame(m, frame, bg)
	}
	return renderActiveOverlay(m, bg)
}

func renderOverlayFrame(main *Model, frame overlayFrame, bg string) string {
	switch frame.mode {
	case overlayConfirm:
		return renderConfirmModal(main, frame.confirm, bg)
	case overlayQuickView:
		return renderQuickViewModal(main, frame.quickView, bg)
	case overlayContextPreview:
		return renderContextPreviewModal(main, frame.contextPreview, bg)
	case overlaySelector:
		return renderSelectorModal(main, frame.selector, bg)
	case overlayBtw:
		return renderBtwModal(main, bg)
	case overlayCommandPalette:
		return renderCommandPaletteModal(main, frame.commandPalette, bg)
	default:
		return bg
	}
}

func renderActiveOverlay(main *Model, bg string) string {
	switch main.ActiveOverlay {
	case overlayConfirm:
		return renderConfirmModal(main, main.ConfirmRequest, bg)
	case overlayQuickView:
		return renderQuickViewModal(main, main.QuickView, bg)
	case overlayContextPreview:
		return renderContextPreviewModal(main, &main.ContextPreview, bg)
	case overlaySelector:
		return renderSelectorModal(main, &main.Selector, bg)
	case overlayBtw:
		return renderBtwModal(main, bg)
	case overlayCommandPalette:
		return renderCommandPaletteModal(main, &main.CommandPalette, bg)
	default:
		return bg
	}
}
