package rpc

import (
	"encoding/json"

	"github.com/sokinpui/coder/internal/engine/agent/skills"
	"github.com/sokinpui/coder/internal/engine/history"
	"github.com/sokinpui/coder/internal/templates"
	"github.com/sokinpui/coder/internal/types"
)

const Version = "2.0"

const (
	ErrParse          = -32700
	ErrInvalidRequest = -32600
	ErrMethodNotFound = -32601
	ErrInvalidParams  = -32602
	ErrInternal       = -32603
)

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	return e.Message
}

type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type Notification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type Options struct {
	DefaultMode      string
	ModelOverride    string
	ProtocolOverride string
	Instruction      string
}

type ClientInfo struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

type InitializeParams struct {
	Cwd        string      `json:"cwd,omitempty"`
	ClientInfo *ClientInfo `json:"clientInfo,omitempty"`
}

type InitializeResult struct {
	ServerVersion string            `json:"serverVersion"`
	Cwd           string            `json:"cwd"`
	RepoRoot      string            `json:"repoRoot"`
	IsGitRepo     bool              `json:"isGitRepo"`
	Modes         []string          `json:"modes"`
	Config        SanitizedConfig   `json:"config"`
	Capabilities  map[string][]bool `json:"-"`
}

type SanitizedServerConfig struct {
	URL       string `json:"url"`
	Protocol  string `json:"protocol"`
	HasAPIKey bool   `json:"hasApiKey"`
}

type SanitizedConfig struct {
	Server          SanitizedServerConfig `json:"server"`
	TitleModel      string                `json:"titleModel"`
	Coder           any                   `json:"coder"`
	Agent           any                   `json:"agent"`
	Clipboard       any                   `json:"clipboard"`
	KittyImage      bool                  `json:"kittyImage"`
	PDFMode         string                `json:"pdfMode"`
	FPS             int                   `json:"fps"`
	Theme           string                `json:"theme"`
	AvailableModels []string              `json:"availableModels,omitempty"`
}

type ModelsListResult struct {
	Models []string `json:"models"`
}

type SkillsListResult struct {
	Skills []skills.Skill `json:"skills"`
}

type TemplatesListResult struct {
	Templates []templates.Template `json:"templates"`
}

type FilesScanParams struct {
	Exclusions []string `json:"exclusions,omitempty"`
}

type FilesScanResult struct {
	Paths []string `json:"paths"`
}

type SessionNewParams struct {
	Mode            string   `json:"mode"`
	Instruction     string   `json:"instruction,omitempty"`
	ContextFiles    []string `json:"contextFiles,omitempty"`
	Model           string   `json:"model,omitempty"`
	ReasoningEffort string   `json:"reasoningEffort,omitempty"`
}

type SessionIDParams struct {
	SessionID string `json:"sessionId"`
}

type SessionLoadParams struct {
	ID string `json:"id"`
}

type SessionListParams struct {
	Mode string `json:"mode,omitempty"`
}

type ActiveSessionSummary struct {
	SessionID       string `json:"sessionId"`
	HistoryFilename string `json:"historyFilename,omitempty"`
	Mode            string `json:"mode"`
	Title           string `json:"title"`
	IsStreaming     bool   `json:"isStreaming"`
	TokenCount      int    `json:"tokenCount"`
}

type SessionListResult struct {
	History []history.ConversationInfo `json:"history"`
	Active  []ActiveSessionSummary     `json:"active"`
}

type SessionRenameParams struct {
	SessionID string `json:"sessionId"`
	Title     string `json:"title"`
}

type SessionSetModelParams struct {
	SessionID string `json:"sessionId"`
	Model     string `json:"model"`
}

type SessionSetReasoningParams struct {
	SessionID       string `json:"sessionId"`
	ReasoningEffort string `json:"reasoningEffort"`
}

type SessionDeleteMessagesParams struct {
	SessionID string `json:"sessionId"`
	Indices   []int  `json:"indices"`
}

type SessionEditMessageParams struct {
	SessionID string `json:"sessionId"`
	Index     int    `json:"index"`
	Content   string `json:"content"`
}

type SessionBranchParams struct {
	SessionID       string `json:"sessionId"`
	EndMessageIndex int    `json:"endMessageIndex"`
}

type SessionCompactParams struct {
	SessionID string `json:"sessionId"`
	Focus     string `json:"focus,omitempty"`
}

type SessionCompactResult struct {
	Session SessionSnapshot `json:"session"`
	Summary string          `json:"summary"`
}

type Attachment struct {
	Type       string `json:"type"`
	Path       string `json:"path,omitempty"`
	DataBase64 string `json:"dataBase64,omitempty"`
	MimeType   string `json:"mimeType,omitempty"`
	Pages      string `json:"pages,omitempty"`
}

