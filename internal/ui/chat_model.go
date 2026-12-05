package ui

import (
	"context"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	"charm.land/lipgloss/v2"
	"github.com/sokinpui/coder/internal/types"
	"github.com/sokinpui/coder/internal/ui/markdown"
)

type LineMeta struct {
	MsgIndex        int
	ContentColStart int
	ContentColEnd   int
	Text            string
	IsContinuation  bool
	WrapJoinSpace   bool
	IsDecoration    bool
}

type MessageLineSpan struct {
	MsgIndex int
	StartRow int
	EndRow   int
}

type CachedMsgMetas struct {
	Metas   []LineMeta
	HasWrap bool
}

type MediaLineSpan struct {
	CacheKey string
	StartRow int
	EndRow   int
}

type ToolCacheKey struct {
	ID    string
	Mode  ToolViewMode
	Width int
}

type mdPendingKey struct {
	Content string
	Width   int
}

type ChatModel struct {
	TextArea                 textarea.Model
	Viewport                 ChatViewport
	Spinner                  spinner.Model
	EventSub                 <-chan types.SessionEvent
	SessionSubs              map[string]<-chan types.SessionEvent
	IsStreaming              bool
	CompactCancel            context.CancelFunc
	IsAIRendering            bool
	PendingAIRender          bool
	CtrlCPressed             bool
	LastInteractionFailed    bool
	ShowPalette              bool
	PaletteFilteredCommands  []string
	PaletteFilteredArguments []string
	PaletteCursor            int
	PaletteOffset            int
	IsCyclingCompletions     bool
	IsFetchingModels         bool
	AnimatingTitle           bool
	FullGeneratedTitle       string
	DisplayedTitle           string
	EditingMessageIndex      int
	MessageLineOffsets       map[int]int
	PreserveInputOnSubmit    bool
	ToolRenderCache          map[ToolCacheKey]string
	RenderCache              map[int]markdown.CachedRender
	PendingMdRenders         map[int]mdPendingKey
	PendingToolRenders       map[ToolCacheKey]struct{}
	StateStartTime           time.Time
	AutoSubmitPending        bool
	IsPastingImage           bool
	RenderedLines            []string
	MsgLineSlices            [][]string
	MessageSpans             []MessageLineSpan
	MsgLineMetas             map[int]CachedMsgMetas
	MediaSpans               []MediaLineSpan
	ThinkingLineCount        int
	LastRenderedWidth        int
	LastStreamingTailStart   int
	ViewportDirty            bool
	DirtyFromMsg             int
	Selection                TextSelection
	AutoScroll               bool
	QueuedPrompts            []string
}

func NewChat(initialInput string) ChatModel {
	s := spinner.New()
	s.Spinner = TypingSpinner
	s.Style = GeneratingStatusStyle

	ta := textarea.New()
	ta.Placeholder = "Enter your prompt..."
	ta.Focus()
	ta.SetValue(initialInput)
	ta.CursorEnd()
	ta.SetHeight(1)
	ta.Prompt = ""
	ta.ShowLineNumbers = false
	ta.CharLimit = 0
	ta.MaxHeight = 0
	ta.MaxWidth = 0
	taStyles := ta.Styles()
	taStyles.Focused.CursorLine = lipgloss.NewStyle()
	ta.SetStyles(taStyles)

	return ChatModel{
		TextArea:               ta,
		Viewport:               NewChatViewport(80, 20),
		Spinner:                s,
		SessionSubs:            make(map[string]<-chan types.SessionEvent),
		IsFetchingModels:       true,
		MessageLineOffsets:     make(map[int]int),
		EditingMessageIndex:    -1,
		ToolRenderCache:        make(map[ToolCacheKey]string),
		RenderCache:            make(map[int]markdown.CachedRender),
		PendingMdRenders:       make(map[int]mdPendingKey),
		PendingToolRenders:     make(map[ToolCacheKey]struct{}),
		LastStreamingTailStart: -1,
		AutoSubmitPending:      initialInput != "",
		AutoScroll:             true,
	}
}
