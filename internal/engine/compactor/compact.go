package compactor

import (
	"context"
	"fmt"
	"strings"

	"github.com/sokinpui/coder/internal/config"
	"github.com/sokinpui/coder/internal/engine/generation"
	"github.com/sokinpui/coder/internal/types"
)

const (
	maxToolCallArgChars   = 2000
	maxToolResultChars    = 4000
	maxCommandResultChars = 2000
)

func Execute(ctx context.Context, gen *generation.Generator, modelCfg *config.ModelConfig, span []types.Message, focus string) (string, error) {
	if len(span) == 0 {
		return "", fmt.Errorf("no messages to compact")
	}

	transcript := strings.TrimSpace(buildTranscript(span))
	var userPrompt strings.Builder
	userPrompt.WriteString("Here is the conversation history to condense:\n\n<conversation_history>\n")
	userPrompt.WriteString(transcript)
	userPrompt.WriteString("\n</conversation_history>\n\n")
	if trimmedFocus := strings.TrimSpace(focus); trimmedFocus != "" {
		userPrompt.WriteString("<focus_instructions>\n")
		userPrompt.WriteString(trimmedFocus)
		userPrompt.WriteString("\n</focus_instructions>\n\n")
	}
	userPrompt.WriteString("Please generate the compaction summary according to instructions.")
	chatMsgs := []types.ChatMessage{
		{
			Role:    types.RoleUser,
			Content: userPrompt.String(),
		},
	}

	streamChan := make(chan types.StreamChunk, 100)
	go gen.GenerateTask(ctx, CompactionPrompt, chatMsgs, nil, streamChan, modelCfg)

	var sb strings.Builder
	for chunk := range streamChan {
		if chunk.Error != nil {
			return "", chunk.Error
		}
		sb.WriteString(chunk.Content)
	}

	summary := strings.TrimSpace(sb.String())
	if summary == "" {
		return "", fmt.Errorf("compaction model returned an empty summary")
	}

	return summary, nil
}

func buildTranscript(span []types.Message) string {
	var sb strings.Builder

	for _, msg := range span {
		switch msg.Type {
		case types.UserMessage:
			sb.WriteString("User:\n")
			sb.WriteString(msg.Content)
			sb.WriteString("\n\n")

		case types.ImageMessage:
			sb.WriteString(fmt.Sprintf("User:\nimage:%s\n\n", msg.Content))

		case types.PDFMessage:
			meta, ok := types.ParsePDFMetadata(msg.Content)
			if ok {
				pagesStr := ""
				if meta.Pages != "" {
					pagesStr = fmt.Sprintf(" (pages: %s)", meta.Pages)
				}
				if meta.PageCount > 0 {
					sb.WriteString(fmt.Sprintf("User:\ndocument:%s%s (%d pages)\n\n", meta.Filename, pagesStr, meta.PageCount))
				} else {
					sb.WriteString(fmt.Sprintf("User:\ndocument:%s%s\n\n", meta.Filename, pagesStr))
				}
			} else {
				sb.WriteString(fmt.Sprintf("User:\ndocument:%s\n\n", msg.Content))
			}
		case types.AIMessage:
			if msg.Content != "" {
				sb.WriteString("Assistant:\n")
				sb.WriteString(msg.Content)
				sb.WriteString("\n\n")
			}

		case types.ToolCallMessage:
			sb.WriteString("Assistant (Tool Calls):\n")
			for _, tc := range msg.ToolCalls {
				args := truncateMiddle(tc.Arguments, maxToolCallArgChars, "\n...[truncated]...\n")
				sb.WriteString(fmt.Sprintf("- Call %s(%s)\n", tc.Name, args))
			}
			sb.WriteString("\n")

		case types.ToolResultMessage:
			sb.WriteString(fmt.Sprintf("Tool Result (%s):\n", msg.ToolCallID))
			sb.WriteString(truncateMiddle(msg.Content, maxToolResultChars, "\n...[truncated for compaction]...\n"))
			sb.WriteString("\n\n")

		case types.CompactedSummaryMessage:
			sb.WriteString("Prior Checkpoint:\n")
			sb.WriteString(msg.Content)
			sb.WriteString("\n\n")

		case types.InterruptedMessage:
			sb.WriteString("User:\n")
			sb.WriteString(msg.Content)
			sb.WriteString("\n\n")

		case types.CommandMessage, types.ShellCmdMessage, types.ContextCmdMessage,
			types.FileApplyCmdMessage, types.FileApplyUndoCmdMessage:
			sb.WriteString(fmt.Sprintf("Command:\n%s\n\n", msg.Content))

		case types.CommandResultMessage, types.ShellCmdResultMessage, types.ContextCmdResultMessage,
			types.FileApplyCmdResultMessage, types.FileApplyUndoCmdResultMessage:
			sb.WriteString("Command Result:\n")
			sb.WriteString(truncateMiddle(msg.Content, maxCommandResultChars, "\n...[truncated]...\n"))
			sb.WriteString("\n\n")

		case types.CommandErrorResultMessage, types.FileApplyCmdErrorMessage, types.FileApplyUndoCmdErrorMessage:
			sb.WriteString("Command Error:\n")
			sb.WriteString(truncateMiddle(msg.Content, maxCommandResultChars, "\n...[truncated]...\n"))
			sb.WriteString("\n\n")
		}
	}

	return sb.String()
}

func truncateMiddle(s string, maxRunes int, marker string) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	head := (maxRunes * 2) / 3
	tail := maxRunes - head
	return string(runes[:head]) + marker + string(runes[len(runes)-tail:])
}
