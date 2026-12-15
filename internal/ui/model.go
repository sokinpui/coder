package ui

import (
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/types"
	"github.com/sokinpui/coder/internal/ui/markdown"
)

const welcomeMessage = `Welcome to Coder!

- Press Enter for a new line in your prompt (or to run a command).
- Use Ctrl+J to send your message.
- Use Ctrl+E to edit your prompt in an external editor ($EDITOR).
- Use /model to open the model switcher.
- Use Ctrl+D and Ctrl+U to scroll the conversation.
- Use Ctrl+H to view conversation history.
- Press Ctrl+C twice to quit.
- During generation, press Ctrl+C to cancel.
- Type '/help' for a list of all commands and shortcuts.
`

type Model struct {
	Chat           ChatModel
	Selector       SelectorModel
	QuickView      *QuickViewModel
	ContextPreview ContextPreviewModel
	Btw            BtwModel
	CommandPalette CommandPaletteModel

	ActiveSessions      []engine.EngineSession
	Session             engine.EngineSession
	State               state
	ActiveOverlay       overlayMode
	OverlayStack        []overlayFrame
	Quitting            bool
	ConfirmRequest      *types.ToolConfirmRequest
	Height              int
	Width               int
	GlamourRenderer     *markdown.Renderer
	AvailableCommands   []string
	CommandDescriptions map[string]string
	StatusText          string
	StatusBarMessage    string
	TokenCount          int
	ToolMode            ToolViewMode
	KittyImage          bool
	TerminalIsDark      bool
}

func NewModel(sess engine.EngineSession, initialInput string) (Model, error) {
	themeMode := config.ThemeAuto
	if sess != nil && sess.GetConfig() != nil {
		themeMode = config.NormalizeTheme(sess.GetConfig().Theme)
	}
	terminalIsDark := true
	initialTheme := ResolveTheme(themeMode, terminalIsDark)
	ApplyTheme(initialTheme)
	markdown.SetTheme(initialTheme.Name)

	renderer, _ := markdown.NewRenderer(80)

	if len(sess.GetMessages()) == 0 {
		sess.AddMessages(types.Message{Type: types.InitMessage, Content: welcomeMessage})

		if dirMsg := project.DirInfo(); dirMsg != "" {
			sess.AddMessages(types.Message{Type: types.DirectoryMessage, Content: dirMsg})
		}
	}
	availableCommands := sess.GetSupportedCommands()
	commandDescriptions := sess.GetCommandDescriptions()
	sort.Strings(availableCommands)

	kittyImage := false
	if sess.GetConfig() != nil {
		kittyImage = sess.GetConfig().KittyImage
	}

	m := Model{
		ActiveSessions:      []engine.EngineSession{sess},
		Chat:                NewChat(initialInput),
		Selector:            NewSelector(),
		QuickView:           NewQuickView(),
		Btw:                 NewBtwModel(),
		CommandPalette:      NewCommandPalette(),
		Session:             sess,
		ActiveOverlay:       overlayNone,
		State:               stateIdle,
		GlamourRenderer:     renderer,
		AvailableCommands:   availableCommands,
		CommandDescriptions: commandDescriptions,
		ToolMode:            ToolViewCompact,
		KittyImage:          kittyImage,
		TerminalIsDark:      terminalIsDark,
	}
	return m, nil
}

func (m *Model) ClearCache() {
	m.Chat.RenderCache = make(map[int]markdown.CachedRender)
	m.Chat.ToolRenderCache = make(map[ToolCacheKey]string)
	m.Chat.PendingMdRenders = make(map[int]mdPendingKey)
	m.Chat.PendingToolRenders = make(map[ToolCacheKey]struct{})
	m.Chat.UncachedIndices = nil
	m.Chat.MsgLineSlices = nil
	m.Chat.RenderedLines = nil
	m.Chat.MessageSpans = nil
	m.Chat.MediaSpans = nil
	m.Chat.MessageLineOffsets = nil
	m.Chat.MsgLineMetas = nil
	m.Chat.LastRenderedWidth = 0
	m.Chat.LastStreamingTailStart = -1
	m.Chat.ViewportDirty = false
	m.Chat.DirtyFromMsg = 0
	m.Chat.Viewport.SetLines(nil)
	if m.Btw.RenderCache != nil {
		clear(m.Btw.RenderCache)
	}
	if m.QuickView != nil {
		m.QuickView.needsRender = true
		m.QuickView.Selection = TextSelection{}
	}
	m.ContextPreview.needsRender = true
	m.ContextPreview.Selection = TextSelection{}
	for _, frame := range m.OverlayStack {
		if frame.quickView != nil {
			frame.quickView.needsRender = true
			frame.quickView.Selection = TextSelection{}
		}
		if frame.contextPreview != nil {
			frame.contextPreview.needsRender = true
			frame.contextPreview.Selection = TextSelection{}
		}
	}
}

