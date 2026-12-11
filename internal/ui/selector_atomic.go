package ui

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/clipboard"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/commands"
	"github.com/sokinpui/coder/internal/types"
)

type atomicMsgAction int

const (
	atomicActionBrowse atomicMsgAction = iota
	atomicActionBranch
	atomicActionEdit
	atomicActionRegenerate
)

func (m Model) openAtomicMsgMode() (Model, tea.Cmd) {
	return m.openAtomicMsgModeWithAction(atomicActionBrowse)
}

func (m Model) openAtomicMsgModeWithAction(action atomicMsgAction) (Model, tea.Cmd) {
	if action == atomicActionBranch && !m.Session.Capabilities().Has(engine.CapBranch) {
		m.StatusBarMessage = "Branching is not supported in this session."
		return m, clearStatusBarCmd()
	}
	if action == atomicActionRegenerate && !m.Session.Capabilities().Has(engine.CapRegenerate) {
		m.StatusBarMessage = "Regeneration is not supported in this session."
		return m, clearStatusBarCmd()
	}

	if m.Chat.ViewportDirty {
		_ = (&m).flushDirtyViewport()
	}
	if len(m.Chat.MessageLineOffsets) == 0 || len(m.Chat.RenderedLines) == 0 {
		(&m).syncViewport(0)
	}

	messages := m.Session.GetMessages()
	selectable := getSelectableIndices(messages)
	if len(selectable) == 0 {
		m.StatusBarMessage = "No messages available."
		return m, clearStatusBarCmd()
	}

	var items []SelectorItem
	for _, idx := range selectable {
		msg := messages[idx]
		badge := fmt.Sprintf("[%02d %s]", idx+1, msg.Type.String())
		summary := getMessageSummary(msg)
		items = append(items, SelectorItem{
			ID:         fmt.Sprintf("%d", idx),
			Title:      summary,
			Badge:      badge,
			SearchText: msg.Content,
			GroupID:    msg.GroupID,
			Data:       idx,
		})
	}

	initialCursor := 0
	if len(items) > 0 {
		initialCursor = len(items) - 1
		if !m.Chat.Viewport.AtBottom() {
			viewportHeight := m.Chat.Viewport.Height
			if viewportHeight <= 0 {
				viewportHeight = 20
			}
			focalLine := m.Chat.Viewport.YOffset + (viewportHeight / 3)
			bestIdx := 0
			for i, item := range items {
				if msgIdx, ok := item.Data.(int); ok {
					if lineOffset, exists := m.Chat.MessageLineOffsets[msgIdx]; exists {
						if lineOffset <= focalLine {
							bestIdx = i
						} else {
							break
						}
					}
				}
			}
			initialCursor = bestIdx
		}
	}
	if action == atomicActionEdit {
		for i := len(items) - 1; i >= 0; i-- {
			if msgIdx, ok := items[i].Data.(int); ok && messages[msgIdx].Type.IsEditable() {
				initialCursor = i
				break
			}
		}
	} else if action == atomicActionRegenerate {
		for i := len(items) - 1; i >= 0; i-- {
			if msgIdx, ok := items[i].Data.(int); ok && messages[msgIdx].Type.IsRegeneratable() {
				initialCursor = i
				break
			}
		}
	}

	title := buildAtomicModeTitle(action, m.Session.Capabilities())

	newModel, cmd := m.openGenericSelector(SelectorConfig{
		Title:         title,
		Items:         items,
		InitialCursor: initialCursor,
		OnConfirm: func(mod Model, selected []SelectorItem, primary *SelectorItem) (tea.Model, tea.Cmd) {
			mod.Selector.IsSelecting = false
			if primary == nil {
				mod.ActiveOverlay = overlayNone
				if mod.shouldFocusTextArea() {
					return mod, mod.Chat.TextArea.Focus()
				}
				return mod, nil
			}
			idx := primary.Data.(int)
			switch action {
			case atomicActionBranch:
				return mod.branchFromMessage(idx)
			case atomicActionEdit:
				return mod.editMessageAt(idx)
			case atomicActionRegenerate:
				return mod.regenerateFromMessage(idx)
			default:
				mod.ActiveOverlay = overlayNone
				if mod.shouldFocusTextArea() {
					blinkCmd := mod.Chat.TextArea.Focus()
					return mod, tea.Batch(blinkCmd, mod.renderUncachedVisibleCmd())
				}
				return mod, mod.renderUncachedVisibleCmd()
			}
		},
		OnCursorChange: func(mod Model, current *SelectorItem) Model {
			if current != nil {
				if idx, ok := current.Data.(int); ok {
					return mod.syncViewportToMessage(idx)
				}
			}
			return mod
		},
		OnCancel: func(mod Model) (tea.Model, tea.Cmd) {
			mod.ActiveOverlay = overlayNone
			mod.Selector.IsSelecting = false
			if mod.shouldFocusTextArea() {
				blinkCmd := mod.Chat.TextArea.Focus()
				return mod, tea.Batch(blinkCmd, mod.renderUncachedVisibleCmd())
			}
			return mod, mod.renderUncachedVisibleCmd()
		},
		KeyHandler: func(mod Model, keyMsg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
			return mod.handleAtomicMsgKey(keyMsg)
		},
	})

	newModel = newModel.updateLayout()
	return newModel, cmd
}

