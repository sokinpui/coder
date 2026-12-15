package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/commands"
	"github.com/sokinpui/coder/internal/engine/history"
	"github.com/sokinpui/coder/internal/types"
)

type confirmRecord struct {
	callID   string
	response types.ToolConfirmResponse
}

type mockOverlaySession struct {
	id           string
	mode         string
	title        string
	caps         engine.Capability
	cfg          *config.Config
	messages     []types.Message
	contextFiles []string
	queued       []string
	draft        string
	streaming    bool
	confirms     []confirmRecord
}

var (
	_ engine.EngineSession     = (*mockOverlaySession)(nil)
	_ engine.ContextController = (*mockOverlaySession)(nil)
	_ engine.ToolApprover      = (*mockOverlaySession)(nil)
	_ engine.SideQuestioner    = (*mockOverlaySession)(nil)
)

func newMockOverlaySession(mode string, caps engine.Capability) *mockOverlaySession {
	cfg := config.DefaultConfig()
	cfg.AvailableModels = []string{"model-a", "model-b"}
	return &mockOverlaySession{
		id:           "sess-" + mode,
		mode:         mode,
		title:        "Test Session",
		caps:         caps,
		cfg:          &cfg,
		contextFiles: []string{"main.go", "internal/ui/model.go"},
		messages: []types.Message{
			{ID: "m1", Type: types.UserMessage, Content: "hello"},
			{ID: "m2", Type: types.AIMessage, Content: "world"},
		},
	}
}

func (s *mockOverlaySession) GetID() string                  { return s.id }
func (s *mockOverlaySession) GetMode() string                { return s.mode }
func (s *mockOverlaySession) GetTitle() string               { return s.title }
func (s *mockOverlaySession) SetTitle(title string)          { s.title = title }
func (s *mockOverlaySession) IsTitleGenerated() bool         { return true }
func (s *mockOverlaySession) GetInstruction() string         { return "" }
func (s *mockOverlaySession) GetCreatedAt() time.Time        { return time.Unix(0, 0) }
func (s *mockOverlaySession) GetHistoryFilename() string     { return "" }
func (s *mockOverlaySession) Capabilities() engine.Capability { return s.caps }
func (s *mockOverlaySession) GenerateTitle(context.Context, string) string {
	return s.title
}

func (s *mockOverlaySession) GetMessages() []types.Message {
	out := make([]types.Message, len(s.messages))
	copy(out, s.messages)
	return out
}

func (s *mockOverlaySession) AddMessages(msg ...types.Message) {
	s.messages = append(s.messages, msg...)
}

func (s *mockOverlaySession) PrependMessages(msg ...types.Message) {
	s.messages = append(msg, s.messages...)
}

func (s *mockOverlaySession) ReplaceLastMessage(msg types.Message) {
	if len(s.messages) > 0 {
		s.messages[len(s.messages)-1] = msg
	}
}

func (s *mockOverlaySession) GetPrompt() []types.Message { return s.GetMessages() }

func (s *mockOverlaySession) DeleteMessages(indices []int) {}

func (s *mockOverlaySession) EditMessage(int, string) error { return nil }

func (s *mockOverlaySession) TokenCount() int { return 42 }

func (s *mockOverlaySession) GetReasoningEffort() string { return s.cfg.Coder.ReasoningEffort }

func (s *mockOverlaySession) SetReasoningEffort(effort string) {
	s.cfg.Coder.ReasoningEffort = effort
	s.cfg.Agent.ReasoningEffort = effort
}

func (s *mockOverlaySession) SetModel(model string) {
	s.cfg.Coder.ModelCode = model
	s.cfg.Agent.ModelCode = model
}

func (s *mockOverlaySession) GetQueuedPrompts() []string {
	return append([]string(nil), s.queued...)
}

func (s *mockOverlaySession) SetQueuedPrompts(prompts []string) {
	s.queued = append([]string(nil), prompts...)
}

func (s *mockOverlaySession) GetDraftInput() string { return s.draft }
func (s *mockOverlaySession) SetDraftInput(d string) { s.draft = d }
func (s *mockOverlaySession) ReleaseMemory()         {}

func (s *mockOverlaySession) Submit(context.Context, string) (<-chan types.SessionEvent, error) {
	ch := make(chan types.SessionEvent)
	close(ch)
	return ch, nil
}

func (s *mockOverlaySession) Cancel()         { s.streaming = false }
func (s *mockOverlaySession) IsStreaming() bool { return s.streaming }

func (s *mockOverlaySession) GetSupportedCommands() []string {
	return commands.GetCommandsForSession(s)
}

func (s *mockOverlaySession) GetCommandDescriptions() map[string]string {
	return commands.GetCommandDescriptions()
}

func (s *mockOverlaySession) GetCommandSuggestions(cmdName, prefix string) []string {
	return commands.GetCommandArgumentSuggestions(cmdName, s, prefix)
}

