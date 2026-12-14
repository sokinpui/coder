package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/sokinpui/coder/internal/engine/pdf"
	"github.com/sokinpui/coder/internal/types"
)

func sendSessionEvent(ctx context.Context, ch chan<- types.SessionEvent, ev types.SessionEvent) bool {
	select {
	case <-ctx.Done():
		return false
	case ch <- ev:
		return true
	}
}

func (s *Session) markStreamFinished(seq uint64) {
	s.mu.Lock()
	if s.streamSeq == seq {
		s.cancelFunc = nil
		s.isStreaming = false
	}
	s.mu.Unlock()
}

func (s *Session) runAgentLoop(ctx context.Context) (<-chan types.SessionEvent, error) {
	runCtx, cancel := context.WithCancel(ctx)
	runCtx = pdf.WithSessionID(runCtx, s.ID)
	if s.Config != nil {
		runCtx = pdf.WithMode(runCtx, s.Config.PDFMode)
	}
	s.mu.Lock()
	s.streamSeq++
	seq := s.streamSeq
	s.cancelFunc = cancel
	s.isStreaming = true
	s.mu.Unlock()

	chunkChan := make(chan AgentStreamChunk, 100)
	eventChan := make(chan types.SessionEvent, 100)

	prepared := s.PrepareMessages()
	instr := s.getEffectiveInstruction()
	go func() {
		s.Runtime.AgentLoop(runCtx, instr, prepared, chunkChan)
	}()

	go func() {
		defer func() {
			s.markStreamFinished(seq)
			cancel()
			close(eventChan)
		}()

		var currentToolGroupID string
		for {
			select {
			case <-runCtx.Done():
				s.mu.Lock()
				if s.streamSeq == seq {
					s.cancelFunc = nil
					s.isStreaming = false
					s.sealOpenToolCallsLocked("Interrupted by user.")
				}
				s.mu.Unlock()
				select {
				case eventChan <- types.SessionEvent{
					Kind:  types.EventError,
					Error: runCtx.Err(),
				}:
				default:
				}
				return
			case chunk, ok := <-chunkChan:
				if !ok {
					s.mu.Lock()
					if s.streamSeq == seq {
						s.cancelFunc = nil
						s.isStreaming = false
						s.sealOpenToolCallsLocked("Tool call interrupted.")
					}
					s.mu.Unlock()
					sendSessionEvent(runCtx, eventChan, types.SessionEvent{
						Kind:     types.EventComplete,
						Messages: s.GetMessages(),
					})
					return
				}

				if len(chunk.Messages) > 0 {
					s.mu.Lock()
					if runCtx.Err() != nil {
						s.mu.Unlock()
						return
					}
					s.Messages = mergeStreamMessages(s.Messages, chunk.Messages)
					s.mu.Unlock()
				}

				if chunk.State != "" {
					if !sendSessionEvent(runCtx, eventChan, types.SessionEvent{
						Kind:    types.EventThinking,
						Content: chunk.State,
					}) {
						return
					}
				}
				if chunk.ReasoningContent != "" {
					if !sendSessionEvent(runCtx, eventChan, types.SessionEvent{
						Kind:             types.EventThinking,
						ReasoningContent: chunk.ReasoningContent,
					}) {
						return
					}
				}
				if chunk.ToolCallDelta != nil {
					s.mu.Lock()
					if runCtx.Err() != nil {
						s.mu.Unlock()
						return
					}
					delta := chunk.ToolCallDelta
					msgs := s.Messages
					var targetMsg *types.Message
					if len(msgs) > 0 && msgs[len(msgs)-1].Type == types.ToolCallMessage {
						targetMsg = &s.Messages[len(msgs)-1]
						currentToolGroupID = targetMsg.GroupID
					} else {
						currentToolGroupID = fmt.Sprintf("tc_%d", time.Now().UnixNano())
						s.Messages = append(s.Messages, types.Message{
							ID:      types.NewMessageID(),
							GroupID: currentToolGroupID,
							Type:    types.ToolCallMessage,
						})
						targetMsg = &s.Messages[len(s.Messages)-1]
					}
					for len(targetMsg.ToolCalls) <= delta.Index {
						targetMsg.ToolCalls = append(targetMsg.ToolCalls, types.ToolCall{})
					}
					if delta.ID != "" {
						targetMsg.ToolCalls[delta.Index].ID = delta.ID
					}
					if delta.Name != "" {
						targetMsg.ToolCalls[delta.Index].Name = delta.Name
					}
					if delta.ArgumentsDelta != "" {
						targetMsg.ToolCalls[delta.Index].Arguments += delta.ArgumentsDelta
					}
					currTC := targetMsg.ToolCalls[delta.Index]
					s.mu.Unlock()
					if !sendSessionEvent(runCtx, eventChan, types.SessionEvent{
						Kind:          types.EventToolCallDelta,
						ToolCallIndex: delta.Index,
						ToolCallID:    currTC.ID,
						ToolName:      currTC.Name,
						ToolArguments: currTC.Arguments,
					}) {
						return
					}
				}
				if chunk.ToolCall != nil {
					s.mu.Lock()
					if runCtx.Err() != nil {
						s.mu.Unlock()
						return
					}
					msgs := s.Messages
					var found bool
					if len(msgs) > 0 && msgs[len(msgs)-1].Type == types.ToolCallMessage {
						tcMsg := &s.Messages[len(msgs)-1]
						currentToolGroupID = tcMsg.GroupID
						for i, existing := range tcMsg.ToolCalls {
							if (existing.ID != "" && existing.ID == chunk.ToolCall.CallID) ||
								(existing.Name != "" && existing.Name == chunk.ToolCall.Name) {
								tcMsg.ToolCalls[i] = types.ToolCall{
									ID:        chunk.ToolCall.CallID,
									Name:      chunk.ToolCall.Name,
									Arguments: chunk.ToolCall.Arguments,
								}
								found = true
								break
							}
						}
					}
					if !found {
						currentToolGroupID = fmt.Sprintf("tc_%d", time.Now().UnixNano())
						s.Messages = append(s.Messages, types.Message{
							ID:      types.NewMessageID(),
							GroupID: currentToolGroupID,
							Type:    types.ToolCallMessage,
							ToolCalls: []types.ToolCall{
								{
									ID:        chunk.ToolCall.CallID,
									Name:      chunk.ToolCall.Name,
									Arguments: chunk.ToolCall.Arguments,
								},
							},
						})
					}
					s.mu.Unlock()
					if !sendSessionEvent(runCtx, eventChan, types.SessionEvent{
						Kind:          types.EventToolCall,
						ToolCallID:    chunk.ToolCall.CallID,
						ToolName:      chunk.ToolCall.Name,
						ToolArguments: chunk.ToolCall.Arguments,
					}) {
						return
					}
				}
				if chunk.ToolConfirm != nil {
					if !sendSessionEvent(runCtx, eventChan, types.SessionEvent{
						Kind:    types.EventToolConfirm,
						Confirm: chunk.ToolConfirm,
					}) {
						return
					}
				}
				if chunk.ToolOutputChunk != "" && chunk.ToolCall != nil {
					s.mu.Lock()
					if runCtx.Err() != nil {
						s.mu.Unlock()
						return
					}
					msgs := s.Messages
					var found bool
					for i := len(msgs) - 1; i >= 0; i-- {
						if msgs[i].Type == types.ToolResultMessage && msgs[i].ToolCallID == chunk.ToolCall.CallID {
							s.Messages[i].Content += chunk.ToolOutputChunk
							found = true
							break
						}
					}
					if !found {
						s.Messages = appendToolResultInGroup(s.Messages, currentToolGroupID, types.Message{
							ID:         types.NewMessageID(),
							GroupID:    currentToolGroupID,
							Type:       types.ToolResultMessage,
							Content:    chunk.ToolOutputChunk,
							ToolCallID: chunk.ToolCall.CallID,
						})
					}
					s.mu.Unlock()
					if !sendSessionEvent(runCtx, eventChan, types.SessionEvent{
						Kind:            types.EventToolOutputChunk,
						ToolCallID:      chunk.ToolCall.CallID,
						ToolName:        chunk.ToolCall.Name,
						ToolOutputChunk: chunk.ToolOutputChunk,
					}) {
						return
					}
				}
				if chunk.ToolResult != nil {
					s.mu.Lock()
					if runCtx.Err() != nil {
						s.mu.Unlock()
						return
					}
					msgs := s.Messages
					var found bool
					for i := len(msgs) - 1; i >= 0; i-- {
						if msgs[i].Type == types.ToolResultMessage && msgs[i].ToolCallID == chunk.ToolResult.CallID {
							s.Messages[i].Content = chunk.ToolResult.Output
							found = true
							break
						}
					}
					if !found {
						s.Messages = appendToolResultInGroup(s.Messages, currentToolGroupID, types.Message{
							ID:         types.NewMessageID(),
							GroupID:    currentToolGroupID,
							Type:       types.ToolResultMessage,
							Content:    chunk.ToolResult.Output,
							ToolCallID: chunk.ToolResult.CallID,
						})
					}
					if len(chunk.ToolResult.Images) > 0 {
						types.EnsureMessageIDs(chunk.ToolResult.Images)
						s.Messages = append(s.Messages, chunk.ToolResult.Images...)
						for imgIdx := len(s.Messages) - len(chunk.ToolResult.Images); imgIdx < len(s.Messages); imgIdx++ {
							types.EnsureMessageID(&s.Messages[imgIdx])
							s.Messages[imgIdx].GroupID = currentToolGroupID
						}
					}
					s.mu.Unlock()
					if !sendSessionEvent(runCtx, eventChan, types.SessionEvent{
						Kind:       types.EventToolResult,
						ToolCallID: chunk.ToolResult.CallID,
						ToolName:   chunk.ToolResult.Name,
						ToolOutput: chunk.ToolResult.Output,
					}) {
						return
					}
				}
				if chunk.Content != "" {
					s.mu.Lock()
					if runCtx.Err() != nil {
						s.mu.Unlock()
						return
					}
					msgs := s.Messages
					if len(msgs) > 0 && msgs[len(msgs)-1].Type == types.AIMessage {
						s.Messages[len(msgs)-1].Content += chunk.Content
					} else {
						s.Messages = append(s.Messages, types.Message{
							ID:      types.NewMessageID(),
							Type:    types.AIMessage,
							Content: chunk.Content,
						})
					}
					s.mu.Unlock()
					if !sendSessionEvent(runCtx, eventChan, types.SessionEvent{
						Kind:    types.EventChunk,
						Content: chunk.Content,
					}) {
						return
					}
				}
			}
		}
	}()

	return eventChan, nil
}

