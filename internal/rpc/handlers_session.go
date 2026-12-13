package rpc

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/engine/commands"
	"github.com/sokinpui/coder/internal/engine/history"
	"github.com/sokinpui/coder/internal/engine/source"
	"github.com/sokinpui/coder/internal/types"
)

func (s *Server) handleSessionNew(raw json.RawMessage) (any, *RPCError) {
	var params SessionNewParams
	if err := decodeOptionalParams(raw, &params); err != nil {
		return nil, err
	}

	mode := params.Mode
	if mode == "" {
		mode = s.opts.DefaultMode
	}
	mode = engine.NormalizeMode(mode)

	instruction := params.Instruction
	if instruction == "" {
		instruction = s.opts.Instruction
	}

	s.mu.RLock()
	cfg := s.cloneConfigLocked()
	s.mu.RUnlock()

	sess, err := engine.NewSession(cfg, mode, instruction, params.ContextFiles)
	if err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: err.Error()}
	}

	if params.Model != "" {
		sess.SetModel(params.Model)
	}
	if params.ReasoningEffort != "" {
		sess.SetReasoningEffort(params.ReasoningEffort)
	}

	s.mu.Lock()
	s.sessions[sess.GetID()] = sess
	s.mu.Unlock()

	return toSessionSnapshot(sess), nil
}

func (s *Server) handleSessionList(raw json.RawMessage) (any, *RPCError) {
	var params SessionListParams
	if err := decodeOptionalParams(raw, &params); err != nil {
		return nil, err
	}

	histMgr, err := history.NewManager()
	if err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: err.Error()}
	}

	histItems, err := histMgr.ListConversationsByMode(params.Mode)
	if err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: err.Error()}
	}
	if histItems == nil {
		histItems = []history.ConversationInfo{}
	}

	s.mu.RLock()
	active := make([]ActiveSessionSummary, 0, len(s.sessions))
	for _, sess := range s.sessions {
		if params.Mode != "" && sess.GetMode() != engine.NormalizeMode(params.Mode) {
			continue
		}
		active = append(active, ActiveSessionSummary{
			SessionID:       sess.GetID(),
			HistoryFilename: sess.GetHistoryFilename(),
			Mode:            sess.GetMode(),
			Title:           sess.GetTitle(),
			IsStreaming:     sess.IsStreaming(),
			TokenCount:      sess.TokenCount(),
		})
	}
	s.mu.RUnlock()

	return SessionListResult{
		History: histItems,
		Active:  active,
	}, nil
}

func (s *Server) handleSessionLoad(raw json.RawMessage) (any, *RPCError) {
	var params SessionLoadParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.ID) == "" {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "id is required"}
	}

	s.mu.RLock()
	for _, existing := range s.sessions {
		if existing.GetHistoryFilename() == params.ID || existing.GetID() == params.ID {
			s.mu.RUnlock()
			return toSessionSnapshot(existing), nil
		}
	}
	cfg := s.cloneConfigLocked()
	s.mu.RUnlock()

	histMgr, err := history.NewManager()
	if err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: err.Error()}
	}

	meta, _, err := histMgr.LoadConversation(params.ID)
	if err != nil {
		return nil, &RPCError{Code: ErrInvalidParams, Message: err.Error()}
	}

	sess, err := engine.NewSession(cfg, meta.Mode, meta.Instruction, meta.ContextFiles)
	if err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: err.Error()}
	}
	if err := sess.LoadConversation(params.ID); err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: err.Error()}
	}

	s.mu.Lock()
	s.sessions[sess.GetID()] = sess
	s.mu.Unlock()

	return toSessionSnapshot(sess), nil
}

func (s *Server) handleSessionGet(raw json.RawMessage) (any, *RPCError) {
	var params SessionIDParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	return toSessionSnapshot(sess), nil
}