func buildAtomicModeTitle(action atomicMsgAction, caps engine.Capability) string {
	switch action {
	case atomicActionBranch:
		return "Branch from Message [Enter/b: branch | Esc/Ctrl+C: cancel]"
	case atomicActionEdit:
		return "Edit Message [Enter/e: edit | Esc/Ctrl+C: cancel]"
	case atomicActionRegenerate:
		return "Regenerate from Message [Enter/r: regenerate | Esc/Ctrl+C: cancel]"
	default:
		var actions []string
		if caps.Has(engine.CapITF) {
			actions = append(actions, "a")
		}
		actions = append(actions, "e")
		if caps.Has(engine.CapRegenerate) {
			actions = append(actions, "r")
		}
		if caps.Has(engine.CapBranch) {
			actions = append(actions, "b")
		}
		return fmt.Sprintf("Atomic Messages [Esc/Ctrl+C: exit | v: select | o: swap | y/d: copy/del | %s]", strings.Join(actions, "/"))
	}
}

func (m Model) handleAtomicMsgKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	primary := m.Selector.GetPrimaryItem()
	if primary == nil {
		return m, nil, false
	}
	currIdx := primary.Data.(int)
	messages := m.Session.GetMessages()

	switch msg.String() {
	case "v":
		if m.Selector.IsSelecting {
			m.Selector.IsSelecting = false
		} else {
			m.Selector.IsSelecting = true
			m.Selector.Anchor = m.Selector.Cursor
		}
		return m, nil, true

	case "o", "O":
		if m.Selector.IsSelecting {
			m.Selector.Cursor, m.Selector.Anchor = m.Selector.Anchor, m.Selector.Cursor
			if p := m.Selector.GetPrimaryItem(); p != nil {
				m = m.syncViewportToMessage(p.Data.(int))
			}
		}
		return m, nil, true

	case "ctrl+d":
		flushCmd := m.flushDirtyViewportIfNearBottom(max(1, m.Chat.Viewport.Height/2))
		m.Chat.Viewport.HalfPageDown()
		m.Chat.AutoScroll = m.Chat.Viewport.AtBottom()
		return m, tea.Batch(flushCmd, m.renderUncachedVisibleCmd()), true

	case "ctrl+u":
		m.Chat.AutoScroll = false
		m.Chat.Viewport.LineUp(max(1, m.Chat.Viewport.Height/3))
		return m, m.renderUncachedVisibleCmd(), true

	case "a":
		if !m.Session.Capabilities().Has(engine.CapITF) {
			return m, nil, false
		}
		m.Selector.IsSelecting = false
		targetMsg := messages[currIdx]
		var aiResponseToApply string

		if targetMsg.Type == types.AIMessage && targetMsg.Content != "" {
			aiResponseToApply = targetMsg.Content
		} else {
			for i := currIdx; i >= 0; i-- {
				if messages[i].Type == types.AIMessage && messages[i].Content != "" {
					aiResponseToApply = messages[i].Content
					break
				}
			}
		}

		if aiResponseToApply == "" {
			m.StatusBarMessage = "No AI response found to apply."
			m.ActiveOverlay = overlayNone
			var blinkCmd tea.Cmd
			if m.shouldFocusTextArea() {
				blinkCmd = m.Chat.TextArea.Focus()
			}
			return m, tea.Batch(clearStatusBarCmd(), blinkCmd), true
		}

		res := commands.ExecuteItf(aiResponseToApply, "")
		if applier, ok := m.Session.(engine.ChangeApplier); ok {
			applier.SetLastModifiedFiles(res.AffectedFiles)
		}
		cmdGroupID := fmt.Sprintf("cmd_%d", time.Now().UnixNano())
		m.Session.AddMessages(types.Message{GroupID: cmdGroupID, Type: types.FileApplyCmdMessage, Content: "/itf"})

		if res.Success {
			m.Session.AddMessages(types.Message{GroupID: cmdGroupID, Type: types.FileApplyCmdResultMessage, Content: res.Summary})
		} else {
			m.Session.AddMessages(types.Message{GroupID: cmdGroupID, Type: types.FileApplyCmdErrorMessage, Content: res.Summary})
		}

		m.ActiveOverlay = overlayNone
		var blinkCmd tea.Cmd
		if m.shouldFocusTextArea() {
			blinkCmd = m.Chat.TextArea.Focus()
		}
		m.syncViewportFromDirty(max(0, len(m.Session.GetMessages())-2))
		m.Chat.Viewport.GotoBottom()
		return m, blinkCmd, true

	case "y":
		var targetIndices []int
		for _, item := range m.Selector.GetSelectedItems() {
			targetIndices = append(targetIndices, item.Data.(int))
		}

		targetIndices = types.ExpandGroupIndices(messages, targetIndices)
		if len(targetIndices) == 0 {
			return m, nil, true
		}

		if len(targetIndices) == 1 && messages[targetIndices[0]].Type == types.ImageMessage {
			imgMsg := messages[targetIndices[0]]
			err := clipboard.CopyImage(imgMsg.Content, imgMsg.Data)
			if err != nil {
				m.StatusBarMessage = fmt.Sprintf("Failed to copy image: %v", err)
			} else {
				m.StatusBarMessage = "Image copied to clipboard."
			}
			m.ActiveOverlay = overlayNone
			m.Selector.IsSelecting = false
			var blinkCmd tea.Cmd
			if m.shouldFocusTextArea() {
				blinkCmd = m.Chat.TextArea.Focus()
			}
			return m, tea.Batch(clearStatusBarCmd(), blinkCmd), true
		}

		var contents []string
		for _, idx := range targetIndices {
			contents = append(contents, getMessageCopyContent(messages[idx]))
		}
		combined := strings.Join(contents, "\n\n")
		cfg := m.Session.GetConfig()
		_ = clipboard.Copy(combined, cfg.Clipboard.CopyCmd)
		if len(targetIndices) > 1 {
			m.StatusBarMessage = fmt.Sprintf("%d messages copied to clipboard.", len(targetIndices))
		} else {
			m.StatusBarMessage = "Message copied to clipboard."
		}
		m.ActiveOverlay = overlayNone
		m.Selector.IsSelecting = false
		var blinkCmd tea.Cmd
		if m.shouldFocusTextArea() {
			blinkCmd = m.Chat.TextArea.Focus()
		}
		return m, tea.Batch(clearStatusBarCmd(), blinkCmd), true

	case "e":
		newMod, cmd := m.editMessageAt(currIdx)
		return newMod, cmd, true

	case "r":
		newMod, cmd := m.regenerateFromMessage(currIdx)
		return newMod, cmd, true

	case "d":
		var targetIndices []int
		for _, item := range m.Selector.GetSelectedItems() {
			targetIndices = append(targetIndices, item.Data.(int))
		}

		targetIndices = types.ExpandGroupIndices(m.Session.GetMessages(), targetIndices)
		if len(targetIndices) == 0 {
			return m, nil, true
		}

		if m.Chat.IsStreaming {
			if slices.Contains(targetIndices, len(m.Session.GetMessages())-1) {
				m.Session.Cancel()
				m.Chat.IsStreaming = false
				m.Chat.EventSub = nil
			}
		}

		oldTotal := len(m.Session.GetMessages())
		m.Session.DeleteMessages(targetIndices)
		m.RemapCacheOnDelete(targetIndices, oldTotal)
		if len(targetIndices) > 1 {
			m.StatusBarMessage = fmt.Sprintf("Deleted %d messages.", len(targetIndices))
		} else {
			m.StatusBarMessage = "Deleted message."
		}
		m.ActiveOverlay = overlayNone
		m.Selector.IsSelecting = false
		var blinkCmd tea.Cmd
		if m.shouldFocusTextArea() {
			blinkCmd = m.Chat.TextArea.Focus()
		}
		m.syncViewport(0)
		return m, tea.Batch(clearStatusBarCmd(), blinkCmd, m.updateTokenCountCmd()), true

	case "b":
		if !m.Session.Capabilities().Has(engine.CapBranch) {
			return m, nil, false
		}
		newMod, cmd := m.branchFromMessage(currIdx)
		return newMod, cmd, true
	}

	return m, nil, false
}