func (m *Model) PruneCacheAfter(idx int) {
	for k := range m.Chat.RenderCache {
		if k > idx {
			delete(m.Chat.RenderCache, k)
		}
	}
}

func (m *Model) RemapCacheOnDelete(deletedIndices []int, totalOld int) {
	toDelete := make(map[int]struct{}, len(deletedIndices))
	for _, idx := range deletedIndices {
		toDelete[idx] = struct{}{}
	}

	newRenderCache := make(map[int]markdown.CachedRender)
	newIdx := 0
	for oldIdx := range totalOld {
		if _, deleted := toDelete[oldIdx]; !deleted {
			if cached, ok := m.Chat.RenderCache[oldIdx]; ok {
				newRenderCache[newIdx] = cached
			}
			newIdx++
		}
	}
	m.Chat.RenderCache = newRenderCache
	m.Chat.MsgLineSlices = nil
	m.Chat.UncachedIndices = nil
	clear(m.Chat.PendingMdRenders)
	clear(m.Chat.PendingToolRenders)
}

func (m Model) renderUncachedCmd() tea.Cmd {
	if m.Session == nil {
		return nil
	}
	messages := m.Session.GetMessages()
	width := m.Chat.Viewport.Width
	startIdx, endIdx := visibleMessageIndexRange(
		messages,
		m.Chat.MessageSpans,
		len(m.Chat.RenderedLines),
		m.Chat.Viewport.YOffset,
		m.Chat.Viewport.Height,
		m.Chat.AutoScroll,
	)
	mdCmd := renderUncachedMessagesCmd(
		m.Session.GetID(),
		messages,
		startIdx,
		endIdx,
		m.Chat.RenderCache,
		m.Chat.PendingMdRenders,
		width,
		m.Chat.IsStreaming,
	)
	toolCmd := renderUncachedToolsCmd(
		m.Session.GetID(),
		messages,
		startIdx,
		endIdx,
		m.Chat.ToolRenderCache,
		m.Chat.PendingToolRenders,
		m.ToolMode,
		width,
		m.Chat.IsStreaming,
	)
	mediaCmd := m.renderUncachedMediaCmd()
	return tea.Batch(mdCmd, toolCmd, mediaCmd)
}

func (m Model) renderUncachedVisibleCmd() tea.Cmd {
	if m.Session == nil {
		return nil
	}
	if m.Chat.RenderedLines != nil && len(m.Chat.UncachedIndices) == 0 {
		return nil
	}
	messages := m.Session.GetMessages()
	width := m.Chat.Viewport.Width
	startIdx, endIdx := visibleMessageIndexRange(
		messages,
		m.Chat.MessageSpans,
		len(m.Chat.RenderedLines),
		m.Chat.Viewport.YOffset,
		m.Chat.Viewport.Height,
		m.Chat.AutoScroll,
	)
	if m.Chat.RenderedLines != nil && !hasUncachedInRange(m.Chat.UncachedIndices, startIdx, endIdx) {
		return nil
	}
	mdCmd := renderUncachedMessagesCmd(
		m.Session.GetID(),
		messages,
		startIdx,
		endIdx,
		m.Chat.RenderCache,
		m.Chat.PendingMdRenders,
		width,
		m.Chat.IsStreaming,
	)
	toolCmd := renderUncachedToolsCmd(
		m.Session.GetID(),
		messages,
		startIdx,
		endIdx,
		m.Chat.ToolRenderCache,
		m.Chat.PendingToolRenders,
		m.ToolMode,
		width,
		m.Chat.IsStreaming,
	)
	mediaCmd := m.renderUncachedVisibleMediaCmd()
	return tea.Batch(mdCmd, toolCmd, mediaCmd)
}