func (s *mockOverlaySession) ExecuteCommand(input string) (engine.CommandOutput, bool) {
	out, _, ok := commands.ProcessCommand(input, s)
	return out, ok
}

func (s *mockOverlaySession) CreateNew(mode string) (engine.EngineSession, error) {
	if mode == "" {
		mode = s.mode
	}
	return newMockOverlaySession(mode, s.caps), nil
}

func (s *mockOverlaySession) Compact(context.Context, string) (engine.EngineSession, string, error) {
	return s, "", nil
}

func (s *mockOverlaySession) SaveConversation() error           { return nil }
func (s *mockOverlaySession) LoadConversation(string) error     { return nil }
func (s *mockOverlaySession) Branch(int) (engine.EngineSession, error) {
	return newMockOverlaySession(s.mode, s.caps), nil
}
func (s *mockOverlaySession) Regenerate(int) (<-chan types.SessionEvent, error) {
	ch := make(chan types.SessionEvent)
	close(ch)
	return ch, nil
}
func (s *mockOverlaySession) GetHistoryManager() *history.Manager { return nil }
func (s *mockOverlaySession) GetConfig() *config.Config           { return s.cfg }
func (s *mockOverlaySession) ReloadConfig() error                 { return nil }
func (s *mockOverlaySession) HasChatHistory() bool                { return len(s.messages) > 0 }

func (s *mockOverlaySession) LoadContext() error              { return nil }
func (s *mockOverlaySession) GetContextFiles() []string       { return append([]string(nil), s.contextFiles...) }
func (s *mockOverlaySession) SetContextFiles(files []string)  { s.contextFiles = append([]string(nil), files...) }

func (s *mockOverlaySession) RespondToolConfirmation(callID string, response types.ToolConfirmResponse) error {
	s.confirms = append(s.confirms, confirmRecord{callID: callID, response: response})
	return nil
}

func (s *mockOverlaySession) SnapshotMessages() ([]types.Message, error) {
	return s.GetMessages(), nil
}

func (s *mockOverlaySession) AskSideQuestion(context.Context, []types.Message) (<-chan types.StreamChunk, error) {
	ch := make(chan types.StreamChunk)
	return ch, nil
}

func newTestOverlayModel(t *testing.T, mode string, caps engine.Capability) (Model, *mockOverlaySession) {
	t.Helper()
	sess := newMockOverlaySession(mode, caps)
	m, err := NewModel(sess, "")
	if err != nil {
		t.Fatalf("NewModel failed: %v", err)
	}
	m.Chat.IsFetchingModels = false
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	return m, sess
}

func updateModel(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	next, _ := m.Update(msg)
	updated, ok := next.(Model)
	if !ok {
		t.Fatalf("expected Model from Update, got %T", next)
	}
	return updated
}

func sendCtrlKey(t *testing.T, m Model, r rune) Model {
	t.Helper()
	return updateModel(t, m, tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl})
}

func sendSpecialKey(t *testing.T, m Model, code rune) Model {
	t.Helper()
	return updateModel(t, m, tea.KeyPressMsg{Code: code})
}

