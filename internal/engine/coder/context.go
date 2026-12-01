package coder

import (
	"fmt"
	"os"
	"time"

	"github.com/sokinpui/coder/internal/engine"
	coderprompt "github.com/sokinpui/coder/internal/engine/coder/prompt"
	"github.com/sokinpui/coder/internal/engine/source"
	"github.com/sokinpui/coder/internal/project"
	"github.com/sokinpui/coder/internal/types"
)

func (s *Session) NeedsContextReload() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.needsContextReloadLocked()
}

func (s *Session) needsContextReloadLocked() bool {
	if len(s.projectSourceFiles) == 0 && len(s.contextFiles) > 0 {
		return true
	}
	if s.contextLoadedAt.IsZero() {
		return true
	}

	for _, file := range s.contextFiles {
		info, err := os.Stat(file)
		if err != nil || info.ModTime().After(s.contextLoadedAt) {
			return true
		}
	}
	return false
}

func (s *Session) LoadContext() error {
	s.mu.RLock()
	needs := s.needsContextReloadLocked()
	contextFiles := append([]string(nil), s.contextFiles...)
	s.mu.RUnlock()

	if !needs {
		return nil
	}

	if len(contextFiles) == 0 {
		s.mu.Lock()
		s.projectSourceFiles = nil
		s.contextLoadedAt = time.Now()
		s.mu.Unlock()
		return nil
	}

	files, err := source.LoadProjectSourceFiles(contextFiles)
	if err != nil {
		return fmt.Errorf("failed to load project source: %w", err)
	}

	s.mu.Lock()
	if len(files) == 0 {
		s.projectSourceFiles = nil
		s.contextLoadedAt = time.Now()
		s.mu.Unlock()
		return nil
	}
	s.projectSourceFiles = files
	s.contextLoadedAt = time.Now()
	s.mu.Unlock()
	return nil
}

func (s *Session) BuildPrompt(messages []types.Message) []types.Message {
	s.mu.RLock()
	mode := s.mode
	instruction := s.instruction
	projectSourceFiles := append([]string(nil), s.projectSourceFiles...)
	s.mu.RUnlock()
	return buildPromptFrom(mode, instruction, projectSourceFiles, messages)
}

func buildPromptFrom(mode, instruction string, projectSourceFiles []string, messages []types.Message) []types.Message {
	var result []types.Message

	switch mode {
	case engine.ModeCoder:
		instr := instruction
		if instr == "" {
			instr = coderprompt.Instructions
		}
		result = append(result, types.Message{Type: types.InstructionMessage, Content: instr})
		if dirInfo := project.DirInfo(); dirInfo != "" {
			result = append(result, types.Message{Type: types.DirectoryMessage, Content: dirInfo})
		}
		if len(projectSourceFiles) > 0 {
			result = append(result, types.Message{Type: types.SourceCodeMessage, Content: coderprompt.ProjectSourceCodeHeader})
			for _, fileContent := range projectSourceFiles {
				result = append(result, types.Message{Type: types.SourceCodeMessage, Content: fileContent})
			}
		}
	case engine.ModeChat:
		instr := instruction
		if instr == "" {
			instr = coderprompt.ChatInstructions
		}
		result = append(result, types.Message{Type: types.InstructionMessage, Content: instr})
		if len(projectSourceFiles) > 0 {
			result = append(result, types.Message{Type: types.SourceCodeMessage, Content: coderprompt.ProjectSourceCodeHeader})
			for _, fileContent := range projectSourceFiles {
				result = append(result, types.Message{Type: types.SourceCodeMessage, Content: fileContent})
			}
		}
	default:
	}

	for _, msg := range messages {
		if _, ok := msg.Type.ChatRole(); !ok {
			continue
		}
		result = append(result, msg)
	}

	return result
}
