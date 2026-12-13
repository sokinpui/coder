package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/commands"
	"github.com/sokinpui/coder/internal/types"
)

func (s *Server) handleContextList(raw json.RawMessage) (any, *RPCError) {
	var params SessionIDParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	ctxCtrl, ok := sess.(engine.ContextController)
	if !ok {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "context files not supported in this session"}
	}
	return ContextResult{Files: ctxCtrl.GetContextFiles()}, nil
}

func (s *Server) handleContextAdd(raw json.RawMessage) (any, *RPCError) {
	var params ContextPathsParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	ctxCtrl, ok := sess.(engine.ContextController)
	if !ok {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "context files not supported in this session"}
	}
	if len(params.Paths) == 0 {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "paths are required"}
	}

	out, success := sess.ExecuteCommand("/file " + commands.FormatArgs(params.Paths))
	if !success {
		return nil, &RPCError{Code: ErrInvalidParams, Message: out.Payload}
	}
	return ContextResult{
		Files:    ctxCtrl.GetContextFiles(),
		Summary:  out.Payload,
		Messages: toRPCMessages(sess.GetMessages()),
	}, nil
}

func (s *Server) handleContextExclude(raw json.RawMessage) (any, *RPCError) {
	var params ContextPathsParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	ctxCtrl, ok := sess.(engine.ContextController)
	if !ok {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "context files not supported in this session"}
	}
	if len(params.Paths) == 0 {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "paths are required"}
	}

	out, success := sess.ExecuteCommand("/exclude " + commands.FormatArgs(params.Paths))
	if !success {
		return nil, &RPCError{Code: ErrInvalidParams, Message: out.Payload}
	}
	return ContextResult{
		Files:    ctxCtrl.GetContextFiles(),
		Summary:  out.Payload,
		Messages: toRPCMessages(sess.GetMessages()),
	}, nil
}

func (s *Server) handleContextClear(raw json.RawMessage) (any, *RPCError) {
	var params SessionIDParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	ctxCtrl, ok := sess.(engine.ContextController)
	if !ok {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "context files not supported in this session"}
	}

	out, success := sess.ExecuteCommand("/clear_context")
	if !success {
		return nil, &RPCError{Code: ErrInternal, Message: out.Payload}
	}
	return ContextResult{
		Files:    ctxCtrl.GetContextFiles(),
		Summary:  out.Payload,
		Messages: toRPCMessages(sess.GetMessages()),
	}, nil
}

func (s *Server) handleITFApply(raw json.RawMessage) (any, *RPCError) {
	var params ITFApplyParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if !sess.Capabilities().Has(engine.CapITF) {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "itf is not supported in this session"}
	}

	var args []string
	for _, ext := range params.Extensions {
		trimmed := strings.TrimSpace(ext)
		if trimmed != "" && !strings.HasPrefix(trimmed, ".") {
			trimmed = "." + trimmed
		}
		if trimmed != "" {
			args = append(args, trimmed)
		}
	}
	for _, f := range params.Files {
		if strings.TrimSpace(f) != "" {
			args = append(args, f)
		}
	}
	argStr := commands.FormatArgs(args)

	var out engine.CommandOutput
	var success bool
	if params.MessageIndex == nil {
		cmdStr := "/itf"
		if argStr != "" {
			cmdStr += " " + argStr
		}
		out, success = sess.ExecuteCommand(cmdStr)
	} else {
		msgs := sess.GetMessages()
		idx := *params.MessageIndex
		if idx < 0 || idx >= len(msgs) {
			return nil, &RPCError{Code: ErrInvalidParams, Message: fmt.Sprintf("message index out of bounds: %d", idx)}
		}
		if msgs[idx].Type != types.AIMessage || msgs[idx].Content == "" {
			return nil, &RPCError{Code: ErrInvalidParams, Message: "target message is not a non-empty AI response"}
		}
		ctrl, ok := sess.(commands.SessionController)
		if !ok {
			return nil, &RPCError{Code: ErrInternal, Message: "session does not implement command controller"}
		}
		out, success = commands.ApplyItf(ctrl, msgs[idx].Content, argStr)
		groupID := fmt.Sprintf("cmd_%d", time.Now().UnixNano())
		resType := types.FileApplyCmdResultMessage
		if !success {
			resType = types.FileApplyCmdErrorMessage
		}
		sess.AddMessages(
			types.Message{GroupID: groupID, Type: types.FileApplyCmdMessage, Content: "/itf"},
			types.Message{GroupID: groupID, Type: resType, Content: out.Payload},
		)
	}

	var contextFiles []string
	if ctxCtrl, ok := sess.(engine.ContextController); ok {
		contextFiles = ctxCtrl.GetContextFiles()
	}
	_ = sess.SaveConversation()

	return ITFResult{
		FileApply:    out.FileApply,
		ContextFiles: contextFiles,
		Messages:     toRPCMessages(sess.GetMessages()),
	}, nil
}