func hasUncachedInRange(uncached map[int]struct{}, startIdx, endIdx int) bool {
	for idx := range uncached {
		if idx >= startIdx && idx < endIdx {
			return true
		}
	}
	return false
}

func (m Model) renderUncachedMediaCmd() tea.Cmd {
	if !m.KittyImage || m.Session == nil {
		return nil
	}
	return renderUncachedMediaCmd(
		m.Session.GetID(),
		m.Session.GetMessages(),
		m.Chat.Viewport.Width,
		m.Chat.MessageLineOffsets,
		len(m.Chat.RenderedLines),
		m.Chat.Viewport.YOffset,
		m.Chat.Viewport.Height,
		m.Chat.AutoScroll,
	)
}

func (m Model) renderUncachedVisibleMediaCmd() tea.Cmd {
	if !m.KittyImage || m.Session == nil {
		return nil
	}
	return renderUncachedMediaWithScopeCmd(
		m.Session.GetID(),
		m.Session.GetMessages(),
		m.Chat.Viewport.Width,
		m.Chat.MessageLineOffsets,
		len(m.Chat.RenderedLines),
		m.Chat.Viewport.YOffset,
		m.Chat.Viewport.Height,
		m.Chat.AutoScroll,
		true,
	)
}

func (m Model) updateTokenCountCmd() tea.Cmd {
	if m.Session == nil {
		return nil
	}
	sess := m.Session
	sessID := sess.GetID()
	return func() tea.Msg {
		count := sess.TokenCount()
		return tokenCountResultMsg{sessID: sessID, count: count}
	}
}

func (m *Model) addActiveSession(sess engine.EngineSession) {
	for i, s := range m.ActiveSessions {
		if s.GetID() == sess.GetID() {
			m.ActiveSessions[i] = sess
			return
		}
		// If a session with the same history file is already active, replace it.
		if sess.GetHistoryFilename() != "" && s.GetHistoryFilename() == sess.GetHistoryFilename() {
			m.ActiveSessions[i] = sess
			return
		}
	}
	m.ActiveSessions = append(m.ActiveSessions, sess)
}

func (m *Model) removeActiveSession(id string) {
	if id == "" {
		return
	}
	filtered := m.ActiveSessions[:0]
	for _, s := range m.ActiveSessions {
		if s != nil && s.GetID() != id {
			filtered = append(filtered, s)
		}
	}
	m.ActiveSessions = filtered
}

func (m *Model) retireSessionCmd(oldSess engine.EngineSession) tea.Cmd {
	if oldSess == nil {
		return nil
	}
	if m.Session != nil && oldSess.GetID() == m.Session.GetID() {
		return nil
	}
	if oldSess.IsStreaming() {
		return nil
	}
	if oldSess.HasChatHistory() || oldSess.GetHistoryFilename() != "" || len(oldSess.GetQueuedPrompts()) > 0 {
		return saveConversationCmd(oldSess)
	}
	if strings.TrimSpace(oldSess.GetDraftInput()) != "" {
		return nil
	}
	oldSess.ReleaseMemory()
	m.removeActiveSession(oldSess.GetID())
	return nil
}

func (m Model) switchSessionByID(id string) tea.Cmd {
	for _, sess := range m.ActiveSessions {
		if sess.GetID() == id {
			return func() tea.Msg { return switchActiveSessionMsg{sess: sess} }
		}
	}
	return nil
}

func (m Model) getSessionByID(id string) engine.EngineSession {
	if id == "" {
		return m.Session
	}
	if m.Session != nil && m.Session.GetID() == id {
		return m.Session
	}
	for _, s := range m.ActiveSessions {
		if s.GetID() == id {
			return s
		}
	}
	return nil
}

func (m Model) Keymap() config.Keymap {
	if m.Session != nil && m.Session.Capabilities().Has(engine.CapToolLoop) {
		return m.Session.GetConfig().Agent.Keymap
	}
	if m.Session != nil {
		return m.Session.GetConfig().Coder.Keymap
	}
	return config.DefaultKeymap()
}

func (m Model) canInputWhileStreaming() bool {
	return m.Session != nil && m.Session.Capabilities().Has(engine.CapToolLoop)
}

