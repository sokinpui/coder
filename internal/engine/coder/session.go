package coder

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/generation"
	"github.com/sokinpui/coder/internal/engine/history"
	"github.com/sokinpui/coder/internal/engine/source"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/types"
)

type Session struct {
	mu                 sync.RWMutex
	ID                 string
	config             *config.Config
	Runtime            *Runtime
	historyManager     *history.Manager
	messages           []types.Message
	cancelGeneration   context.CancelFunc
	title              string
	titleGenerated     bool
	historyFilename    string
	createdAt          time.Time
	mode               string
	instruction        string
	projectSourceFiles []string
	lastModifiedFiles  []string
	hasAppliedChanges  bool
	contextFiles       []string
	contextLoadedAt    time.Time
	isStreaming        bool
	queuedPrompts      []string
	hibernated         bool
}

func New(cfg *config.Config, mode string, instruction string, contextFiles []string) (*Session, error) {
	if mode == "" {
		mode = engine.ModeCoder
	}
	return NewWithMessages(cfg, nil, mode, instruction, contextFiles)
}

func NewWithMessages(cfg *config.Config, initialMessages []types.Message, mode string, instruction string, contextFiles []string) (*Session, error) {
	if mode == "" {
		mode = engine.ModeCoder
	}
	hist, err := history.NewManager()
	if err != nil {
		return nil, fmt.Errorf("failed to initialize history manager: %w", err)
	}

	messages := make([]types.Message, len(initialMessages))
	copy(messages, initialMessages)

	cfgCopy := *cfg
	cfgCopy.Coder.Context.Files = append([]string{}, cfg.Coder.Context.Files...)
	cfgCopy.Coder.Context.Dirs = append([]string{}, cfg.Coder.Context.Dirs...)
	cfgCopy.Coder.Context.Exclusions = append([]string{}, cfg.Coder.Context.Exclusions...)

	rt, err := NewRuntime(&cfgCopy)
	if err != nil {
		return nil, err
	}

	allExclusions := append([]string{}, source.Exclusions...)
	allExclusions = append(allExclusions, cfgCopy.Coder.Context.Exclusions...)

	var resolvedContextFiles []string
	switch mode {
	case engine.ModeCoder:
		initialPaths := contextFiles
		if len(initialPaths) == 0 {
			initialPaths = append(append([]string{}, getSafeContextDirs(cfgCopy.Coder.Context.Dirs)...), cfgCopy.Coder.Context.Files...)
		}
		resolvedContextFiles, _ = source.Add(nil, initialPaths, allExclusions)
	default:
		if len(contextFiles) > 0 {
			resolvedContextFiles, _ = source.Add(nil, contextFiles, allExclusions)
		}
	}

	s := &Session{
		ID:              engine.NewSessionID(),
		config:          &cfgCopy,
		Runtime:         rt,
		historyManager:  hist,
		messages:        messages,
		title:           "New Chat",
		titleGenerated:  false,
		createdAt:       time.Now(),
		historyFilename: "",
		mode:            mode,
		instruction:     instruction,
		contextFiles:    resolvedContextFiles,
	}

	return s, nil
}

func getSafeContextDirs(configuredDirs []string) []string {
	if project.IsGitRepo() {
		return configuredDirs
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return configuredDirs
	}

	cwd, err := os.Getwd()
	if err != nil {
		return configuredDirs
	}

	if filepath.Clean(cwd) == filepath.Clean(home) {
		return nil
	}
	return configuredDirs
}

func (s *Session) GetConfig() *config.Config {
	return s.config
}

func (s *Session) Compact(ctx context.Context) (engine.EngineSession, string, error) {
	return nil, "", fmt.Errorf("compaction is only supported in agent mode")
}

func (s *Session) ReloadConfig() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	s.config = cfg
	s.Runtime.Config = cfg.Coder.ModelConfig()
	s.Runtime.Generator.Config = cfg.Coder.ModelConfig()
	s.Runtime.Generator.TitleModel = cfg.Title.ModelCode
	s.Runtime.Generator.BaseURL = cfg.Server.URL
	s.Runtime.Generator.Protocol = cfg.Server.Protocol
	s.Runtime.Generator.APIKey = cfg.Server.APIKey
	return nil
}

func (s *Session) GetGenerator() *generation.Generator {
	if s.Runtime == nil {
		return nil
	}
	return s.Runtime.Generator
}

func (s *Session) GetHistoryManager() *history.Manager {
	return s.historyManager
}

func (s *Session) GetCreatedAt() time.Time {
	return s.createdAt
}

func (s *Session) GetInstruction() string {
	return s.instruction
}

func (s *Session) GetContextFiles() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	files := make([]string, len(s.contextFiles))
	copy(files, s.contextFiles)
	return files
}

func (s *Session) SetContextFiles(files []string) {
	s.mu.Lock()
	s.contextFiles = files
	s.contextLoadedAt = time.Time{}
	s.mu.Unlock()
}

func AppendUnique(original []string, newItems []string) []string {
	return source.AppendUnique(original, newItems)
}

func (s *Session) GetLastModifiedFiles() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lastModifiedFiles
}

func (s *Session) SetLastModifiedFiles(files []string) {
	s.mu.Lock()
	s.lastModifiedFiles = files
	s.mu.Unlock()
}

func (s *Session) HasAppliedChanges() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hasAppliedChanges
}

func (s *Session) SetHasAppliedChanges(applied bool) {
	s.mu.Lock()
	s.hasAppliedChanges = applied
	s.mu.Unlock()
}

func (s *Session) GetMode() string {
	if s.mode == "" {
		return engine.ModeCoder
	}
	return s.mode
}

func (s *Session) GetReasoningEffort() string {
	return s.config.Coder.ReasoningEffort
}

func (s *Session) SetReasoningEffort(effort string) {
	s.config.Coder.ReasoningEffort = effort
	if s.Runtime != nil {
		s.Runtime.Config.ReasoningEffort = effort
		if s.Runtime.Generator != nil {
			s.Runtime.Generator.Config.ReasoningEffort = effort
		}
	}
}

func (s *Session) SetModel(model string) {
	s.config.Coder.ModelCode = model
	if s.Runtime != nil {
		s.Runtime.Config.ModelCode = model
		if s.Runtime.Generator != nil {
			s.Runtime.Generator.Config.ModelCode = model
		}
	}
}

func (s *Session) HasChatHistory() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hasChatHistoryLocked()
}

func (s *Session) hasChatHistoryLocked() bool {
	if s.historyFilename != "" {
		return true
	}
	for _, msg := range s.messages {
		switch msg.Type {
		case types.UserMessage, types.AIMessage, types.ImageMessage, types.ToolCallMessage, types.ToolResultMessage:
			if msg.Type == types.AIMessage && strings.TrimSpace(msg.Content) == "" {
				continue
			}
			return true
		}
	}
	return false
}

func (s *Session) IsStreaming() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isStreaming
}

func (s *Session) SetStreaming(v bool) {
	s.mu.Lock()
	s.isStreaming = v
	s.mu.Unlock()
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

func (s *Session) ReleaseMemory() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isStreaming {
		return
	}
	types.StripTransientMediaData(s.messages)
	s.projectSourceFiles = nil
	s.contextLoadedAt = time.Time{}
}

func (s *Session) Hibernate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isStreaming || s.historyFilename == "" {
		return
	}
	s.messages = nil
	s.projectSourceFiles = nil
	s.contextLoadedAt = time.Time{}
	s.hibernated = true
}