func (s *Server) handleITFUndo(raw json.RawMessage) (any, *RPCError) {
	var params SessionIDParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if !sess.Capabilities().Has(engine.CapITF) {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "undo is not supported in this session"}
	}

	out, _ := sess.ExecuteCommand("/undo")
	var contextFiles []string
	if ctxCtrl, ok := sess.(engine.ContextController); ok {
		contextFiles = ctxCtrl.GetContextFiles()
	}
	_ = sess.SaveConversation()

	return ITFResult{
		FileApply:    out.FileApply,
		ContextFiles: contextFiles,
		Messages:     toRPCMessages(sess.GetMessages()),
	}, nil
}

func (s *Server) handleAgentReadFiles(raw json.RawMessage) (any, *RPCError) {
	var params AgentReadFilesParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	reader, ok := sess.(engine.AgentFileReader)
	if !ok {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "agent file reading not supported in this session"}
	}
	if len(params.Paths) == 0 {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "paths are required"}
	}

	input := params.Input
	if strings.TrimSpace(input) == "" {
		formatted := make([]string, len(params.Paths))
		for i, p := range params.Paths {
			formatted[i] = commands.FormatArg(p)
		}
		input = "@ " + strings.Join(formatted, " ")
	}

	out, success := reader.ReadAgentFiles(input, params.Paths)
	if !success {
		return nil, &RPCError{Code: ErrInvalidParams, Message: out.Payload}
	}
	_ = sess.SaveConversation()

	return AgentReadFilesResult{
		Summary:  out.Payload,
		Messages: toRPCMessages(sess.GetMessages()),
	}, nil
}

func (s *Server) handleBtwAsk(ctx context.Context, raw json.RawMessage) (any, *RPCError) {
	var params BtwAskParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	sq, ok := sess.(engine.SideQuestioner)
	if !ok {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "side questions are not supported in this session"}
	}

	snapshot, err := sq.SnapshotMessages()
	if err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: err.Error()}
	}

	reqMessages := make([]types.Message, 0, len(snapshot)+len(params.Messages)+1)
	reqMessages = append(reqMessages, snapshot...)
	for _, m := range params.Messages {
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		msgType := types.UserMessage
		if strings.EqualFold(m.Role, "assistant") {
			msgType = types.AIMessage
		}
		reqMessages = append(reqMessages, types.Message{Type: msgType, Content: m.Content})
	}
	if strings.TrimSpace(params.Question) != "" {
		reqMessages = append(reqMessages, types.Message{Type: types.UserMessage, Content: params.Question})
	}
	if len(reqMessages) == len(snapshot) {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "messages or question required"}
	}

	s.mu.Lock()
	if prevCancel, exists := s.activeBtw[params.SessionID]; exists {
		prevCancel()
	}
	btwCtx, cancel := context.WithCancel(ctx)
	s.activeBtw[params.SessionID] = cancel
	s.mu.Unlock()

	streamChan, err := sq.AskSideQuestion(btwCtx, reqMessages)
	if err != nil {
		cancel()
		s.mu.Lock()
		delete(s.activeBtw, params.SessionID)
		s.mu.Unlock()
		return nil, &RPCError{Code: ErrInternal, Message: err.Error()}
	}

	sessID := params.SessionID
	go func() {
		defer func() {
			cancel()
			s.mu.Lock()
			delete(s.activeBtw, sessID)
			s.mu.Unlock()
		}()

		for chunk := range streamChan {
			if chunk.Error != nil {
				_ = s.transport.Notify("btw.event", BtwEventNotification{
					SessionID: sessID,
					Kind:      "error",
					Error:     chunk.Error.Error(),
				})
				return
			}
			if chunk.ReasoningContent != "" {
				_ = s.transport.Notify("btw.event", BtwEventNotification{
					SessionID:        sessID,
					Kind:             "thinking",
					ReasoningContent: chunk.ReasoningContent,
				})
			}
			if chunk.Content != "" {
				_ = s.transport.Notify("btw.event", BtwEventNotification{
					SessionID: sessID,
					Kind:      "chunk",
					Content:   chunk.Content,
				})
			}
		}

		_ = s.transport.Notify("btw.event", BtwEventNotification{
			SessionID: sessID,
			Kind:      "complete",
		})
	}()

	return SessionAcceptedResult{
		Accepted:  true,
		SessionID: sessID,
	}, nil
}

func (s *Server) handleBtwCancel(raw json.RawMessage) (any, *RPCError) {
	var params SessionIDParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	if _, rpcErr := s.getSession(params.SessionID); rpcErr != nil {
		return nil, rpcErr
	}

	s.mu.Lock()
	cancel := s.activeBtw[params.SessionID]
	delete(s.activeBtw, params.SessionID)
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}

	return map[string]bool{"cancelled": true}, nil
}

func (s *Server) handleCommandExecute(raw json.RawMessage) (any, *RPCError) {
	var params CommandExecuteParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if strings.TrimSpace(params.Input) == "" {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "input is required"}
	}

	out, success := sess.ExecuteCommand(params.Input)
	return CommandExecuteResult{
		EventType:    int(out.Type),
		Payload:      out.Payload,
		SubmitPrompt: out.SubmitPrompt,
		Mode:         out.Mode,
		Success:      success,
		FileApply:    out.FileApply,
		Messages:     toRPCMessages(sess.GetMessages()),
	}, nil
}