func (s *Server) handleSessionClose(raw json.RawMessage) (any, *RPCError) {
	var params SessionIDParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}

	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}

	s.cancelSessionWork(params.SessionID)
	_ = sess.SaveConversation()
	sess.ReleaseMemory()

	s.mu.Lock()
	delete(s.sessions, params.SessionID)
	s.mu.Unlock()

	return map[string]bool{"closed": true}, nil
}

func (s *Server) handleSessionRename(raw json.RawMessage) (any, *RPCError) {
	var params SessionRenameParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if strings.TrimSpace(params.Title) == "" {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "title is required"}
	}
	sess.SetTitle(params.Title)
	_ = sess.SaveConversation()
	return toSessionSnapshot(sess), nil
}

func (s *Server) handleSessionSetModel(raw json.RawMessage) (any, *RPCError) {
	var params SessionSetModelParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if !sess.Capabilities().Has(engine.CapModelSwitch) {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "model switching not supported in this session"}
	}
	if strings.TrimSpace(params.Model) == "" {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "model is required"}
	}
	sess.SetModel(params.Model)
	return toSessionSnapshot(sess), nil
}

func (s *Server) handleSessionSetReasoning(raw json.RawMessage) (any, *RPCError) {
	var params SessionSetReasoningParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if !sess.Capabilities().Has(engine.CapReasoningSwitch) {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "reasoning switching not supported in this session"}
	}
	effort := strings.ToLower(strings.TrimSpace(params.ReasoningEffort))
	if effort == "off" {
		effort = "none"
	}
	sess.SetReasoningEffort(effort)
	return toSessionSnapshot(sess), nil
}

func (s *Server) handleSessionDeleteMessages(raw json.RawMessage) (any, *RPCError) {
	var params SessionDeleteMessagesParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if sess.IsStreaming() {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "cannot delete messages while session is streaming"}
	}
	sess.DeleteMessages(params.Indices)
	_ = sess.SaveConversation()
	return toSessionSnapshot(sess), nil
}

func (s *Server) handleSessionEditMessage(raw json.RawMessage) (any, *RPCError) {
	var params SessionEditMessageParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if sess.IsStreaming() {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "cannot edit messages while session is streaming"}
	}
	if err := sess.EditMessage(params.Index, params.Content); err != nil {
		return nil, &RPCError{Code: ErrInvalidParams, Message: err.Error()}
	}
	_ = sess.SaveConversation()
	return toSessionSnapshot(sess), nil
}

func (s *Server) handleSessionBranch(raw json.RawMessage) (any, *RPCError) {
	var params SessionBranchParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if !sess.Capabilities().Has(engine.CapBranch) {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "branching not supported in this session"}
	}
	if sess.IsStreaming() {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "cannot branch while session is streaming"}
	}

	newSess, err := sess.Branch(params.EndMessageIndex)
	if err != nil {
		return nil, &RPCError{Code: ErrInvalidParams, Message: err.Error()}
	}

	s.mu.Lock()
	s.sessions[newSess.GetID()] = newSess
	s.mu.Unlock()
	_ = newSess.SaveConversation()

	return toSessionSnapshot(newSess), nil
}

func (s *Server) handleSessionCompact(ctx context.Context, raw json.RawMessage) (any, *RPCError) {
	var params SessionCompactParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if !sess.Capabilities().Has(engine.CapCompact) {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "compaction not supported in this session"}
	}
	if sess.IsStreaming() {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "cannot compact while session is streaming"}
	}

	newSess, summary, err := sess.Compact(ctx, params.Focus)
	if err != nil {
		return nil, &RPCError{Code: ErrInternal, Message: err.Error()}
	}

	s.mu.Lock()
	s.sessions[newSess.GetID()] = newSess
	s.mu.Unlock()

	return SessionCompactResult{
		Session: toSessionSnapshot(newSess),
		Summary: summary,
	}, nil
}

