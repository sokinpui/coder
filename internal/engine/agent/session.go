package agent

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	agentprompt "github.com/sokinpui/coder/internal/engine/agent/prompt"
	"github.com/sokinpui/coder/internal/engine/agent/skills"
	"github.com/sokinpui/coder/internal/engine/agent/tools"
	coderprompt "github.com/sokinpui/coder/internal/engine/coder/prompt"
	"github.com/sokinpui/coder/internal/engine/commands"
	"github.com/sokinpui/coder/internal/engine/compactor"
	"github.com/sokinpui/coder/internal/engine/history"
	"github.com/sokinpui/coder/internal/engine/pdf"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/types"
)

type Session struct {
	mu              sync.RWMutex
	ID              string
	Config          *config.Config
	Runtime         *AgentRuntime
	HistoryManager  *history.Manager
	Messages        []types.Message
	Title           string
	TitleGenerated  bool
	HistoryFilename string
	CreatedAt       time.Time
	Instruction     string
	isStreaming     bool
	cancelFunc      context.CancelFunc
	streamSeq       uint64
	queuedPrompts   []string
	draftInput      string
}

var _ commands.SessionController = (*Session)(nil)

func NewSession(cfg *config.Config) (*Session, error) {
	hist, err := history.NewManager()
	if err != nil {
		return nil, fmt.Errorf("failed to init history manager: %w", err)
	}

	var cfgCopy config.Config
	if cfg != nil {
		cfgCopy = *cfg
		if cfg.Agent.Tools != nil {
			cfgCopy.Agent.Tools = maps.Clone(cfg.Agent.Tools)
		}
	}

	rt, err := NewAgentRuntime(&cfgCopy, nil)
	if err != nil {
		return nil, err
	}

	return &Session{
		ID:             engine.NewSessionID(),
		Config:         &cfgCopy,
		Runtime:        rt,
		HistoryManager: hist,
		Title:          "New Agent Session",
		CreatedAt:      time.Now(),
	}, nil
}

func (s *Session) GetID() string {
	return s.ID
}

func (s *Session) GetTitle() string {
	return s.Title
}

func (s *Session) GetCreatedAt() time.Time {
	return s.CreatedAt
}

func (s *Session) GetInstruction() string {
	return s.Instruction
}

func (s *Session) GetHistoryFilename() string {
	return s.HistoryFilename
}

func (s *Session) GetConfig() *config.Config {
	return s.Config
}

func (s *Session) GetReasoningEffort() string {
	return s.Config.Agent.ReasoningEffort
}

func (s *Session) SetReasoningEffort(effort string) {
	s.Config.Agent.ReasoningEffort = effort
	if s.Runtime != nil {
		s.Runtime.Config.ReasoningEffort = effort
		s.Runtime.SecondaryConfig.ReasoningEffort = effort
		if s.Runtime.Generator != nil {
			s.Runtime.Generator.Config.ReasoningEffort = effort
		}
	}
}

func (s *Session) SetModel(model string) {
	s.Config.Agent.ModelCode = model
	s.Runtime.Config.ModelCode = model
	if s.Config.Agent.SecondaryModel == "" {
		s.Runtime.SecondaryConfig.ModelCode = model
	}
}

func (s *Session) AddMessages(msg ...types.Message) {
	types.EnsureMessageIDs(msg)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Messages = append(s.Messages, msg...)
}

func (s *Session) PrependMessages(msg ...types.Message) {
	types.EnsureMessageIDs(msg)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Messages = append(msg, s.Messages...)
}

func (s *Session) ReplaceLastMessage(msg types.Message) {
	types.EnsureMessageID(&msg)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.Messages) > 0 {
		s.Messages[len(s.Messages)-1] = msg
	}
}

func (s *Session) GetQueuedPrompts() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, len(s.queuedPrompts))
	copy(out, s.queuedPrompts)
	return out
}

func (s *Session) SetQueuedPrompts(prompts []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(prompts) == 0 {
		s.queuedPrompts = nil
		return
	}
	s.queuedPrompts = append([]string(nil), prompts...)
}

func (s *Session) GetDraftInput() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.draftInput
}

func (s *Session) SetDraftInput(draft string) {
	s.mu.Lock()
	s.draftInput = draft
	s.mu.Unlock()
}

func (s *Session) ReleaseMemory() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isStreaming {
		return
	}
	types.StripTransientMediaData(s.Messages)
}