func typeText(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		m = updateModel(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

func TestOverlayStackLIFOAndFocusRestoration(t *testing.T) {
	caps := engine.CapContextFiles | engine.CapBranch | engine.CapModelSwitch | engine.CapITF
	m, _ := newTestOverlayModel(t, engine.ModeCoder, caps)

	if !m.Chat.TextArea.Focused() {
		t.Fatalf("expected main textarea to start focused")
	}

	m = sendCtrlKey(t, m, 'l')
	if m.ActiveOverlay != overlayQuickView || m.QuickView.Tag != "list" {
		t.Fatalf("expected QuickView(/list), got mode=%v tag=%q", m.ActiveOverlay, m.QuickView.Tag)
	}
	if len(m.OverlayStack) != 0 {
		t.Fatalf("expected empty stack after first overlay, got %d", len(m.OverlayStack))
	}
	if m.Chat.TextArea.Focused() {
		t.Fatalf("expected main textarea to blur when overlay opens")
	}

	m = sendCtrlKey(t, m, 'h')
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "history" {
		t.Fatalf("expected history selector, got mode=%v tag=%q", m.ActiveOverlay, m.Selector.Tag)
	}
	if len(m.OverlayStack) != 1 || m.OverlayStack[0].mode != overlayQuickView {
		t.Fatalf("expected [overlayQuickView] on stack, got %+v", m.OverlayStack)
	}

	m = sendCtrlKey(t, m, 'b')
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "atomic" {
		t.Fatalf("expected atomic selector, got mode=%v tag=%q", m.ActiveOverlay, m.Selector.Tag)
	}
	if len(m.OverlayStack) != 2 || m.OverlayStack[1].mode != overlaySelector || m.OverlayStack[1].selector.Tag != "history" {
		t.Fatalf("expected history selector on top of stack, got %+v", m.OverlayStack)
	}

	m = sendCtrlKey(t, m, 'p')
	if m.ActiveOverlay != overlayCommandPalette {
		t.Fatalf("expected command palette, got %v", m.ActiveOverlay)
	}
	if !m.CommandPalette.Input.Focused() {
		t.Fatalf("expected command palette input focused")
	}
	if len(m.OverlayStack) != 3 {
		t.Fatalf("expected stack depth 3, got %d", len(m.OverlayStack))
	}

	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "atomic" {
		t.Fatalf("expected pop back to atomic selector, got mode=%v tag=%q", m.ActiveOverlay, m.Selector.Tag)
	}

	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "history" {
		t.Fatalf("expected pop back to history selector, got mode=%v tag=%q", m.ActiveOverlay, m.Selector.Tag)
	}

	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlayQuickView || m.QuickView.Tag != "list" {
		t.Fatalf("expected pop back to QuickView(/list), got mode=%v tag=%q", m.ActiveOverlay, m.QuickView.Tag)
	}

	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlayNone || len(m.OverlayStack) != 0 {
		t.Fatalf("expected all overlays closed, got mode=%v stack=%d", m.ActiveOverlay, len(m.OverlayStack))
	}
	if !m.Chat.TextArea.Focused() {
		t.Fatalf("expected main textarea focus restored after closing all overlays")
	}
}

func TestSameTypeOverlayNestingPreservesUnderlyingState(t *testing.T) {
	caps := engine.CapContextFiles | engine.CapBranch | engine.CapModelSwitch
	m, _ := newTestOverlayModel(t, engine.ModeCoder, caps)

	m = sendCtrlKey(t, m, 'l')
	if m.ActiveOverlay != overlayQuickView || m.QuickView.Tag != "list" {
		t.Fatalf("expected QuickView(/list), got mode=%v tag=%q", m.ActiveOverlay, m.QuickView.Tag)
	}
	listText := strings.Join(m.QuickView.renderedLines, "\n")
	if !strings.Contains(listText, "main.go") {
		t.Fatalf("expected QuickView(/list) to render context file main.go, got %q", listText)
	}

	m = sendCtrlKey(t, m, 'p')
	m = typeText(t, m, "help")
	m = sendSpecialKey(t, m, tea.KeyEnter)

	if m.ActiveOverlay != overlayQuickView || m.QuickView.Tag != "help" {
		t.Fatalf("expected nested QuickView(/help), got mode=%v tag=%q", m.ActiveOverlay, m.QuickView.Tag)
	}
	if len(m.OverlayStack) != 1 || m.OverlayStack[0].mode != overlayQuickView || m.OverlayStack[0].quickView.Tag != "list" {
		t.Fatalf("expected underlying QuickView(/list) preserved on stack, got %+v", m.OverlayStack)
	}
	helpText := strings.Join(m.QuickView.renderedLines, "\n")
	if !strings.Contains(helpText, "Coder Help") {
		t.Fatalf("expected QuickView(/help) content, got %q", helpText)
	}

	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlayQuickView || m.QuickView.Tag != "list" {
		t.Fatalf("expected pop back to QuickView(/list), got mode=%v tag=%q", m.ActiveOverlay, m.QuickView.Tag)
	}
	restoredListText := strings.Join(m.QuickView.renderedLines, "\n")
	if !strings.Contains(restoredListText, "main.go") {
		t.Fatalf("expected underlying QuickView(/list) content preserved, got %q", restoredListText)
	}

	m = sendCtrlKey(t, m, 'h')
	m = sendCtrlKey(t, m, 'p')
	m = typeText(t, m, "model")
	m = sendSpecialKey(t, m, tea.KeyEnter)

	if m.ActiveOverlay != overlaySelector || !m.Selector.IsSearching || m.Selector.Tag == "history" {
		t.Fatalf("expected model selector on top of history selector, got tag=%q searching=%v", m.Selector.Tag, m.Selector.IsSearching)
	}
	if len(m.OverlayStack) != 2 || m.OverlayStack[1].selector.Tag != "history" {
		t.Fatalf("expected history selector below model selector, got %+v", m.OverlayStack)
	}

	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "history" || m.Selector.IsSearching {
		t.Fatalf("expected pop back to history selector, got tag=%q searching=%v", m.Selector.Tag, m.Selector.IsSearching)
	}
}

func TestShortcutToggleCloseAndKeyPrecedence(t *testing.T) {
	caps := engine.CapContextFiles | engine.CapBranch | engine.CapModelSwitch
	m, _ := newTestOverlayModel(t, engine.ModeCoder, caps)

	m = sendCtrlKey(t, m, 'l')
	m = sendCtrlKey(t, m, 'h')
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "history" {
		t.Fatalf("expected history selector")
	}

	m = sendCtrlKey(t, m, 'h')
	if m.ActiveOverlay != overlayQuickView || m.QuickView.Tag != "list" {
		t.Fatalf("expected Ctrl+H to toggle-close history back to QuickView, got mode=%v tag=%q", m.ActiveOverlay, m.QuickView.Tag)
	}

	m = sendCtrlKey(t, m, 'b')
	if m.ActiveOverlay != overlayQuickView {
		t.Fatalf("expected Ctrl+B inside QuickView to page-scroll rather than open branch overlay, got %v", m.ActiveOverlay)
	}
	m = sendCtrlKey(t, m, 'f')
	if m.ActiveOverlay != overlayQuickView {
		t.Fatalf("expected Ctrl+F inside QuickView to page-scroll rather than open finder overlay, got %v", m.ActiveOverlay)
	}

	m = sendCtrlKey(t, m, 'l')
	if m.ActiveOverlay != overlayNone {
		t.Fatalf("expected Ctrl+L to toggle-close QuickView to overlayNone, got %v", m.ActiveOverlay)
	}

	m = sendCtrlKey(t, m, 't')
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "addfile" {
		t.Fatalf("expected addfile selector, got mode=%v tag=%q", m.ActiveOverlay, m.Selector.Tag)
	}
	m = sendCtrlKey(t, m, 't')
	if m.ActiveOverlay != overlayNone {
		t.Fatalf("expected Ctrl+T to toggle-close addfile selector, got %v", m.ActiveOverlay)
	}

	m = sendCtrlKey(t, m, 'f')
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "finder" {
		t.Fatalf("expected finder selector, got mode=%v tag=%q", m.ActiveOverlay, m.Selector.Tag)
	}
	m = sendCtrlKey(t, m, 'f')
	if m.ActiveOverlay != overlayNone {
		t.Fatalf("expected Ctrl+F to toggle-close finder selector, got %v", m.ActiveOverlay)
	}
}

func TestBtwPreservedAcrossOverlaysAndPromotedFromStack(t *testing.T) {
	caps := engine.CapContextFiles | engine.CapBranch | engine.CapModelSwitch | engine.CapToolLoop | engine.CapToolToggle
	m, _ := newTestOverlayModel(t, engine.ModeAgent, caps)

	var ok bool
	m, _, ok = m.openBtwOverlay("first side question")
	if !ok || m.ActiveOverlay != overlayBtw || !m.Btw.Active {
		t.Fatalf("expected btw overlay active")
	}
	if len(m.Btw.Messages) != 1 || m.Btw.Messages[0].Content != "first side question" {
		t.Fatalf("expected btw question recorded, got %+v", m.Btw.Messages)
	}

	m = sendCtrlKey(t, m, 'b')
	if m.ActiveOverlay != overlayBtw {
		t.Fatalf("expected Ctrl+B inside Btw to act on input, not open branch overlay")
	}

	m = sendCtrlKey(t, m, 'l')
	if m.ActiveOverlay != overlayQuickView {
		t.Fatalf("expected QuickView over Btw, got %v", m.ActiveOverlay)
	}
	if m.Btw.Input.Focused() {
		t.Fatalf("expected Btw input blurred while QuickView is on top")
	}
	if !m.Btw.Active || len(m.Btw.Messages) != 1 {
		t.Fatalf("expected Btw state preserved while stacked")
	}

	m = sendCtrlKey(t, m, 'p')
	if m.ActiveOverlay != overlayCommandPalette {
		t.Fatalf("expected CommandPalette over QuickView over Btw, got %v", m.ActiveOverlay)
	}
	if len(m.OverlayStack) != 2 {
		t.Fatalf("expected stack depth 2, got %d", len(m.OverlayStack))
	}

	m = sendCtrlKey(t, m, 'p')
	if m.ActiveOverlay != overlayQuickView {
		t.Fatalf("expected Ctrl+P to close CommandPalette back to QuickView, got %v", m.ActiveOverlay)
	}

	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlayBtw || !m.Btw.Input.Focused() {
		t.Fatalf("expected pop back to focused Btw, got mode=%v focused=%v", m.ActiveOverlay, m.Btw.Input.Focused())
	}

	m = sendCtrlKey(t, m, 'l')
	m = sendCtrlKey(t, m, 'p')
	m = typeText(t, m, "btw follow up")
	m = sendSpecialKey(t, m, tea.KeyEnter)

	if m.ActiveOverlay != overlayBtw {
		t.Fatalf("expected /btw from palette to promote Btw to active, got %v", m.ActiveOverlay)
	}
	if m.hasOverlayInStack(overlayBtw) {
		t.Fatalf("expected no duplicate overlayBtw on stack, got %+v", m.OverlayStack)
	}
	if len(m.OverlayStack) != 1 || m.OverlayStack[0].mode != overlayQuickView {
		t.Fatalf("expected QuickView preserved underneath promoted Btw, got %+v", m.OverlayStack)
	}
	if len(m.Btw.Messages) != 1 {
		t.Fatalf("expected existing streaming Btw messages preserved when already streaming")
	}

	m.Btw.IsStreaming = false
	m = sendCtrlKey(t, m, 'p')
	m = typeText(t, m, "btw second question")
	m = sendSpecialKey(t, m, tea.KeyEnter)
	if len(m.Btw.Messages) != 2 || m.Btw.Messages[1].Content != "second question" {
		t.Fatalf("expected follow-up appended to existing Btw conversation, got %+v", m.Btw.Messages)
	}
}

func TestConfirmOverlayStackingAndCleanup(t *testing.T) {
	caps := engine.CapContextFiles | engine.CapToolLoop | engine.CapToolToggle
	m, sess := newTestOverlayModel(t, engine.ModeAgent, caps)

	sub := make(chan types.SessionEvent, 4)
	m, _ = m.startGenerationEvents(sub)
	m, _, _ = m.openBtwOverlay("")

	req := &types.ToolConfirmRequest{
		CallID:    "call_1",
		ToolName:  "bash",
		Arguments: `{"command":"echo hi"}`,
	}
	m = updateModel(t, m, sessionEventMsg{
		sessID: sess.GetID(),
		sub:    sub,
		event: types.SessionEvent{
			Kind:    types.EventToolConfirm,
			Confirm: req,
		},
	})

	if m.ActiveOverlay != overlayConfirm || m.ConfirmRequest != req {
		t.Fatalf("expected ConfirmOverlay active on top of Btw, got %v", m.ActiveOverlay)
	}
	if len(m.OverlayStack) != 1 || m.OverlayStack[0].mode != overlayBtw {
		t.Fatalf("expected Btw on stack under ConfirmOverlay, got %+v", m.OverlayStack)
	}

	m = sendCtrlKey(t, m, 'l')
	if m.ActiveOverlay != overlayQuickView {
		t.Fatalf("expected QuickView over ConfirmOverlay, got %v", m.ActiveOverlay)
	}
	if len(m.OverlayStack) != 2 || m.OverlayStack[1].mode != overlayConfirm {
		t.Fatalf("expected ConfirmOverlay preserved on stack, got %+v", m.OverlayStack)
	}

	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlayConfirm || m.ConfirmRequest != req {
		t.Fatalf("expected pop back to ConfirmOverlay, got %v", m.ActiveOverlay)
	}

	m = typeText(t, m, "y")
	if m.ActiveOverlay != overlayBtw || !m.Btw.Input.Focused() {
		t.Fatalf("expected approval to pop back to focused Btw, got mode=%v focused=%v", m.ActiveOverlay, m.Btw.Input.Focused())
	}
	if len(sess.confirms) != 1 || !sess.confirms[0].response.Approved || sess.confirms[0].callID != "call_1" {
		t.Fatalf("expected approval sent to session, got %+v", sess.confirms)
	}

	req2 := &types.ToolConfirmRequest{CallID: "call_2", ToolName: "bash", Arguments: `{"command":"ls"}`}
	m = updateModel(t, m, sessionEventMsg{
		sessID: sess.GetID(),
		sub:    sub,
		event: types.SessionEvent{
			Kind:    types.EventToolConfirm,
			Confirm: req2,
		},
	})
	m = sendCtrlKey(t, m, 'l')
	m = updateModel(t, m, sessionFinishedMsg{sessID: sess.GetID()})

	if m.ActiveOverlay != overlayQuickView {
		t.Fatalf("expected QuickView to remain open when background confirm removed, got %v", m.ActiveOverlay)
	}
	if m.hasOverlayInStack(overlayConfirm) || m.ConfirmRequest != nil {
		t.Fatalf("expected stacked ConfirmOverlay removed on sessionFinishedMsg")
	}
	if len(m.OverlayStack) != 1 || m.OverlayStack[0].mode != overlayBtw {
		t.Fatalf("expected Btw still beneath QuickView, got %+v", m.OverlayStack)
	}
}

func TestMouseClickOutsideQuickViewPopsSingleLayer(t *testing.T) {
	caps := engine.CapContextFiles | engine.CapBranch
	m, _ := newTestOverlayModel(t, engine.ModeCoder, caps)

	m = sendCtrlKey(t, m, 'h')
	m = sendCtrlKey(t, m, 'l')
	if m.ActiveOverlay != overlayQuickView || len(m.OverlayStack) != 1 || m.OverlayStack[0].selector.Tag != "history" {
		t.Fatalf("expected QuickView over history selector")
	}

	m = updateModel(t, m, tea.MouseClickMsg{
		X:      0,
		Y:      0,
		Button: tea.MouseLeft,
	})

	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "history" {
		t.Fatalf("expected clicking outside QuickView to pop back to history selector, got mode=%v tag=%q", m.ActiveOverlay, m.Selector.Tag)
	}
}

func TestStackedAsyncUpdatesRenderAndThemeRefresh(t *testing.T) {
	caps := engine.CapContextFiles | engine.CapBranch | engine.CapModelSwitch
	m, sess := newTestOverlayModel(t, engine.ModeCoder, caps)

	m = sendCtrlKey(t, m, 't')
	if !m.Selector.IsLoading || !m.needsSpinner() {
		t.Fatalf("expected addfile selector loading and spinner active")
	}

	m = sendCtrlKey(t, m, 'l')
	if !m.needsSpinner() {
		t.Fatalf("expected needsSpinner true while loading selector is on stack")
	}

	m = updateModel(t, m, addFilesListResultMsg{items: []string{"foo.go", "bar.go"}})
	if m.hasLoadingSelector() {
		t.Fatalf("expected stacked addfile selector loading state cleared")
	}

	m = sendCtrlKey(t, m, 'p')
	m = typeText(t, m, "model model-b")
	m = sendSpecialKey(t, m, tea.KeyEnter)
	if sess.GetConfig().Coder.ModelCode != "model-b" {
		t.Fatalf("expected model switched to model-b, got %q", sess.GetConfig().Coder.ModelCode)
	}
	if m.ActiveOverlay != overlayQuickView {
		t.Fatalf("expected command palette to return to QuickView, got %v", m.ActiveOverlay)
	}

	m = sendCtrlKey(t, m, 'p')
	mgr := NewManager(&m)
	view := mgr.View()
	if strings.TrimSpace(view.Content) == "" {
		t.Fatalf("expected non-empty stacked Manager.View() output")
	}
	if !strings.Contains(view.Content, "Command Palette") {
		t.Fatalf("expected active top overlay in rendered view")
	}

	m.ClearCache()
	if len(m.OverlayStack) != 2 || m.OverlayStack[1].quickView == nil || !m.OverlayStack[1].quickView.needsRender || m.ActiveOverlay != overlayCommandPalette {
		t.Fatalf("expected overlay stack intact after ClearCache")
	}
	_ = m.applyActiveTheme()

	m = sendSpecialKey(t, m, tea.KeyEsc)
	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "addfile" {
		t.Fatalf("expected pop back to addfile selector, got mode=%v tag=%q", m.ActiveOverlay, m.Selector.Tag)
	}
	if len(m.Selector.Items) != 2 || m.Selector.Items[0].Title != "foo.go" {
		t.Fatalf("expected stacked addfile selector to have received loaded items, got %+v", m.Selector.Items)
	}
}

func TestCommandPaletteFromBtwAndSessionReset(t *testing.T) {
	caps := engine.CapContextFiles | engine.CapBranch | engine.CapModelSwitch | engine.CapToolLoop | engine.CapToolToggle
	m, sess := newTestOverlayModel(t, engine.ModeAgent, caps)

	var ok bool
	m, _, ok = m.openBtwOverlay("")
	if !ok || m.ActiveOverlay != overlayBtw {
		t.Fatalf("expected btw overlay active")
	}

	m = sendCtrlKey(t, m, 'p')
	m = typeText(t, m, "model model-b")
	m = sendSpecialKey(t, m, tea.KeyEnter)
	if sess.GetConfig().Agent.ModelCode != "model-b" {
		t.Fatalf("expected agent model switched to model-b, got %q", sess.GetConfig().Agent.ModelCode)
	}
	if m.ActiveOverlay != overlayBtw || !m.Btw.Input.Focused() {
		t.Fatalf("expected return to focused Btw after inline command, got mode=%v focused=%v", m.ActiveOverlay, m.Btw.Input.Focused())
	}

	m = sendCtrlKey(t, m, 'p')
	m = typeText(t, m, "model")
	m = sendSpecialKey(t, m, tea.KeyEnter)
	if m.ActiveOverlay != overlaySelector || !m.Selector.IsSearching {
		t.Fatalf("expected model selector opened over Btw, got mode=%v", m.ActiveOverlay)
	}
	if len(m.OverlayStack) != 1 || m.OverlayStack[0].mode != overlayBtw {
		t.Fatalf("expected Btw on stack under model selector, got %+v", m.OverlayStack)
	}
	if m.Btw.Input.Focused() {
		t.Fatalf("expected Btw input blurred while model selector is active")
	}

	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlayBtw || !m.Btw.Input.Focused() {
		t.Fatalf("expected Esc on model selector to return to focused Btw, got mode=%v focused=%v", m.ActiveOverlay, m.Btw.Input.Focused())
	}

	m = sendCtrlKey(t, m, 'p')
	m = typeText(t, m, "new")
	m = sendSpecialKey(t, m, tea.KeyEnter)
	if m.ActiveOverlay != overlayNone || len(m.OverlayStack) != 0 {
		t.Fatalf("expected /new to clear all overlays, got mode=%v stack=%d", m.ActiveOverlay, len(m.OverlayStack))
	}
	if m.Btw.Active {
		t.Fatalf("expected Btw reset after /new")
	}
	if !m.Chat.TextArea.Focused() {
		t.Fatalf("expected main textarea focused after /new")
	}

	m.ConfirmRequest = nil
	m.pushOverlay(overlayConfirm)
	m = typeText(t, m, "y")
	if m.ActiveOverlay != overlayNone || !m.Chat.TextArea.Focused() {
		t.Fatalf("expected nil ConfirmRequest to pop cleanly and restore focus, got mode=%v focused=%v", m.ActiveOverlay, m.Chat.TextArea.Focused())
	}
}

func TestShortcutsAfterCommandPalette(t *testing.T) {
	caps := engine.CapContextFiles | engine.CapBranch | engine.CapModelSwitch
	m, _ := newTestOverlayModel(t, engine.ModeCoder, caps)

	m = sendCtrlKey(t, m, 'p')
	m = typeText(t, m, "mod")
	if m.ActiveOverlay != overlayCommandPalette || m.CommandPalette.Input.Value() != "mod" {
		t.Fatalf("expected command palette with typed input")
	}

	m = sendCtrlKey(t, m, 'l')
	if m.ActiveOverlay != overlayQuickView || m.QuickView.Tag != "list" {
		t.Fatalf("expected Ctrl+L after Ctrl+P to open QuickView(/list), got mode=%v tag=%q", m.ActiveOverlay, m.QuickView.Tag)
	}
	if len(m.OverlayStack) != 1 || m.OverlayStack[0].mode != overlayCommandPalette {
		t.Fatalf("expected CommandPalette on stack under QuickView, got %+v", m.OverlayStack)
	}

	m = sendCtrlKey(t, m, 'h')
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "history" {
		t.Fatalf("expected Ctrl+H to open history selector over QuickView, got mode=%v tag=%q", m.ActiveOverlay, m.Selector.Tag)
	}

	m = sendCtrlKey(t, m, 'b')
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "atomic" {
		t.Fatalf("expected Ctrl+B to open atomic selector, got mode=%v tag=%q", m.ActiveOverlay, m.Selector.Tag)
	}

	m = sendSpecialKey(t, m, tea.KeyEsc)
	m = sendSpecialKey(t, m, tea.KeyEsc)
	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlayCommandPalette {
		t.Fatalf("expected Esc stack unwind back to CommandPalette, got %v", m.ActiveOverlay)
	}
	if m.CommandPalette.Input.Value() != "mod" || !m.CommandPalette.Input.Focused() {
		t.Fatalf("expected CommandPalette input preserved and focused, got val=%q focused=%v", m.CommandPalette.Input.Value(), m.CommandPalette.Input.Focused())
	}

	m = sendCtrlKey(t, m, 'f')
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "finder" {
		t.Fatalf("expected Ctrl+F after Ctrl+P to open finder selector, got mode=%v tag=%q", m.ActiveOverlay, m.Selector.Tag)
	}
}

func TestRapidRandomOverlayShortcutsStayBoundedAndResponsive(t *testing.T) {
	caps := engine.CapContextFiles | engine.CapBranch | engine.CapModelSwitch
	m, _ := newTestOverlayModel(t, engine.ModeCoder, caps)

	keys := []rune{'p', 'h', 'l', 'p', 'l', 'h', 'h', 'p', 'l'}
	for i := range 300 {
		m = sendCtrlKey(t, m, keys[i%len(keys)])
		if len(m.OverlayStack) > 2 {
			t.Fatalf("expected deduplicated stack depth <= 2, got %d at step %d", len(m.OverlayStack), i)
		}
		if i%5 == 0 {
			m = updateModel(t, m, historyListResultMsg{
				items: []history.ConversationInfo{{Filename: "s1", Title: "Session 1"}},
			})
		}
		if i%7 == 0 {
			m = updateModel(t, m, m.Chat.Spinner.Tick())
		}
		mgr := NewManager(&m)
		view := mgr.View()
		if strings.TrimSpace(view.Content) == "" {
			t.Fatalf("expected non-empty rendered view at step %d", i)
		}
	}

	for range 4 {
		if m.ActiveOverlay == overlayNone {
			break
		}
		m = sendSpecialKey(t, m, tea.KeyEsc)
	}
	if m.ActiveOverlay != overlayNone || len(m.OverlayStack) != 0 {
		t.Fatalf("expected clean unwind to overlayNone, got mode=%v stack=%d", m.ActiveOverlay, len(m.OverlayStack))
	}
	if !m.Chat.TextArea.Focused() {
		t.Fatalf("expected main textarea focused after unwind")
	}
}

func TestAtomicMessagesRendersUncachedMarkdownAndKeepsOverlayCentered(t *testing.T) {
	caps := engine.CapContextFiles | engine.CapBranch | engine.CapModelSwitch
	sess := newMockOverlaySession(engine.ModeCoder, caps)

	longLine := strings.Repeat("word ", 60)
	var msgs []types.Message
	for i := range 20 {
		msgs = append(msgs,
			types.Message{ID: "u", Type: types.UserMessage, Content: "question"},
			types.Message{ID: "a", Type: types.AIMessage, Content: "### Heading\n\n" + longLine + string(rune('a'+i))},
		)
	}
	sess.messages = msgs

	m, err := NewModel(sess, "")
	if err != nil {
		t.Fatalf("NewModel failed: %v", err)
	}
	m.Chat.IsFetchingModels = false
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})

	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "atomic" {
		t.Fatalf("expected atomic overlay, got mode=%v tag=%q", m.ActiveOverlay, m.Selector.Tag)
	}

	var renderCmds []tea.Cmd
	for range 30 {
		next, cmd := m.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
		m = next.(Model)
		if cmd != nil {
			renderCmds = append(renderCmds, cmd)
		}
	}

	mgr := NewManager(&m)
	view := mgr.View()
	for line := range strings.SplitSeq(view.Content, "\n") {
		if w := ansi.StringWidth(line); w > m.Width {
			t.Fatalf("expected rendered line width <= %d, got %d", m.Width, w)
		}
	}

	if len(renderCmds) == 0 {
		t.Fatalf("expected scrolling up in atomic messages to schedule uncached markdown rendering")
	}

	var renderedCount int
	for len(renderCmds) > 0 {
		cmd := renderCmds[0]
		renderCmds = renderCmds[1:]
		for _, batchMsg := range collectMarkdownBatches(cmd) {
			renderedCount += len(batchMsg.results)
			next, followUp := m.Update(batchMsg)
			m = next.(Model)
			if followUp != nil {
				renderCmds = append(renderCmds, followUp)
			}
		}
	}
	if renderedCount == 0 {
		t.Fatalf("expected markdownBatchRenderedMsg with results")
	}

	primary := m.Selector.GetPrimaryItem()
	if primary == nil {
		t.Fatalf("expected primary item in atomic selector")
	}
	idx := primary.Data.(int)
	if _, cached := m.Chat.RenderCache[idx]; !cached {
		t.Fatalf("expected message %d to be markdown-rendered in RenderCache", idx)
	}
}

