package coder

import (
	"context"
	"fmt"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/types"
	"os"
	"path/filepath"
)

func (s *Session) SetCancelGeneration(cancel context.CancelFunc) {
	s.mu.Lock()
	s.cancelGeneration = cancel
	s.mu.Unlock()
}

func (s *Session) CancelGeneration() {
	s.mu.Lock()
	cancel := s.cancelGeneration
	s.cancelGeneration = nil
	s.activeStreamChan = nil
	s.isStreaming = false
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Session) GetPrompt() []types.Message {
	return s.BuildPrompt(s.messages)
}

func loadMessageImages(messages []types.Message) {
	repoRoot := project.Root()
	for i := range messages {
		if messages[i].Type == types.ImageMessage && messages[i].Data == nil {
			absPath := messages[i].Content
			if !filepath.IsAbs(absPath) && repoRoot != "" {
				absPath = filepath.Join(repoRoot, absPath)
			}
			data, err := os.ReadFile(absPath)
			if err != nil {
				continue
			}
			messages[i].Data = data
		}
	}
}

func (s *Session) StartGeneration() types.Event {
	if err := s.LoadContext(); err != nil {
		s.AddMessages(types.Message{
			Type:    types.CommandErrorResultMessage,
			Content: fmt.Sprintf("Failed to reload context before generation:\n%v", err),
		})
		return types.Event{Type: types.MessagesUpdated}
	}

	messages := s.GetPrompt()
	loadMessageImages(messages)

	instruction, chatMsgs := types.AssemblePrompt(messages, "", s.config.PDFMode)

	streamChan := make(chan types.StreamChunk, 100)
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.cancelGeneration = cancel
	s.activeStreamChan = streamChan
	s.isStreaming = true
	s.Runtime.Config = s.config.Coder.ModelConfig()
	s.mu.Unlock()
	go s.Runtime.Execute(ctx, instruction, chatMsgs, streamChan)

	s.AddMessages(types.Message{Type: types.AIMessage, Content: ""})

	return types.Event{
		Type: types.GenerationStarted,
		Data: streamChan,
	}
}