func mergeStreamMessages(prev, next []types.Message) []types.Message {
	merged := append([]types.Message(nil), next...)
	for i := range merged {
		if i < len(prev) &&
			prev[i].ID != "" &&
			prev[i].Type == merged[i].Type &&
			prev[i].GroupID == merged[i].GroupID &&
			prev[i].ToolCallID == merged[i].ToolCallID {
			merged[i].ID = prev[i].ID
		}
	}
	types.EnsureMessageIDs(merged)
	return merged
}

func (s *Session) SnapshotMessages() ([]types.Message, error) {
	prepared := s.PrepareMessages()
	return sealOpenToolCalls(prepared, "Tool call still running in main session."), nil
}

func (s *Session) AskSideQuestion(ctx context.Context, messages []types.Message) (<-chan types.StreamChunk, error) {
	if s.Runtime == nil || s.Runtime.Generator == nil {
		return nil, fmt.Errorf("runtime not initialized")
	}

	pdfMode := ""
	if s.Config != nil {
		pdfMode = s.Config.PDFMode
	}
	instr := s.getEffectiveInstruction()
	instruction, chatMsgs := types.AssemblePrompt(messages, instr, pdfMode)

	streamChan := make(chan types.StreamChunk, 100)
	cfg := s.Runtime.Config
	go s.Runtime.Generator.GenerateTask(ctx, instruction, chatMsgs, nil, streamChan, &cfg)
	return streamChan, nil
}
