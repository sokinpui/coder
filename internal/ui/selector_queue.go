package ui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
)

const queueSelectorTag = "queue"

func (m Model) openQueueSelector() (Model, tea.Cmd) {
	prompts := m.currentQueuedPrompts()
	if len(prompts) == 0 {
		m.StatusBarMessage = "No queued messages."
		return m, clearStatusBarCmd()
	}

	items := buildQueueSelectorItems(prompts)

	return m.openGenericSelector(SelectorConfig{
		Tag:            queueSelectorTag,
		Title:          "Queued Messages [Esc/q: close | /: search | d: delete | Enter: send (idle) | C-d/C-u: scroll]",
		Placeholder:    "Filter queued messages...",
		Items:          items,
		ShowSearch:     true,
		IsSearching:    false,
		MultiSelect:    false,
		ShowPreview:    true,
		PreviewTitle:   "Queued Message #1",
		PreviewContent: prompts[0],
		CustomWidth:    max(60, min((m.Width*9)/10, m.Width-4)),
		CustomHeight:   max(18, min((m.Height*85)/100, m.Height-4)),
		OnCursorChange: func(mod Model, current *SelectorItem) Model {
			return mod.updateQueuePreview(current)
		},
		KeyHandler: func(mod Model, keyMsg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
			return mod.handleQueueKey(keyMsg)
		},
		OnConfirm: func(mod Model, selected []SelectorItem, primary *SelectorItem) (tea.Model, tea.Cmd) {
			if primary == nil {
				cmd := mod.popOverlay()
				return mod, cmd
			}
			if mod.State != stateIdle {
				return mod, nil
			}
			idx, ok := primary.Data.(int)
			current := mod.currentQueuedPrompts()
			if !ok || idx < 0 || idx >= len(current) {
				return mod, nil
			}
			target := current[idx]
			updated := append(append([]string(nil), current[:idx]...), current[idx+1:]...)
			mod.setQueuedPrompts(updated)
			blinkCmd := mod.popOverlay()
			nextMod, cmd := mod.submitInput(target, false)
			return nextMod, tea.Batch(blinkCmd, cmd)
		},
	})
}

func (m Model) handleQueueKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	if m.Selector.IsSearching {
		return m, nil, false
	}

	if msg.String() != "d" {
		return m, nil, false
	}

	primary := m.Selector.GetPrimaryItem()
	if primary == nil {
		return m, nil, true
	}

	idx, ok := primary.Data.(int)
	prompts := m.currentQueuedPrompts()
	if !ok || idx < 0 || idx >= len(prompts) {
		return m, nil, true
	}

	updated := append(append([]string(nil), prompts[:idx]...), prompts[idx+1:]...)
	m.setQueuedPrompts(updated)

	if len(updated) == 0 {
		blinkCmd := m.popOverlay()
		m.StatusBarMessage = "Deleted queued message."
		return m, tea.Batch(clearStatusBarCmd(), blinkCmd), true
	}

	m = m.refreshQueueSelector()
	return m, nil, true
}

func (m Model) refreshQueueSelector() Model {
	prompts := m.currentQueuedPrompts()
	applyTo := func(sel *SelectorModel) {
		if len(prompts) == 0 {
			sel.SetItems(nil)
			sel.PreviewTitle = "Queue"
			sel.PreviewDescription = ""
			sel.PreviewContent = "No queued messages."
			sel.PreviewOffset = 0
			return
		}
		sel.SetItems(buildQueueSelectorItems(prompts))
	}
	if m.ActiveOverlay == overlaySelector && m.Selector.Tag == queueSelectorTag {
		applyTo(&m.Selector)
		return m.updateQueuePreview(m.Selector.GetPrimaryItem())
	}
	for i := range m.OverlayStack {
		frame := &m.OverlayStack[i]
		if frame.mode == overlaySelector && frame.selector != nil && frame.selector.Tag == queueSelectorTag {
			applyTo(frame.selector)
		}
	}
	return m
}

func (m Model) updateQueuePreview(current *SelectorItem) Model {
	if current == nil {
		m.Selector.PreviewTitle = ""
		m.Selector.PreviewContent = ""
		m.Selector.PreviewOffset = 0
		return m
	}
	idx, ok := current.Data.(int)
	prompts := m.currentQueuedPrompts()
	if !ok || idx < 0 || idx >= len(prompts) {
		return m
	}
	m.Selector.PreviewTitle = fmt.Sprintf("Queued Message #%d", idx+1)
	m.Selector.PreviewContent = prompts[idx]
	m.Selector.PreviewOffset = 0
	return m
}

func buildQueueSelectorItems(prompts []string) []SelectorItem {
	items := make([]SelectorItem, 0, len(prompts))
	for i, p := range prompts {
		items = append(items, SelectorItem{
			ID:         fmt.Sprintf("%d", i),
			Title:      getOneLineSummary(p),
			Badge:      fmt.Sprintf("[%02d]", i+1),
			SearchText: p,
			Data:       i,
		})
	}
	return items
}