func (m Model) editMessageAt(currIdx int) (tea.Model, tea.Cmd) {
	m.Selector.IsSelecting = false
	messages := m.Session.GetMessages()
	if currIdx < 0 || currIdx >= len(messages) || !messages[currIdx].Type.IsEditable() {
		m.StatusBarMessage = "Only user messages can be edited."
		m.ActiveOverlay = overlayNone
		if m.shouldFocusTextArea() {
			blinkCmd := m.Chat.TextArea.Focus()
			return m, tea.Batch(clearStatusBarCmd(), blinkCmd)
		}
		return m, clearStatusBarCmd()
	}

	m.ActiveOverlay = overlayNone
	m.Chat.EditingMessageIndex = currIdx
	return m, editInEditorCmd(messages[currIdx].Content)
}

func (m Model) regenerateFromMessage(currIdx int) (tea.Model, tea.Cmd) {
	m.Selector.IsSelecting = false
	messages := m.Session.GetMessages()
	if currIdx < 0 || currIdx >= len(messages) || !messages[currIdx].Type.IsRegeneratable() || !m.Session.Capabilities().Has(engine.CapRegenerate) {
		m.StatusBarMessage = "Selected message cannot be regenerated."
		m.ActiveOverlay = overlayNone
		if m.shouldFocusTextArea() {
			blinkCmd := m.Chat.TextArea.Focus()
			return m, tea.Batch(clearStatusBarCmd(), blinkCmd)
		}
		return m, clearStatusBarCmd()
	}

	if m.Chat.IsStreaming {
		m.Session.Cancel()
		m.Chat.IsStreaming = false
		m.Chat.EventSub = nil
		delete(m.Chat.SessionSubs, m.Session.GetID())
	}

	m.ActiveOverlay = overlayNone
	m.Chat.TextArea.Focus()
	m.ClearCache()
	eventChan, err := m.Session.Regenerate(currIdx)
	if err != nil {
		m.StatusBarMessage = fmt.Sprintf("Error regenerating: %v", err)
		return m, clearStatusBarCmd()
	}
	return m.startGenerationEvents(eventChan)
}