func collectMarkdownBatches(cmd tea.Cmd) []markdownBatchRenderedMsg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	switch v := msg.(type) {
	case markdownBatchRenderedMsg:
		return []markdownBatchRenderedMsg{v}
	case tea.BatchMsg:
		var out []markdownBatchRenderedMsg
		for _, sub := range v {
			out = append(out, collectMarkdownBatches(sub)...)
		}
		return out
	default:
		return nil
	}
}

func TestAtomicMessagesScrollOff(t *testing.T) {
	caps := engine.CapContextFiles | engine.CapBranch | engine.CapModelSwitch
	sess := newMockOverlaySession(engine.ModeCoder, caps)

	var msgs []types.Message
	for i := range 20 {
		msgs = append(msgs,
			types.Message{ID: "u", Type: types.UserMessage, Content: "question"},
			types.Message{ID: "a", Type: types.AIMessage, Content: "answer " + string(rune('a'+i))},
		)
	}
	sess.messages = msgs

	m, err := NewModel(sess, "")
	if err != nil {
		t.Fatalf("NewModel failed: %v", err)
	}
	m.Chat.IsFetchingModels = false
	m = updateModel(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})

	m = sendSpecialKey(t, m, tea.KeyEsc)
	if m.ActiveOverlay != overlaySelector || m.Selector.Tag != "atomic" {
		t.Fatalf("expected atomic overlay, got mode=%v tag=%q", m.ActiveOverlay, m.Selector.Tag)
	}
	if m.Selector.ScrollOff != 5 {
		t.Fatalf("expected ScrollOff=5, got %d", m.Selector.ScrollOff)
	}

	renderSelectorModal(&m, &m.Selector, "")
	if m.Selector.Offset != 16 {
		t.Fatalf("expected initial Offset=16 with 40 items and 24 visible rows, got %d", m.Selector.Offset)
	}

	for range 19 {
		m = updateModel(t, m, tea.KeyPressMsg{Code: 'k', Text: "k"})
		renderSelectorModal(&m, &m.Selector, "")
	}
	if m.Selector.Cursor != 20 || m.Selector.Offset != 15 {
		t.Fatalf("expected scrolloff=5 to shift Offset to 15 at Cursor=20, got Cursor=%d Offset=%d", m.Selector.Cursor, m.Selector.Offset)
	}

	m = updateModel(t, m, tea.KeyPressMsg{Code: 'g', Text: "g"})
	m = updateModel(t, m, tea.KeyPressMsg{Code: 'g', Text: "g"})
	renderSelectorModal(&m, &m.Selector, "")
	for range 19 {
		m = updateModel(t, m, tea.KeyPressMsg{Code: 'j', Text: "j"})
		renderSelectorModal(&m, &m.Selector, "")
	}
	if m.Selector.Cursor != 19 || m.Selector.Offset != 1 {
		t.Fatalf("expected scrolloff=5 to shift Offset to 1 at Cursor=19, got Cursor=%d Offset=%d", m.Selector.Cursor, m.Selector.Offset)
	}
}