func (s *Session) ReadAgentFiles(input string, rawPaths []string) (commands.CommandOutput, bool) {
	expanded, invalid := commands.ExpandPaths(rawPaths)
	allPaths := append(expanded, invalid...)
	if len(allPaths) == 0 {
		return commands.CommandOutput{
			Type:    types.MessagesUpdated,
			Payload: "No files specified.",
		}, false
	}

	readGroupID := fmt.Sprintf("read_%d", time.Now().UnixNano())
	rf := &tools.ReadFileTool{}
	var toolCalls []types.ToolCall
	var toolResults []types.Message
	var mediaMessages []types.Message
	ctx := pdf.WithSessionID(context.Background(), s.ID)
	if s.Config != nil {
		ctx = pdf.WithMode(ctx, s.Config.PDFMode)
	}
	if s.Runtime != nil && s.Runtime.Tracker != nil {
		ctx = tools.WithFileTracker(ctx, s.Runtime.Tracker)
	}

	for i, p := range allPaths {
		callID := fmt.Sprintf("call_%d_%d", time.Now().UnixNano(), i)
		toolCalls = append(toolCalls, types.ToolCall{
			ID:        callID,
			Name:      "read",
			Arguments: fmt.Sprintf(`{"path":%q}`, filepath.ToSlash(project.ShortenPath(p))),
		})

		out, imgs, err := rf.ExecuteWithImages(ctx, fmt.Sprintf(`{"path":%q}`, p))
		resultContent := out
		if err != nil {
			resultContent = fmt.Sprintf("Error: %v", err)
		}
		toolResults = append(toolResults, types.Message{
			ID:         types.NewMessageID(),
			GroupID:    readGroupID,
			Type:       types.ToolResultMessage,
			Content:    resultContent,
			ToolCallID: callID,
		})
		for _, img := range imgs {
			img.GroupID = readGroupID
			types.EnsureMessageID(&img)
			mediaMessages = append(mediaMessages, img)
		}
	}

	s.mu.Lock()
	s.Messages = append(s.Messages, types.Message{
		ID:      types.NewMessageID(),
		GroupID: readGroupID,
		Type:    types.UserMessage,
		Content: input,
	})
	s.Messages = append(s.Messages, types.Message{
		ID:        types.NewMessageID(),
		GroupID:   readGroupID,
		Type:      types.ToolCallMessage,
		ToolCalls: toolCalls,
	})
	s.Messages = append(s.Messages, toolResults...)
	s.Messages = append(s.Messages, mediaMessages...)
	s.mu.Unlock()

	return commands.CommandOutput{
		Type:            types.MessagesUpdated,
		Payload:         fmt.Sprintf("Read %d file(s)", len(allPaths)),
		IsAgentFileRead: true,
	}, true
}

func (s *Session) Compact(ctx context.Context, focus string) (engine.EngineSession, string, error) {
	s.mu.RLock()
	startIndex, splitIndex, err := compactor.FindSplitPoint(s.Messages)
	if err != nil {
		s.mu.RUnlock()
		return nil, "", err
	}
	span := append([]types.Message(nil), s.Messages[startIndex:startIndex+splitIndex+1]...)
	tail := append([]types.Message(nil), s.Messages[startIndex+splitIndex+1:]...)
	prefix := append([]types.Message(nil), s.Messages[:startIndex]...)
	s.mu.RUnlock()

	cfg := s.Runtime.SecondaryConfig
	if cfg.ModelCode == "" {
		cfg = s.Runtime.Config
	}
	summary, err := compactor.Execute(ctx, s.Runtime.Generator, &cfg, span, focus)
	if err != nil {
		return nil, "", err
	}

	newSess, err := NewSession(s.Config)
	if err != nil {
		return nil, "", err
	}
	if s.Runtime != nil && s.Runtime.Tracker != nil && newSess.Runtime != nil {
		newSess.Runtime.Tracker = s.Runtime.Tracker.Clone()
	}

	compactMsg := types.Message{
		ID:      types.NewMessageID(),
		Type:    types.CompactedSummaryMessage,
		Content: "<compacted-summary>\n" + summary + "\n</compacted-summary>",
	}

	newMessages := append(prefix, compactMsg)
	newMessages = append(newMessages, tail...)
	newSess.Messages = newMessages
	newSess.Title = fmt.Sprintf("compacted of %s", s.Title)
	newSess.TitleGenerated = true
	newSess.Instruction = s.Instruction
	newSess.queuedPrompts = s.GetQueuedPrompts()

	_ = newSess.SaveConversation()
	return newSess, summary, nil
}

func (s *Session) RespondToolConfirmation(callID string, response types.ToolConfirmResponse) error {
	if s.Runtime == nil {
		return fmt.Errorf("runtime not initialized")
	}
	return s.Runtime.RespondConfirmation(callID, response)
}