func (m Model) shouldFocusTextArea() bool {
	if m.ActiveOverlay != overlayNone {
		return false
	}
	return m.State == stateIdle || m.canInputWhileStreaming()
}

func (m Model) currentQueuedPrompts() []string {
	if m.Session == nil {
		return m.Chat.QueuedPrompts
	}
	return m.Session.GetQueuedPrompts()
}

func (m *Model) setQueuedPrompts(prompts []string) {
	if m.Session != nil {
		m.Session.SetQueuedPrompts(prompts)
	}
	m.Chat.QueuedPrompts = append([]string(nil), prompts...)
}

func (m *Model) enqueuePrompt(prompt string) {
	m.setQueuedPrompts(append(append([]string(nil), m.currentQueuedPrompts()...), prompt))
}

func (m *Model) syncActiveQueue() {
	m.Chat.QueuedPrompts = m.currentQueuedPrompts()
}

func (m *Model) syncSessionDraft() {
	if m.Session == nil {
		return
	}
	m.Session.SetDraftInput(m.Chat.TextArea.Value())
}

func (m Model) restoreSessionDraft() Model {
	draft := ""
	if m.Session != nil {
		draft = m.Session.GetDraftInput()
	}
	m.Chat.TextArea.SetValue(draft)
	m.Chat.TextArea.CursorEnd()
	m.Chat.ShowPalette = false
	m.Chat.PaletteFilteredCommands = nil
	m.Chat.PaletteFilteredArguments = nil
	m.Chat.PaletteCursor = 0
	m.Chat.PaletteOffset = 0
	return m.updatePalette()
}

func (m *Model) resetInput() {
	m.Chat.TextArea.Reset()
	if m.Session != nil {
		m.Session.SetDraftInput("")
	}
}

func (m Model) needsSpinner() bool {
	if m.Chat.IsFetchingModels {
		return true
	}
	if m.Chat.IsPastingImage {
		return true
	}
	if m.Btw.IsStreaming {
		return true
	}
	if m.hasLoadingSelector() {
		return true
	}
	for _, s := range m.ActiveSessions {
		if s.IsStreaming() {
			return true
		}
	}
	switch m.State {
	case stateAsking, stateThinking, stateGenerating:
		return true
	default:
		return false
	}
}

func (m Model) configuredThemeMode() string {
	if m.Session != nil && m.Session.GetConfig() != nil {
		return config.NormalizeTheme(m.Session.GetConfig().Theme)
	}
	return config.ThemeAuto
}

func (m *Model) applyActiveTheme() tea.Cmd {
	target := ResolveTheme(m.configuredThemeMode(), m.TerminalIsDark)
	current := ActiveTheme()
	themeChanged := current.Name != target.Name || current.IsDark != target.IsDark
	mdChanged := markdown.SetTheme(target.Name)
	if !themeChanged && !mdChanged {
		return nil
	}

	ApplyTheme(target)
	m.Chat.Spinner.Spinner = TypingSpinner
	m.Chat.Spinner.Style = GeneratingStatusStyle
	m.Selector.RefreshTheme()
	m.CommandPalette.RefreshTheme()
	for i := range m.OverlayStack {
		if m.OverlayStack[i].selector != nil {
			m.OverlayStack[i].selector.RefreshTheme()
		}
		if m.OverlayStack[i].commandPalette != nil {
			m.OverlayStack[i].commandPalette.RefreshTheme()
		}
	}
	m.ClearCache()
	if renderer, err := markdown.NewRenderer(m.Chat.Viewport.Width); err == nil {
		m.GlamourRenderer = renderer
	}
	m.syncViewport(0)
	if m.Chat.AutoScroll {
		m.Chat.Viewport.GotoBottom()
	}
	return m.renderUncachedCmd()
}

type quickViewRect struct {
	modalX int
	modalY int
	modalW int
	modalH int
	vpX    int
	vpY    int
	vpW    int
	vpH    int
}