type SessionSubmitParams struct {
	SessionID   string       `json:"sessionId"`
	Input       string       `json:"input"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

type SessionRegenerateParams struct {
	SessionID    string `json:"sessionId"`
	MessageIndex int    `json:"messageIndex"`
}

type SessionAcceptedResult struct {
	Accepted  bool   `json:"accepted"`
	SessionID string `json:"sessionId"`
}

type SessionCapabilities struct {
	ContextFiles    bool `json:"contextFiles"`
	ToolToggle      bool `json:"toolToggle"`
	ITF             bool `json:"itf"`
	ModelSwitch     bool `json:"modelSwitch"`
	Branch          bool `json:"branch"`
	Regenerate      bool `json:"regenerate"`
	Shell           bool `json:"shell"`
	ToolLoop        bool `json:"toolLoop"`
	ReasoningSwitch bool `json:"reasoningSwitch"`
	Compact         bool `json:"compact"`
}

type RPCMessage struct {
	ID              string             `json:"id"`
	Index           int                `json:"index"`
	GroupID         string             `json:"groupId,omitempty"`
	Type            int                `json:"type"`
	TypeName        string             `json:"typeName"`
	Content         string             `json:"content"`
	ToolCalls       []types.ToolCall   `json:"toolCalls,omitempty"`
	ToolCallID      string             `json:"toolCallId,omitempty"`
	PDF             *types.PDFMetadata `json:"pdf,omitempty"`
	IsEditable      bool               `json:"isEditable"`
	IsRegeneratable bool               `json:"isRegeneratable"`
}

type SessionSnapshot struct {
	SessionID       string              `json:"sessionId"`
	HistoryFilename string              `json:"historyFilename,omitempty"`
	Mode            string              `json:"mode"`
	Title           string              `json:"title"`
	TitleGenerated  bool                `json:"titleGenerated"`
	Model           string              `json:"model"`
	ReasoningEffort string              `json:"reasoningEffort,omitempty"`
	IsStreaming     bool                `json:"isStreaming"`
	TokenCount      int                 `json:"tokenCount"`
	Capabilities    SessionCapabilities `json:"capabilities"`
	ContextFiles    []string            `json:"contextFiles,omitempty"`
	Messages        []RPCMessage        `json:"messages"`
	QueuedPrompts   []string            `json:"queuedPrompts,omitempty"`
	DraftInput      string              `json:"draftInput,omitempty"`
}

type SessionEventNotification struct {
	SessionID        string       `json:"sessionId"`
	Kind             string       `json:"kind"`
	State            string       `json:"state,omitempty"`
	Content          string       `json:"content,omitempty"`
	ReasoningContent string       `json:"reasoningContent,omitempty"`
	ToolCallIndex    int          `json:"toolCallIndex,omitempty"`
	ToolCallID       string       `json:"toolCallId,omitempty"`
	ToolName         string       `json:"toolName,omitempty"`
	ToolArguments    string       `json:"toolArguments,omitempty"`
	ToolOutput       string       `json:"toolOutput,omitempty"`
	ToolOutputChunk  string       `json:"toolOutputChunk,omitempty"`
	Error            string       `json:"error,omitempty"`
	Messages         []RPCMessage `json:"messages,omitempty"`
	TokenCount       int          `json:"tokenCount,omitempty"`
}

type SessionTitleUpdatedNotification struct {
	SessionID string `json:"sessionId"`
	Title     string `json:"title"`
}

type ToolConfirmParams struct {
	SessionID string `json:"sessionId"`
	CallID    string `json:"callId"`
	ToolName  string `json:"toolName"`
	Arguments string `json:"arguments"`
}

type ToolConfirmResult struct {
	Approved    bool `json:"approved"`
	AlwaysAllow bool `json:"alwaysAllow"`
}

type ContextPathsParams struct {
	SessionID string   `json:"sessionId"`
	Paths     []string `json:"paths"`
}

type ContextResult struct {
	Files    []string     `json:"files"`
	Summary  string       `json:"summary,omitempty"`
	Messages []RPCMessage `json:"messages,omitempty"`
}

type ITFApplyParams struct {
	SessionID    string   `json:"sessionId"`
	MessageIndex *int     `json:"messageIndex,omitempty"`
	Files        []string `json:"files,omitempty"`
	Extensions   []string `json:"extensions,omitempty"`
}

type ITFResult struct {
	FileApply    *types.FileApplyResult `json:"fileApply"`
	ContextFiles []string               `json:"contextFiles,omitempty"`
	Messages     []RPCMessage           `json:"messages,omitempty"`
}

type AgentReadFilesParams struct {
	SessionID string   `json:"sessionId"`
	Input     string   `json:"input"`
	Paths     []string `json:"paths"`
}

type AgentReadFilesResult struct {
	Summary  string       `json:"summary"`
	Messages []RPCMessage `json:"messages"`
}

type BtwInputMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type BtwAskParams struct {
	SessionID string            `json:"sessionId"`
	Messages  []BtwInputMessage `json:"messages,omitempty"`
	Question  string            `json:"question,omitempty"`
}

type BtwEventNotification struct {
	SessionID        string `json:"sessionId"`
	Kind             string `json:"kind"`
	Content          string `json:"content,omitempty"`
	ReasoningContent string `json:"reasoningContent,omitempty"`
	Error            string `json:"error,omitempty"`
}

type CommandExecuteParams struct {
	SessionID string `json:"sessionId"`
	Input     string `json:"input"`
}

type CommandExecuteResult struct {
	EventType    int                    `json:"eventType"`
	Payload      string                 `json:"payload"`
	SubmitPrompt string                 `json:"submitPrompt,omitempty"`
	Mode         string                 `json:"mode,omitempty"`
	Success      bool                   `json:"success"`
	FileApply    *types.FileApplyResult `json:"fileApply,omitempty"`
	Messages     []RPCMessage           `json:"messages,omitempty"`
}
