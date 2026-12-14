package coder

import (
	"fmt"
	"os"
	"time"

	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/history"
	"github.com/sokinpui/coder/internal/types"
)

func (s *Session) SaveConversation() error {
	s.mu.Lock()
	if !s.hasChatHistoryLocked() && s.historyFilename == "" && len(s.queuedPrompts) == 0 {
		s.mu.Unlock()
		return nil
	}
	if len(s.messages) == 0 && s.historyFilename != "" && len(s.queuedPrompts) == 0 && s.draftInput == "" {
		s.mu.Unlock()
		return nil
	}

	if s.historyFilename == "" {
		s.historyFilename = s.ID
	}

	types.EnsureMessageIDs(s.messages)
	msgsCopy := make([]types.Message, len(s.messages))
	copy(msgsCopy, s.messages)
	ctxFilesCopy := append([]string(nil), s.contextFiles...)
	exclusionsCopy := append([]string(nil), s.config.Coder.Context.Exclusions...)
	lastModifiedCopy := append([]string(nil), s.lastModifiedFiles...)
	queuedCopy := append([]string(nil), s.queuedPrompts...)
	data := &history.ConversationData{
		Filename:          s.historyFilename,
		Title:             s.title,
		Mode:              s.GetMode(),
		CreatedAt:         s.createdAt,
		Messages:          msgsCopy,
		ContextFiles:      ctxFilesCopy,
		Exclusions:        exclusionsCopy,
		Instruction:       s.instruction,
		ModelCode:         s.config.Coder.ModelCode,
		ReasoningEffort:   s.config.Coder.ReasoningEffort,
		HasAppliedChanges: s.hasAppliedChanges,
		LastModifiedFiles: lastModifiedCopy,
		QueuedPrompts:     queuedCopy,
		DraftInput:        s.draftInput,
	}
	s.mu.Unlock()

	wd, err := os.Getwd()
	if err != nil {
		wd = ""
	}
	data.WorkingDir = wd

	return s.historyManager.SaveConversation(data)
}

func (s *Session) GetHistoryFilename() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.historyFilename
}

func (s *Session) LoadConversation(filename string) error {
	s.mu.RLock()
	shouldSave := s.hasChatHistoryLocked()
	s.mu.RUnlock()
	if shouldSave {
		_ = s.SaveConversation()
	}

	metadata, messages, err := s.historyManager.LoadConversation(filename)
	if err != nil {
		return fmt.Errorf("failed to load conversation %s: %w", filename, err)
	}

	s.mu.Lock()
	s.mode = engine.NormalizeMode(metadata.Mode)
	s.messages = messages
	s.title = metadata.Title
	s.titleGenerated = true
	s.createdAt = metadata.CreatedAt
	s.historyFilename = filename
	s.contextFiles = metadata.ContextFiles
	s.instruction = metadata.Instruction
	s.hasAppliedChanges = metadata.HasAppliedChanges
	s.lastModifiedFiles = metadata.LastModifiedFiles
	s.queuedPrompts = append([]string(nil), metadata.QueuedPrompts...)
	s.draftInput = metadata.DraftInput
	s.projectSourceFiles = nil
	s.contextLoadedAt = time.Time{}
	s.mu.Unlock()

	if metadata.ModelCode != "" {
		s.SetModel(metadata.ModelCode)
	}
	if metadata.ReasoningEffort != "" {
		s.SetReasoningEffort(metadata.ReasoningEffort)
	}

	return nil
}

func (s *Session) Branch(endMessageIndex int) (engine.EngineSession, error) {
	s.mu.RLock()
	if endMessageIndex < 0 || endMessageIndex >= len(s.messages) {
		s.mu.RUnlock()
		return nil, fmt.Errorf("invalid index for branching: %d", endMessageIndex)
	}

	messagesToKeep := append([]types.Message(nil), s.messages[:endMessageIndex+1]...)
	mode := s.mode
	instruction := s.instruction
	contextFiles := append([]string(nil), s.contextFiles...)
	title := s.title
	s.mu.RUnlock()

	newSess, err := NewWithMessages(s.config, messagesToKeep, mode, instruction, contextFiles)
	if err != nil {
		return nil, err
	}
	newSess.title = fmt.Sprintf("branch of %s", title)
	newSess.titleGenerated = true

	return newSess, nil
}

func (s *Session) RegenerateFrom(messageIndex int) types.Event {
	s.mu.Lock()
	if messageIndex < 0 || messageIndex >= len(s.messages) {
		s.messages = append(s.messages, types.Message{
			ID:      types.NewMessageID(),
			Type:    types.CommandErrorResultMessage,
			Content: "Invalid index for regeneration.",
		})
		s.mu.Unlock()
		return types.Event{Type: types.MessagesUpdated}
	}
	if !s.messages[messageIndex].Type.IsRegeneratable() {
		s.messages = append(s.messages, types.Message{
			ID:      types.NewMessageID(),
			Type:    types.CommandErrorResultMessage,
			Content: "Invalid index for regeneration.",
		})
		s.mu.Unlock()
		return types.Event{Type: types.MessagesUpdated}
	}

	s.messages = s.messages[:messageIndex+1]
	s.mu.Unlock()
	return s.StartGeneration()
}