func (s *Session) HasChatHistory() bool {
	if s.HistoryFilename != "" {
		return true
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, msg := range s.Messages {
		switch msg.Type {
		case types.UserMessage, types.AIMessage, types.ImageMessage, types.ToolCallMessage, types.ToolResultMessage, types.CompactedSummaryMessage:
			if msg.Type == types.AIMessage && strings.TrimSpace(msg.Content) == "" {
				continue
			}
			return true
		}
	}
	return false
}

func (s *Session) getEffectiveInstruction() string {
	instr := s.Instruction
	if instr == "" {
		instr = agentprompt.Instructions
	}
	return skills.AppendSkillsPrompt(instr)
}

func (s *Session) GetPrompt() []types.Message {
	instr := s.getEffectiveInstruction()
	prompt := []types.Message{
		{Type: types.InstructionMessage, Content: instr},
	}
	prompt = append(prompt, s.PrepareMessages()...)
	return prompt
}

func (s *Session) PrepareMessages() []types.Message {
	repoRoot := project.Root()
	s.mu.RLock()
	prepared := make([]types.Message, len(s.Messages))
	copy(prepared, s.Messages)
	s.mu.RUnlock()

	for i := range prepared {
		if prepared[i].Type == types.ImageMessage && len(prepared[i].Data) == 0 && prepared[i].Content != "" {
			absPath := prepared[i].Content
			if !filepath.IsAbs(absPath) && repoRoot != "" {
				absPath = filepath.Join(repoRoot, absPath)
			}
			data, err := os.ReadFile(absPath)
			if err != nil && !filepath.IsAbs(prepared[i].Content) {
				data, err = os.ReadFile(prepared[i].Content)
			}
			if err == nil && len(data) > 0 {
				prepared[i].Data = data
			}
		}
	}
	return prepared
}

func (s *Session) SaveConversation() error {
	s.mu.Lock()
	if !s.hasChatHistoryLocked() && s.HistoryFilename == "" && len(s.queuedPrompts) == 0 {
		s.mu.Unlock()
		return nil
	}

	if len(s.Messages) == 0 && len(s.queuedPrompts) == 0 && s.draftInput == "" {
		s.mu.Unlock()
		return nil
	}
	types.EnsureMessageIDs(s.Messages)
	msgsCopy := make([]types.Message, len(s.Messages))
	copy(msgsCopy, s.Messages)

	if s.HistoryFilename == "" {
		s.HistoryFilename = s.ID
	}
	queuedCopy := append([]string(nil), s.queuedPrompts...)
	s.mu.Unlock()

	wd, _ := os.Getwd()
	data := &history.ConversationData{
		Filename:        s.HistoryFilename,
		Title:           s.Title,
		Mode:            engine.ModeAgent,
		CreatedAt:       s.CreatedAt,
		Messages:        msgsCopy,
		WorkingDir:      wd,
		Instruction:     s.Instruction,
		ModelCode:       s.Config.Agent.ModelCode,
		ReasoningEffort: s.Config.Agent.ReasoningEffort,
		QueuedPrompts:   queuedCopy,
		DraftInput:      s.draftInput,
	}
	return s.HistoryManager.SaveConversation(data)
}

func (s *Session) hasChatHistoryLocked() bool {
	if s.HistoryFilename != "" {
		return true
	}
	for _, msg := range s.Messages {
		switch msg.Type {
		case types.UserMessage, types.AIMessage, types.ImageMessage, types.ToolCallMessage, types.ToolResultMessage, types.CompactedSummaryMessage:
			if msg.Type == types.AIMessage && strings.TrimSpace(msg.Content) == "" {
				continue
			}
			return true
		}
	}
	return false
}

func (s *Session) LoadConversation(filename string) error {
	metadata, msgs, err := s.HistoryManager.LoadConversation(filename)
	if err != nil {
		return err
	}

	s.mu.Lock()
	s.Messages = msgs
	s.Title = metadata.Title
	s.TitleGenerated = true
	s.CreatedAt = metadata.CreatedAt
	s.HistoryFilename = filename
	s.Instruction = metadata.Instruction
	s.queuedPrompts = append([]string(nil), metadata.QueuedPrompts...)
	s.draftInput = metadata.DraftInput
	s.mu.Unlock()

	if s.Runtime != nil {
		if s.Runtime.Tracker == nil {
			s.Runtime.Tracker = tools.NewFileTracker()
		} else {
			s.Runtime.Tracker.Reset()
		}
		s.Runtime.Tracker.SeedFromMessages(msgs)
	}

	if metadata.ModelCode != "" {
		s.SetModel(metadata.ModelCode)
	}
	if metadata.ReasoningEffort != "" {
		s.SetReasoningEffort(metadata.ReasoningEffort)
	}
	return nil
}

func (s *Session) GenerateTitle(ctx context.Context, userPrompt string) string {
	s.TitleGenerated = true
	title, err := s.Runtime.Generator.GenerateTitle(ctx, coderprompt.TitleGenerationPrompt, userPrompt)
	if err != nil {
		words := strings.Fields(userPrompt)
		numWords := min(len(words), 5)
		fallback := strings.Join(words[:numWords], " ")
		if len(words) > numWords {
			fallback += "..."
		}
		s.Title = fallback
		return s.Title
	}

	s.Title = strings.Trim(strings.TrimSpace(title), "\"")
	return s.Title
}
