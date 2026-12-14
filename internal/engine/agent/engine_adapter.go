package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/agent/tools"
	"github.com/sokinpui/coder/internal/engine/commands"
	"github.com/sokinpui/coder/internal/engine/history"
	"github.com/sokinpui/coder/internal/engine/pdf"
	"github.com/sokinpui/coder/internal/engine/token"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/types"
)

var _ engine.EngineSession = (*Session)(nil)
var _ engine.ToolApprover = (*Session)(nil)
var _ engine.AgentFileReader = (*Session)(nil)
var _ engine.SideQuestioner = (*Session)(nil)

func (s *Session) GetMode() string {
	return engine.ModeAgent
}

func (s *Session) SetTitle(title string) {
	s.Title = title
	s.TitleGenerated = true
}

func (s *Session) IsTitleGenerated() bool {
	return s.TitleGenerated
}

func (s *Session) Capabilities() engine.Capability {
	return engine.CapToolToggle |
		engine.CapToolLoop |
		engine.CapModelSwitch |
		engine.CapBranch |
		engine.CapRegenerate |
		engine.CapShell |
		engine.CapCompact |
		engine.CapReasoningSwitch
}

func (s *Session) GetMessages() []types.Message {
	s.mu.RLock()
	defer s.mu.RUnlock()
	msgs := make([]types.Message, len(s.Messages))
	copy(msgs, s.Messages)
	return msgs
}

func (s *Session) DeleteMessages(indices []int) {
	if len(indices) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	expanded := types.ExpandGroupIndices(s.Messages, indices)
	if len(expanded) == 0 {
		return
	}

	repoRoot := project.Root()
	toDelete := make(map[int]struct{}, len(expanded))
	for _, idx := range expanded {
		if idx >= 0 && idx < len(s.Messages) {
			toDelete[idx] = struct{}{}
			msg := s.Messages[idx]
			if msg.Type == types.PDFMessage && repoRoot != "" {
				if meta, ok := types.ParsePDFMetadata(msg.Content); ok && meta.CacheDir != "" {
					pdf.EvictCache(meta.CacheDir)
					_ = os.RemoveAll(filepath.Join(repoRoot, meta.CacheDir))
				}
			}
		}
	}
	var remaining []types.Message
	for i, msg := range s.Messages {
		if _, ok := toDelete[i]; !ok {
			remaining = append(remaining, msg)
		}
	}
	s.Messages = remaining
}

func (s *Session) EditMessage(index int, newContent string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if index < 0 || index >= len(s.Messages) {
		return fmt.Errorf("index out of bounds: %d", index)
	}
	if s.Messages[index].Type != types.UserMessage {
		return fmt.Errorf("can only edit user messages, got type %v", s.Messages[index].Type)
	}
	s.Messages[index].Content = newContent
	return nil
}

func (s *Session) TokenCount() int {
	msgs := s.GetMessages()
	prompt := make([]types.Message, 0, 1+len(msgs))
	prompt = append(prompt, types.Message{Type: types.InstructionMessage, Content: s.getEffectiveInstruction()})
	prompt = append(prompt, msgs...)
	count := token.CountTokens(prompt)
	if s.Runtime != nil && s.Runtime.Registry != nil {
		decls := s.Runtime.Registry.Declarations()
		for _, decl := range decls {
			if s.Runtime.Permissions == nil || s.Runtime.Permissions.IsToolEnabled(decl.Name) {
				if b, err := json.Marshal(decl); err == nil {
					count += token.CountTokens([]types.Message{{
						Type:    types.InstructionMessage,
						Content: string(b),
					}})
				}
			}
		}
	}
	return count
}

func (s *Session) Cancel() {
	s.mu.Lock()
	cancel := s.cancelFunc
	s.cancelFunc = nil
	s.isStreaming = false
	s.sealOpenToolCallsLocked("Interrupted by user.")
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Session) IsStreaming() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isStreaming
}

func (s *Session) GetSupportedCommands() []string {
	return commands.GetCommandsForSession(s)
}

func (s *Session) GetCommandDescriptions() map[string]string {
	return commands.GetCommandDescriptions()
}

func (s *Session) GetCommandSuggestions(cmdName, prefix string) []string {
	return commands.GetCommandArgumentSuggestions(cmdName, s, prefix)
}

