package coder

import (
	"context"
	"fmt"
	"time"

	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/commands"
	"github.com/sokinpui/coder/internal/engine/source"
	"github.com/sokinpui/coder/internal/engine/token"
	"github.com/sokinpui/coder/internal/types"
)

var _ engine.EngineSession = (*Session)(nil)
var _ engine.ContextController = (*Session)(nil)
var _ engine.ChangeApplier = (*Session)(nil)
var _ engine.SideQuestioner = (*Session)(nil)

func (s *Session) GetID() string {
	return s.ID
}

func (s *Session) Capabilities() engine.Capability {
	return engine.CapContextFiles |
		engine.CapITF |
		engine.CapModelSwitch |
		engine.CapBranch |
		engine.CapRegenerate |
		engine.CapShell |
		engine.CapReasoningSwitch |
		engine.CapCompact
}

func (s *Session) TokenCount() int {
	s.mu.RLock()
	instruction := s.instruction
	contextFiles := append([]string(nil), s.contextFiles...)
	projectSourceFiles := append([]string(nil), s.projectSourceFiles...)
	messages := make([]types.Message, len(s.messages))
	copy(messages, s.messages)
	s.mu.RUnlock()

	if len(projectSourceFiles) == 0 && len(contextFiles) > 0 {
		projectSourceFiles, _ = source.LoadProjectSourceFiles(contextFiles)
	}
	return token.CountTokens(buildPromptFrom(instruction, projectSourceFiles, messages))
}

func (s *Session) Cancel() {
	s.CancelGeneration()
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
		shellGroupID := fmt.Sprintf("shell_%d", time.Now().UnixNano())
		s.AddMessages(types.Message{GroupID: shellGroupID, Type: types.ShellCmdMessage, Content: input})
		return out, success
	}

	cmdGroupID := fmt.Sprintf("cmd_%d", time.Now().UnixNano())
	msgType := types.CommandMessage
	if out.IsFileApply {
		msgType = types.FileApplyCmdMessage
	} else if out.IsFileApplyUndo {
		msgType = types.FileApplyUndoCmdMessage
	} else if success && out.IsContext {
		msgType = types.ContextCmdMessage
	} else if out.IsShell {
		msgType = types.ShellCmdMessage
	}
	s.AddMessages(types.Message{GroupID: cmdGroupID, Type: msgType, Content: input})

	if success {
		resType := types.CommandResultMessage
		if out.IsFileApply {
			resType = types.FileApplyCmdResultMessage
		} else if out.IsFileApplyUndo {
			resType = types.FileApplyUndoCmdResultMessage
		} else if out.IsShell {
			resType = types.ShellCmdResultMessage
		} else if out.IsContext {
			resType = types.ContextCmdResultMessage
		}
		s.AddMessages(types.Message{GroupID: cmdGroupID, Type: resType, Content: out.Payload})
	} else {
		errType := types.CommandErrorResultMessage
		if out.IsFileApply {
			errType = types.FileApplyCmdErrorMessage
		} else if out.IsFileApplyUndo {
			errType = types.FileApplyUndoCmdErrorMessage
		}
		s.AddMessages(types.Message{GroupID: cmdGroupID, Type: errType, Content: out.Payload})
	}
	if len(out.Messages) > 0 {
		for _, extraMsg := range out.Messages {
			extraMsg.GroupID = cmdGroupID
			s.AddMessages(extraMsg)
		}
	}
	return out, success
}

func (s *Session) CreateNew(mode string) (engine.EngineSession, error) {
	if mode == "" {
		mode = s.mode
	}
	return engine.NewSession(s.config, mode, s.instruction, s.contextFiles)
}

func (s *Session) Submit(ctx context.Context, input string) (<-chan types.SessionEvent, error) {
	s.mu.Lock()
	s.messages = append(s.messages, types.Message{ID: types.NewMessageID(), Type: types.UserMessage, Content: input})
	s.mu.Unlock()
	ev := s.StartGeneration()
	return s.bridgeStreamEvent(ctx, ev), nil
}