func (s *Server) handleSessionSubmit(ctx context.Context, raw json.RawMessage) (any, *RPCError) {
	var params SessionSubmitParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if strings.TrimSpace(params.Input) == "" && len(params.Attachments) == 0 {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "input or attachments required"}
	}

	s.mu.Lock()
	if _, running := s.activeRuns[params.SessionID]; running || sess.IsStreaming() {
		s.mu.Unlock()
		return nil, &RPCError{Code: ErrInvalidParams, Message: "session is already streaming"}
	}
	turnCtx, cancel := context.WithCancel(ctx)
	turn := &activeTurn{
		cancel: cancel,
		done:   make(chan struct{}),
	}
	s.activeRuns[params.SessionID] = turn
	s.mu.Unlock()

	cleanupTurn := func() {
		cancel()
		s.mu.Lock()
		if cur, ok := s.activeRuns[params.SessionID]; ok && cur == turn {
			delete(s.activeRuns, params.SessionID)
		}
		s.mu.Unlock()
		close(turn.done)
	}

	if len(params.Attachments) > 0 {
		if err := s.applyAttachments(sess, params.Attachments); err != nil {
			cleanupTurn()
			return nil, &RPCError{Code: ErrInvalidParams, Message: err.Error()}
		}
	}

	if strings.TrimSpace(params.Input) == "" {
		cleanupTurn()
		_ = sess.SaveConversation()
		_ = s.transport.Notify("session.event", SessionEventNotification{
			SessionID:  sess.GetID(),
			Kind:       "complete",
			Messages:   toRPCMessages(sess.GetMessages()),
			TokenCount: sess.TokenCount(),
		})
		return SessionAcceptedResult{Accepted: true, SessionID: sess.GetID()}, nil
	}

	if !sess.IsTitleGenerated() {
		s.spawnTitleGeneration(sess, params.Input)
	}

	eventChan, err := sess.Submit(turnCtx, params.Input)
	if err != nil {
		cleanupTurn()
		return nil, &RPCError{Code: ErrInternal, Message: err.Error()}
	}

	go s.pumpSessionEvents(turnCtx, sess, eventChan, cleanupTurn)

	return SessionAcceptedResult{
		Accepted:  true,
		SessionID: sess.GetID(),
	}, nil
}

func (s *Server) handleSessionRegenerate(ctx context.Context, raw json.RawMessage) (any, *RPCError) {
	var params SessionRegenerateParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}
	if !sess.Capabilities().Has(engine.CapRegenerate) {
		return nil, &RPCError{Code: ErrInvalidParams, Message: "regeneration not supported in this session"}
	}

	s.mu.Lock()
	if _, running := s.activeRuns[params.SessionID]; running || sess.IsStreaming() {
		s.mu.Unlock()
		return nil, &RPCError{Code: ErrInvalidParams, Message: "session is already streaming"}
	}
	turnCtx, cancel := context.WithCancel(ctx)
	turn := &activeTurn{
		cancel: cancel,
		done:   make(chan struct{}),
	}
	s.activeRuns[params.SessionID] = turn
	s.mu.Unlock()

	cleanupTurn := func() {
		cancel()
		s.mu.Lock()
		if cur, ok := s.activeRuns[params.SessionID]; ok && cur == turn {
			delete(s.activeRuns, params.SessionID)
		}
		s.mu.Unlock()
		close(turn.done)
	}

	eventChan, err := sess.Regenerate(params.MessageIndex)
	if err != nil {
		cleanupTurn()
		return nil, &RPCError{Code: ErrInvalidParams, Message: err.Error()}
	}

	go s.pumpSessionEvents(turnCtx, sess, eventChan, cleanupTurn)

	return SessionAcceptedResult{
		Accepted:  true,
		SessionID: sess.GetID(),
	}, nil
}

func (s *Server) handleSessionCancel(raw json.RawMessage) (any, *RPCError) {
	var params SessionIDParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	sess, rpcErr := s.getSession(params.SessionID)
	if rpcErr != nil {
		return nil, rpcErr
	}

	s.cancelSessionWork(params.SessionID)
	_ = sess.SaveConversation()
	return map[string]bool{"cancelled": true}, nil
}