func (s *Session) ExecuteCommand(input string) (commands.CommandOutput, bool) {
	out, _, success := commands.ProcessCommand(input, s)
	if out.Type == types.NewSessionStarted || out.Type == types.Quit || out.Type == types.NoOp {
		return out, success
	}
	if out.Type == types.ShellExecutionStarted {
		s.mu.Lock()
		s.Messages = append(s.Messages, types.Message{ID: types.NewMessageID(), Type: types.ShellCmdMessage, Content: input})
		s.mu.Unlock()
		return out, success
	}
	if out.IsAgentFileRead {
		return out, success
	}
	cmdGroupID := fmt.Sprintf("cmd_%d", time.Now().UnixNano())
	msgType := types.CommandMessage
	s.mu.Lock()
	s.Messages = append(s.Messages, types.Message{ID: types.NewMessageID(), GroupID: cmdGroupID, Type: msgType, Content: input})
	if success {
		s.Messages = append(s.Messages, types.Message{ID: types.NewMessageID(), GroupID: cmdGroupID, Type: types.CommandResultMessage, Content: out.Payload})
	} else {
		s.Messages = append(s.Messages, types.Message{ID: types.NewMessageID(), GroupID: cmdGroupID, Type: types.CommandErrorResultMessage, Content: out.Payload})
	}
	if len(out.Messages) > 0 {
		for _, extraMsg := range out.Messages {
			extraMsg.GroupID = cmdGroupID
			types.EnsureMessageID(&extraMsg)
			s.Messages = append(s.Messages, extraMsg)
		}
	}
	s.mu.Unlock()
	return out, success
}

func (s *Session) CreateNew(mode string) (engine.EngineSession, error) {
	if mode == "" {
		mode = engine.ModeAgent
	}
	return engine.NewSession(s.Config, mode, s.Instruction, nil)
}

func (s *Session) Branch(endMessageIndex int) (engine.EngineSession, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if endMessageIndex < 0 || endMessageIndex >= len(s.Messages) {
		return nil, fmt.Errorf("invalid index for branching: %d", endMessageIndex)
	}
	newSess, err := NewSession(s.Config)
	if err != nil {
		return nil, err
	}
	newSess.Messages = sealOpenToolCalls(s.Messages[:endMessageIndex+1], "Interrupted by user.")
	if newSess.Runtime != nil && newSess.Runtime.Tracker != nil {
		newSess.Runtime.Tracker.SeedFromMessages(newSess.Messages)
	}
	newSess.Title = fmt.Sprintf("branch of %s", s.Title)
	newSess.TitleGenerated = true
	newSess.Instruction = s.Instruction
	return newSess, nil
}

func (s *Session) Regenerate(messageIndex int) (<-chan types.SessionEvent, error) {
	s.mu.Lock()
	if messageIndex < 0 || messageIndex >= len(s.Messages) {
		s.mu.Unlock()
		return nil, fmt.Errorf("invalid index for regeneration: %d", messageIndex)
	}
	s.Messages = s.Messages[:messageIndex+1]
	s.mu.Unlock()
	return s.runAgentLoop(context.Background())
}

func (s *Session) Submit(ctx context.Context, input string) (<-chan types.SessionEvent, error) {
	s.mu.Lock()
	s.Messages = append(s.Messages, types.Message{
		ID:      types.NewMessageID(),
		Type:    types.UserMessage,
		Content: input,
	})
	s.mu.Unlock()
	return s.runAgentLoop(ctx)
}

func (s *Session) GetHistoryManager() *history.Manager {
	return s.HistoryManager
}

func (s *Session) ReloadConfig() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	s.Config = cfg
	s.Runtime.Config = cfg.Agent.ModelConfig()
	s.Runtime.Generator.Config = cfg.Agent.ModelConfig()
	s.Runtime.SecondaryConfig = cfg.Agent.SecondaryModelConfig()
	s.Runtime.PDFMode = cfg.PDFMode
	s.Runtime.Generator.TitleModel = cfg.Title.ModelCode
	s.Runtime.Generator.BaseURL = cfg.Server.URL
	s.Runtime.Generator.Protocol = cfg.Server.Protocol
	s.Runtime.Generator.APIKey = cfg.Server.APIKey
	if s.Runtime.Permissions != nil {
		s.Runtime.Permissions.SetToolsConfig(cfg.Agent.Tools)
		s.Runtime.Permissions.SetRegistry(s.Runtime.Registry)
	}
	if s.Runtime.Registry != nil {
		tools.ConfigureRegistry(s.Runtime.Registry, cfg.Agent.Tools, s.Runtime.Generator, &s.Runtime.SecondaryConfig)
	}
	return nil
}