func (m Model) branchFromMessage(currIdx int) (tea.Model, tea.Cmd) {
	m.Selector.IsSelecting = false
	if !m.Session.Capabilities().Has(engine.CapBranch) {
		return m, nil
	}
	if m.Chat.IsStreaming {
		m.Session.Cancel()
		m.Chat.IsStreaming = false
		m.Chat.IsAIRendering = false
		m.Chat.PendingAIRender = false
		m.Chat.EventSub = nil
		delete(m.Chat.SessionSubs, m.Session.GetID())
		m.StatusText = ""
		m.State = stateIdle
	}

	messages := m.Session.GetMessages()
	endIdx := currIdx
	if endIdx >= 0 && endIdx < len(messages) && messages[endIdx].GroupID != "" {
		gid := messages[endIdx].GroupID
		for endIdx+1 < len(messages) && messages[endIdx+1].GroupID == gid {
			endIdx++
		}
	}

	m.syncSessionDraft()
	oldSess := m.Session
	newSess, err := m.Session.Branch(endIdx)
	if err != nil {
		m.StatusBarMessage = fmt.Sprintf("Error branching: %v", err)
		m.ActiveOverlay = overlayNone
		if m.shouldFocusTextArea() {
			blinkCmd := m.Chat.TextArea.Focus()
			return m, tea.Batch(clearStatusBarCmd(), blinkCmd)
		}
		return m, clearStatusBarCmd()
	}

	m.ActiveOverlay = overlayNone
	m.Session = newSess
	m.Chat.EventSub = nil
	m.ClearCache()
	m.syncActiveQueue()
	m.addActiveSession(newSess)
	m.AvailableCommands = newSess.GetSupportedCommands()
	m.CommandDescriptions = newSess.GetCommandDescriptions()
	sort.Strings(m.AvailableCommands)
	m.StatusBarMessage = "Branched to a new session."
	m.Chat.LastInteractionFailed = false
	m = m.restoreSessionDraft()
	m = m.updateLayout()
	m.syncViewport(0)
	m.Chat.Viewport.GotoBottom()
	var blinkCmd tea.Cmd
	if m.shouldFocusTextArea() {
		blinkCmd = m.Chat.TextArea.Focus()
	}
	return m, tea.Batch(
		clearStatusBarCmd(),
		blinkCmd,
		m.updateTokenCountCmd(),
		m.renderUncachedCmd(),
		m.retireSessionCmd(oldSess),
		saveConversationCmd(newSess),
	)
}