func (s *Session) Regenerate(messageIndex int) (<-chan types.SessionEvent, error) {
	ev := s.RegenerateFrom(messageIndex)
	return s.bridgeStreamEvent(context.Background(), ev), nil
}

func (s *Session) SnapshotMessages() ([]types.Message, error) {
	if err := s.LoadContext(); err != nil {
		return nil, err
	}
	messages := s.GetPrompt()
	loadMessageImages(messages)
	return messages, nil
}

func (s *Session) AskSideQuestion(ctx context.Context, messages []types.Message) (<-chan types.StreamChunk, error) {
	if s.Runtime == nil || s.Runtime.Generator == nil {
		return nil, fmt.Errorf("runtime not initialized")
	}
	pdfMode := ""
	if s.config != nil {
		pdfMode = s.config.PDFMode
	}
	instruction, chatMsgs := types.AssemblePrompt(messages, "", pdfMode)
	streamChan := make(chan types.StreamChunk, 100)
	cfg := s.config.Coder.ModelConfig()
	go s.Runtime.Generator.GenerateTask(ctx, instruction, chatMsgs, nil, streamChan, &cfg)
	return streamChan, nil
}

func (s *Session) markStreamFinished(ch chan types.StreamChunk) context.CancelFunc {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeStreamChan != ch {
		return nil
	}
	cancel := s.cancelGeneration
	s.cancelGeneration = nil
	s.activeStreamChan = nil
	s.isStreaming = false
	return cancel
}

func (s *Session) bridgeStreamEvent(ctx context.Context, ev types.Event) <-chan types.SessionEvent {
	eventChan := make(chan types.SessionEvent, 100)
	streamChan, ok := ev.Data.(chan types.StreamChunk)
	if !ok {
		close(eventChan)
		return eventChan
	}

	go func() {
		var cancel context.CancelFunc
		defer func() {
			if extra := s.markStreamFinished(streamChan); extra != nil {
				extra()
			}
			if cancel != nil {
				cancel()
			}
			close(eventChan)
		}()
		for {
			select {
			case <-ctx.Done():
				s.Cancel()
				return
			case chunk, ok := <-streamChan:
				if !ok {
					cancel = s.markStreamFinished(streamChan)
					eventChan <- types.SessionEvent{
						Kind:     types.EventComplete,
						Messages: s.GetMessages(),
					}
					return
				}
				if chunk.Error != nil {
					cancel = s.markStreamFinished(streamChan)
					errorContent := fmt.Sprintf("\n**Error:**\n```\n%v\n```\n", chunk.Error)
					msgs := s.GetMessages()
					if len(msgs) > 0 && msgs[len(msgs)-1].Type == types.AIMessage && msgs[len(msgs)-1].Content == "" {
						s.ReplaceLastMessage(types.Message{Type: types.CommandErrorResultMessage, Content: errorContent})
					} else {
						s.AddMessages(types.Message{Type: types.CommandErrorResultMessage, Content: errorContent})
					}
					eventChan <- types.SessionEvent{
						Kind:  types.EventError,
						Error: chunk.Error,
					}
					return
				}
				if chunk.ReasoningContent != "" {
					eventChan <- types.SessionEvent{
						Kind:             types.EventThinking,
						ReasoningContent: chunk.ReasoningContent,
					}
				}
				if chunk.Content != "" {
					s.appendToLastAI(chunk.Content)
					eventChan <- types.SessionEvent{
						Kind:    types.EventChunk,
						Content: chunk.Content,
					}
				}
				if chunk.ToolCall != nil {
					eventChan <- types.SessionEvent{
						Kind:          types.EventToolCall,
						ToolCallID:    chunk.ToolCall.ID,
						ToolName:      chunk.ToolCall.Name,
						ToolArguments: chunk.ToolCall.Arguments,
					}
				}
			}
		}
	}()
	return eventChan
}
