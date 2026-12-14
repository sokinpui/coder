package coder

import (
	"fmt"
	"github.com/sokinpui/coder/internal/engine/pdf"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/types"
	"os"
	"path/filepath"
	"strings"
)

func (s *Session) GetMessages() []types.Message {
	s.mu.RLock()
	defer s.mu.RUnlock()
	msgs := make([]types.Message, len(s.messages))
	copy(msgs, s.messages)
	return msgs
}

func (s *Session) AddMessages(msg ...types.Message) {
	types.EnsureMessageIDs(msg)
	s.mu.Lock()
	s.messages = append(s.messages, msg...)
	s.mu.Unlock()
}

func (s *Session) PrependMessages(msg ...types.Message) {
	types.EnsureMessageIDs(msg)
	s.mu.Lock()
	s.messages = append(msg, s.messages...)
	s.mu.Unlock()
}

func (s *Session) ReplaceLastMessage(msg types.Message) {
	types.EnsureMessageID(&msg)
	s.mu.Lock()
	if len(s.messages) > 0 {
		s.messages[len(s.messages)-1] = msg
	}
	s.mu.Unlock()
}

func (s *Session) appendToLastAI(delta string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := len(s.messages); n > 0 && s.messages[n-1].Type == types.AIMessage {
		s.messages[n-1].Content += delta
		return
	}
	s.messages = append(s.messages, types.Message{ID: types.NewMessageID(), Type: types.AIMessage, Content: delta})
}

func (s *Session) DeleteMessages(indices []int) {
	if len(indices) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	expanded := types.ExpandGroupIndices(s.messages, indices)
	if len(expanded) == 0 {
		return
	}

	repoRoot := project.Root()
	toDelete := make(map[int]struct{}, len(expanded))
	for _, idx := range expanded {
		if idx < 0 || idx >= len(s.messages) {
			continue
		}
		toDelete[idx] = struct{}{}

		msg := s.messages[idx]
		if msg.Type == types.ImageMessage && repoRoot != "" {
			imagePath := filepath.Join(repoRoot, msg.Content)
			if !strings.HasPrefix(imagePath, filepath.Join(repoRoot, ".coder", "images")) {
				continue
			}
			_ = os.Remove(imagePath)
		}
		if msg.Type == types.PDFMessage && repoRoot != "" {
			if meta, ok := types.ParsePDFMetadata(msg.Content); ok && meta.CacheDir != "" {
				pdf.EvictCache(meta.CacheDir)
				_ = os.RemoveAll(filepath.Join(repoRoot, meta.CacheDir))
			}
		}
	}

	newMessages := make([]types.Message, 0, len(s.messages)-len(toDelete))
	for i, msg := range s.messages {
		if _, found := toDelete[i]; !found {
			newMessages = append(newMessages, msg)
		}
	}
	s.messages = newMessages
}

func (s *Session) EditMessage(index int, newContent string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if index < 0 || index >= len(s.messages) {
		return fmt.Errorf("index out of bounds: %d", index)
	}
	if s.messages[index].Type != types.UserMessage {
		return fmt.Errorf("can only edit user messages, but got type %v at index %d", s.messages[index].Type, index)
	}

	s.messages[index].Content = newContent
	return nil
}