func (s *Server) cancelSessionWork(sessionID string) {
	s.mu.RLock()
	sess := s.sessions[sessionID]
	turn := s.activeRuns[sessionID]
	btwCancel := s.activeBtw[sessionID]
	s.mu.RUnlock()

	if btwCancel != nil {
		btwCancel()
	}
	if turn != nil {
		turn.cancel()
	}
	if sess != nil && sess.IsStreaming() {
		sess.Cancel()
	}
	if turn != nil {
		<-turn.done
	}
}

func (s *Server) applyAttachments(sess engine.EngineSession, attachments []Attachment) error {
	var pathInputs []string
	for _, att := range attachments {
		kind := strings.ToLower(strings.TrimSpace(att.Type))
		if kind == "" {
			kind = "file"
		}

		if att.DataBase64 != "" {
			rawBytes, err := base64.StdEncoding.DecodeString(att.DataBase64)
			if err != nil {
				return fmt.Errorf("invalid attachment base64 data: %w", err)
			}
			ext := extFromMimeType(att.MimeType, ".png")
			relPath, err := source.SaveImageToRepo(rawBytes, ext)
			if err != nil {
				return err
			}
			sess.AddMessages(types.Message{
				Type:    types.ImageMessage,
				Content: relPath,
				Data:    rawBytes,
			})
			continue
		}

		p := strings.TrimSpace(att.Path)
		if p == "" {
			return fmt.Errorf("attachment requires path or dataBase64")
		}
		if kind == "pdf" && strings.TrimSpace(att.Pages) != "" {
			p = fmt.Sprintf("%s (pages: %s)", p, strings.TrimSpace(att.Pages))
		}
		pathInputs = append(pathInputs, p)
	}

	if len(pathInputs) == 0 {
		return nil
	}

	if reader, ok := sess.(engine.AgentFileReader); ok {
		formatted := make([]string, len(pathInputs))
		for i, p := range pathInputs {
			formatted[i] = commands.FormatArg(p)
		}
		out, success := reader.ReadAgentFiles("@ "+strings.Join(formatted, " "), pathInputs)
		if !success {
			return fmt.Errorf("%s", out.Payload)
		}
		return nil
	}

	if sess.Capabilities().Has(engine.CapContextFiles) {
		formatted := make([]string, len(pathInputs))
		for i, p := range pathInputs {
			formatted[i] = commands.FormatArg(p)
		}
		out, success := sess.ExecuteCommand("/file " + strings.Join(formatted, " "))
		if !success {
			return fmt.Errorf("%s", out.Payload)
		}
		return nil
	}

	return fmt.Errorf("file attachments are not supported in this mode")
}

func extFromMimeType(mimeType, fallback string) string {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/jpeg", "image/jpg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "image/bmp":
		return ".bmp"
	case "image/png":
		return ".png"
	default:
		if fallback != "" && !strings.HasPrefix(fallback, ".") {
			return "." + fallback
		}
		return fallback
	}
}

func (s *Server) spawnTitleGeneration(sess engine.EngineSession, prompt string) {
	sessID := sess.GetID()
	go func() {
		title := sess.GenerateTitle(context.Background(), prompt)
		_ = sess.SaveConversation()
		_ = s.transport.Notify("session.title_updated", SessionTitleUpdatedNotification{
			SessionID: sessID,
			Title:     title,
		})
	}()
}