func (m Model) quickViewBounds() quickViewRect {
	if m.Width <= 0 || m.Height <= 0 {
		return quickViewRect{}
	}
	modalW := min(m.Width, max(20, m.Width*3/4))
	modalH := min(m.Height, max(6, m.Height*3/4))
	modalX := clamp((m.Width-modalW)/2, 0, max(0, m.Width-modalW))
	modalY := clamp((m.Height-modalH)/2, 0, max(0, m.Height-modalH))

	leftInset := PaletteContainerStyle.GetBorderLeftSize() + PaletteContainerStyle.GetPaddingLeft()
	topInset := PaletteContainerStyle.GetBorderTopSize() + PaletteContainerStyle.GetPaddingTop()

	vpW := max(1, modalW-PaletteContainerStyle.GetHorizontalFrameSize())
	vpH := max(1, modalH-PaletteContainerStyle.GetVerticalFrameSize())

	return quickViewRect{
		modalX: modalX,
		modalY: modalY,
		modalW: modalW,
		modalH: modalH,
		vpX:    modalX + leftInset,
		vpY:    modalY + topInset,
		vpW:    vpW,
		vpH:    vpH,
	}
}

type screenRect struct {
	x int
	y int
	w int
	h int
}

func (r screenRect) contains(px, py int) bool {
	return px >= r.x && px < r.x+r.w && py >= r.y && py < r.y+r.h
}

func (m Model) inputBoxRect() screenRect {
	boxH := m.Chat.TextArea.Height() + TextAreaContainerStyle.GetVerticalFrameSize()
	return screenRect{
		x: 0,
		y: m.Chat.Viewport.Height,
		w: m.Width,
		h: boxH,
	}
}

func (m Model) inputContentRect() screenRect {
	box := m.inputBoxRect()
	leftInset := TextAreaContainerStyle.GetBorderLeftSize() + TextAreaContainerStyle.GetPaddingLeft()
	topInset := TextAreaContainerStyle.GetBorderTopSize() + TextAreaContainerStyle.GetPaddingTop()
	return screenRect{
		x: box.x + leftInset,
		y: box.y + topInset,
		w: max(1, m.Chat.TextArea.Width()),
		h: max(1, m.Chat.TextArea.Height()),
	}
}

func (m Model) isSelectionDragging() bool {
	if m.ActiveOverlay == overlayQuickView && m.QuickView != nil {
		return m.QuickView.Selection.Dragging
	}
	if m.ActiveOverlay == overlayContextPreview {
		return m.ContextPreview.Selection.Dragging
	}
	if m.ActiveOverlay == overlayBtw && m.Btw.Active {
		return m.Btw.Input.IsSelectionDragging()
	}
	if m.ActiveOverlay == overlayNone {
		return m.Chat.Selection.Dragging || m.Chat.TextArea.IsSelectionDragging()
	}
	return false
}

func (m Model) isSelectionAtScrollEdge(mouseY int) (bool, bool) {
	if m.ActiveOverlay == overlayQuickView && m.QuickView != nil {
		rect := m.quickViewBounds()
		atTop := mouseY <= rect.vpY && m.QuickView.Viewport.YOffset > 0
		atBottom := mouseY >= rect.vpY+rect.vpH-1 && !m.QuickView.Viewport.AtBottom()
		return atTop, atBottom
	}
	if m.ActiveOverlay == overlayContextPreview {
		rect := m.ContextPreview.bounds(m.Width, m.Height)
		atTop := mouseY <= rect.vpY && m.ContextPreview.Viewport.YOffset > 0
		atBottom := mouseY >= rect.vpY+rect.vpH-1 && !m.ContextPreview.Viewport.AtBottom()
		return atTop, atBottom
	}
	if m.ActiveOverlay == overlayBtw && m.Btw.Active && m.Btw.Input.IsSelectionDragging() {
		_, content := m.btwInputBounds()
		atTop := mouseY < content.y && m.Btw.Input.CanScrollUp()
		atBottom := mouseY >= content.y+content.h && m.Btw.Input.CanScrollDown()
		return atTop, atBottom
	}
	if m.ActiveOverlay == overlayNone && m.Chat.TextArea.IsSelectionDragging() {
		content := m.inputContentRect()
		atTop := mouseY < content.y && m.Chat.TextArea.CanScrollUp()
		atBottom := mouseY >= content.y+content.h && m.Chat.TextArea.CanScrollDown()
		return atTop, atBottom
	}
	vpHeight := m.Chat.Viewport.Height
	atTop := mouseY <= 0 && m.Chat.Viewport.YOffset > 0
	atBottom := mouseY >= vpHeight-1 && !m.Chat.Viewport.AtBottom()
	return atTop, atBottom
}
