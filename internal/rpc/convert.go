package rpc

import (
	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine"
	"github.com/sokinpui/coder/internal/types"
)

func sanitizeConfig(cfg *config.Config) SanitizedConfig {
	if cfg == nil {
		return SanitizedConfig{}
	}
	return SanitizedConfig{
		Server: SanitizedServerConfig{
			URL:       cfg.Server.URL,
			Protocol:  cfg.Server.Protocol,
			HasAPIKey: cfg.Server.APIKey != "",
		},
		TitleModel:      cfg.Title.ModelCode,
		Coder:           cfg.Coder,
		Agent:           cfg.Agent,
		Clipboard:       cfg.Clipboard,
		KittyImage:      cfg.KittyImage,
		PDFMode:         cfg.PDFMode,
		FPS:             cfg.FPS,
		Theme:           cfg.Theme,
		AvailableModels: append([]string(nil), cfg.AvailableModels...),
	}
}

func toSessionCapabilities(caps engine.Capability) SessionCapabilities {
	return SessionCapabilities{
		ContextFiles:    caps.Has(engine.CapContextFiles),
		ToolToggle:      caps.Has(engine.CapToolToggle),
		ITF:             caps.Has(engine.CapITF),
		ModelSwitch:     caps.Has(engine.CapModelSwitch),
		Branch:          caps.Has(engine.CapBranch),
		Regenerate:      caps.Has(engine.CapRegenerate),
		Shell:           caps.Has(engine.CapShell),
		ToolLoop:        caps.Has(engine.CapToolLoop),
		ReasoningSwitch: caps.Has(engine.CapReasoningSwitch),
		Compact:         caps.Has(engine.CapCompact),
	}
}

func toRPCMessage(index int, msg types.Message) RPCMessage {
	rpcMsg := RPCMessage{
		ID:              msg.ID,
		Index:           index,
		GroupID:         msg.GroupID,
		Type:            int(msg.Type),
		TypeName:        msg.Type.String(),
		Content:         msg.Content,
		ToolCalls:       msg.ToolCalls,
		ToolCallID:      msg.ToolCallID,
		IsEditable:      msg.Type.IsEditable(),
		IsRegeneratable: msg.Type.IsRegeneratable(),
	}
	if msg.Type == types.PDFMessage {
		if meta, ok := types.ParsePDFMetadata(msg.Content); ok {
			rpcMsg.PDF = &meta
		}
	}
	return rpcMsg
}

func toRPCMessages(msgs []types.Message) []RPCMessage {
	if len(msgs) == 0 {
		return []RPCMessage{}
	}
	out := make([]RPCMessage, len(msgs))
	for i, msg := range msgs {
		out[i] = toRPCMessage(i, msg)
	}
	return out
}

func currentSessionModel(sess engine.EngineSession) string {
	if sess == nil || sess.GetConfig() == nil {
		return ""
	}
	cfg := sess.GetConfig()
	if sess.Capabilities().Has(engine.CapToolLoop) {
		return cfg.Agent.ModelCode
	}
	return cfg.Coder.ModelCode
}

func toSessionSnapshot(sess engine.EngineSession) SessionSnapshot {
	var contextFiles []string
	if ctxCtrl, ok := sess.(engine.ContextController); ok {
		contextFiles = ctxCtrl.GetContextFiles()
	}

	return SessionSnapshot{
		SessionID:       sess.GetID(),
		HistoryFilename: sess.GetHistoryFilename(),
		Mode:            sess.GetMode(),
		Title:           sess.GetTitle(),
		TitleGenerated:  sess.IsTitleGenerated(),
		Model:           currentSessionModel(sess),
		ReasoningEffort: sess.GetReasoningEffort(),
		IsStreaming:     sess.IsStreaming(),
		TokenCount:      sess.TokenCount(),
		Capabilities:    toSessionCapabilities(sess.Capabilities()),
		ContextFiles:    contextFiles,
		Messages:        toRPCMessages(sess.GetMessages()),
		QueuedPrompts:   sess.GetQueuedPrompts(),
		DraftInput:      sess.GetDraftInput(),
	}
}