func (s *Server) pumpSessionEvents(turnCtx context.Context, sess engine.EngineSession, eventChan <-chan types.SessionEvent, cleanup func()) {
	defer cleanup()

	sessID := sess.GetID()
	sawTerminal := false

	for ev := range eventChan {
		switch ev.Kind {
		case types.EventThinking:
			_ = s.transport.Notify("session.event", SessionEventNotification{
				SessionID:        sessID,
				Kind:             "thinking",
				State:            ev.Content,
				ReasoningContent: ev.ReasoningContent,
			})

		case types.EventChunk:
			_ = s.transport.Notify("session.event", SessionEventNotification{
				SessionID: sessID,
				Kind:      "chunk",
				Content:   ev.Content,
			})

		case types.EventToolCallDelta:
			_ = s.transport.Notify("session.event", SessionEventNotification{
				SessionID:     sessID,
				Kind:          "tool_call_delta",
				ToolCallIndex: ev.ToolCallIndex,
				ToolCallID:    ev.ToolCallID,
				ToolName:      ev.ToolName,
				ToolArguments: ev.ToolArguments,
			})

		case types.EventToolCall:
			_ = s.transport.Notify("session.event", SessionEventNotification{
				SessionID:     sessID,
				Kind:          "tool_call",
				ToolCallID:    ev.ToolCallID,
				ToolName:      ev.ToolName,
				ToolArguments: ev.ToolArguments,
			})

		case types.EventToolOutputChunk:
			_ = s.transport.Notify("session.event", SessionEventNotification{
				SessionID:       sessID,
				Kind:            "tool_output_chunk",
				ToolCallID:      ev.ToolCallID,
				ToolName:        ev.ToolName,
				ToolOutputChunk: ev.ToolOutputChunk,
			})

		case types.EventToolResult:
			_ = s.transport.Notify("session.event", SessionEventNotification{
				SessionID:  sessID,
				Kind:       "tool_result",
				ToolCallID: ev.ToolCallID,
				ToolName:   ev.ToolName,
				ToolOutput: ev.ToolOutput,
			})

		case types.EventToolConfirm:
			if ev.Confirm == nil {
				continue
			}
			s.handleToolConfirm(turnCtx, sess, ev.Confirm)

		case types.EventComplete:
			sawTerminal = true
			_ = sess.SaveConversation()
			msgs := ev.Messages
			if len(msgs) == 0 {
				msgs = sess.GetMessages()
			}
			_ = s.transport.Notify("session.event", SessionEventNotification{
				SessionID:  sessID,
				Kind:       "complete",
				Messages:   toRPCMessages(msgs),
				TokenCount: sess.TokenCount(),
			})

		case types.EventError:
			sawTerminal = true
			_ = sess.SaveConversation()
			errMsg := "unknown error"
			if ev.Error != nil {
				errMsg = ev.Error.Error()
			}
			_ = s.transport.Notify("session.event", SessionEventNotification{
				SessionID:  sessID,
				Kind:       "error",
				Error:      errMsg,
				Messages:   toRPCMessages(sess.GetMessages()),
				TokenCount: sess.TokenCount(),
			})
		}
	}

	if !sawTerminal {
		_ = sess.SaveConversation()
		errMsg := "interrupted"
		if turnCtx.Err() != nil {
			errMsg = turnCtx.Err().Error()
		}
		_ = s.transport.Notify("session.event", SessionEventNotification{
			SessionID:  sessID,
			Kind:       "error",
			Error:      errMsg,
			Messages:   toRPCMessages(sess.GetMessages()),
			TokenCount: sess.TokenCount(),
		})
	}
}

func (s *Server) handleToolConfirm(turnCtx context.Context, sess engine.EngineSession, req *types.ToolConfirmRequest) {
	approver, ok := sess.(engine.ToolApprover)
	if !ok {
		return
	}

	var result ToolConfirmResult
	err := s.transport.Call(turnCtx, "tool.confirm", ToolConfirmParams{
		SessionID: sess.GetID(),
		CallID:    req.CallID,
		ToolName:  req.ToolName,
		Arguments: req.Arguments,
	}, &result)
	if err != nil {
		_ = approver.RespondToolConfirmation(req.CallID, types.ToolConfirmResponse{Approved: false})
		return
	}

	_ = approver.RespondToolConfirmation(req.CallID, types.ToolConfirmResponse{
		Approved:    result.Approved,
		AlwaysAllow: result.AlwaysAllow,
	})
}

func formatAttachmentLabel(p string) string {
	return filepath.ToSlash(p)
}