func (m Model) syncViewportToMessage(msgIdx int) Model {
	if line, ok := m.Chat.MessageLineOffsets[msgIdx]; ok {
		viewportHeight := m.Chat.Viewport.Height
		targetY := max(line-(viewportHeight/3), 0)
		m.Chat.Viewport.SetYOffset(targetY)
		m.Chat.AutoScroll = m.Chat.Viewport.AtBottom()
	}
	return m
}

func getSelectableIndices(messages []types.Message) []int {
	var indices []int
	for i, msg := range messages {
		if msg.Type.IsSelectable() {
			indices = append(indices, i)
		}
	}
	return indices
}

func getMessageCopyContent(msg types.Message) string {
	if msg.Type == types.ToolCallMessage && len(msg.ToolCalls) > 0 {
		var parts []string
		for _, tc := range msg.ToolCalls {
			switch tc.Name {
			case "write":
				if content := ExtractToolJSONField(tc.Arguments, "content"); content != "" {
					parts = append(parts, content)
					continue
				}
			case "edit":
				if newStr := ExtractToolJSONField(tc.Arguments, "new_string"); newStr != "" {
					parts = append(parts, newStr)
					continue
				}
			case "bash":
				if cmd := ExtractToolJSONField(tc.Arguments, "command"); cmd != "" {
					parts = append(parts, cmd)
					continue
				}
			}
			if tc.Arguments != "" {
				parts = append(parts, tc.Arguments)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n\n")
		}
	}
	if msg.Type == types.CompactedSummaryMessage {
		return strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(msg.Content), "<compacted-summary>"), "</compacted-summary>"))
	}
	if msg.Type == types.PDFMessage {
		if meta, ok := types.ParsePDFMetadata(msg.Content); ok {
			return fmt.Sprintf("Document: %s (path: %s, pages: %s)", meta.Filename, meta.Path, meta.Pages)
		}
		return msg.Content
	}
	return msg.Content
}

func getMessageSummary(msg types.Message) string {
	if msg.Type == types.ToolCallMessage && len(msg.ToolCalls) > 0 {
		var calls []string
		for _, tc := range msg.ToolCalls {
			name := tc.Name
			target := ExtractToolTarget(name, tc.Arguments)
			if target != "" {
				calls = append(calls, fmt.Sprintf("%s %s", name, target))
			} else {
				calls = append(calls, name)
			}
		}
		return strings.Join(calls, ", ")
	}

	if msg.Type == types.CompactedSummaryMessage {
		return "Compacted Summary Checkpoint"
	}

	if msg.Type == types.PDFMessage {
		if meta, ok := types.ParsePDFMetadata(msg.Content); ok {
			pagesStr := ""
			if meta.Pages != "" {
				pagesStr = fmt.Sprintf(" (p.%s)", meta.Pages)
			}
			if meta.PageCount > 0 {
				pageWord := "pages"
				if meta.PageCount == 1 {
					pageWord = "page"
				}
				return fmt.Sprintf("📄 %s%s (%d %s)", meta.Filename, pagesStr, meta.PageCount, pageWord)
			}
			return fmt.Sprintf("📄 %s%s", meta.Filename, pagesStr)
		}
		return "📄 Document: " + msg.Content
	}

	if msg.Type == types.ToolResultMessage {
		trimmed := strings.TrimSpace(msg.Content)
		if !strings.HasPrefix(trimmed, "Error:") && !strings.HasPrefix(trimmed, "cannot read") {
			lines := strings.Split(strings.TrimRight(msg.Content, "\r\n"), "\n")
			if len(lines) > 1 {
				return fmt.Sprintf("%d lines read", len(lines))
			}
		}
	}

	return getOneLineSummary(msg.Content)
}

func ExtractToolTarget(name, arguments string) string {
	trimmed := strings.TrimSpace(arguments)
	if trimmed == "" {
		return ""
	}

	path := ExtractToolJSONField(trimmed, "path")
	if path != "" {
		return TruncateSingleLine(path, 40)
	}

	cmd := ExtractToolJSONField(trimmed, "command")
	if cmd != "" {
		return TruncateSingleLine(cmd, 40)
	}

	url := ExtractToolJSONField(trimmed, "url")
	if url != "" {
		return TruncateSingleLine(url, 40)
	}

	query := ExtractToolJSONField(trimmed, "query")
	if query != "" {
		return TruncateSingleLine(query, 40)
	}

	return SummarizeToolArgs(trimmed)
}

func getOneLineSummary(content string) string {
	for line := range strings.SplitSeq(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			return trimmed
		}
	}
	return "(empty)"
}
